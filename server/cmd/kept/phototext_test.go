package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/faces"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/keptbox/keptbox/server/internal/phototext"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// fakeReader answers in turn what a test gives it.
type fakeReader struct {
	prepared, closed int
	say              func(asked int) (string, error)
	asked            int
	batches          []int
}

func (f *fakeReader) Prepare(context.Context) error { f.prepared++; return nil }
func (f *fakeReader) Close()                        { f.closed++ }
func (f *fakeReader) Read(_ context.Context, paths []string) ([]phototext.Read, error) {
	f.batches = append(f.batches, len(paths))
	out := make([]phototext.Read, len(paths))
	for i, path := range paths {
		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("asked to read what is not there: %w", err)
		}
		f.asked++
		text, err := f.say(f.asked)
		if errors.Is(err, faces.ErrHelper) {
			return nil, err
		}
		out[i] = phototext.Read{Text: text, Err: err}
	}
	return out, nil
}

func one() int { return 1 }

func noRest(time.Duration) time.Duration { return 0 }

func photosHere(t *testing.T, many int) (*drive.Drive, *preview.Service, string) {
	t.Helper()
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	db := dbtest.Open(t, cfg.DBPath())
	if _, err := migrate.Run(t.Context(), db, migrate.Embedded(), cfg.BackupDir()); err != nil {
		t.Fatal(err)
	}
	quiet := slog.New(slog.DiscardHandler)
	d, p := drive.New(db, cfg, quiet), preview.New(filepath.Join(cfg.DataDir, "previews"), 1, quiet)
	u, err := auth.New(db).Setup(t.Context(), auth.NewUser{Username: "alice", Email: "alice@example.com", Password: "correct horse battery"},
		func(tx *sql.Tx, u auth.User) error {
			_, err := d.CreateRoot(t.Context(), tx, u.ID, u.Username)
			return err
		})
	if err != nil {
		t.Fatal(err)
	}
	root, err := d.Root(t.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i := range many {
		var data bytes.Buffer
		img := image.NewGray(image.Rect(0, 0, 40+i, 40))
		if err := jpeg.Encode(&data, img, nil); err != nil {
			t.Fatal(err)
		}
		n, err := d.BringIn(t.Context(), u.ID, root.ID, fmt.Sprintf("p%d.jpg", i), &data, int64(data.Len()), 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.IndexPhotos(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := d.MarkPrepared(t.Context(), n, nil); err != nil {
			t.Fatal(err)
		}
	}
	return d, p, u.ID
}

func TestThePhotosAreReadOnlyWhenItIsOn(t *testing.T) {
	d, p, user := photosHere(t, 3)
	log := slog.New(slog.DiscardHandler)
	// Off: nothing is fetched, nothing read.
	ctx, stop := context.WithCancel(t.Context())
	r := &fakeReader{say: func(int) (string, error) { return "swordfish", nil }}
	done := make(chan struct{})
	go func() { textsLoop(ctx, log, d, p, r, new(faces.Status)); close(done) }()
	d.WakeTexts()
	d.WakeTexts()
	stop()
	<-done
	if r.prepared != 0 || r.asked != 0 || r.closed != 1 {
		t.Fatalf("off, and yet: %+v", r)
	}

	// On: each once, and turned off in the middle it stops there.
	if err := d.SetPhotoText(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	r.say = func(n int) (string, error) {
		if n == 2 {
			d.SetPhotoText(t.Context(), false)
		}
		return "swordfish", nil
	}
	if err := readTexts(t.Context(), log, d, p, r, one, noRest); err != nil || r.asked != 2 {
		t.Fatalf("turned off after two: %d read, %v", r.asked, err)
	}
	if hits, err := d.SearchContent(t.Context(), user, "swordfish", 10); err != nil || len(hits) != 2 {
		t.Fatal(len(hits), err)
	}
}

func TestAReaderThatStopsLosesNoPhoto(t *testing.T) {
	d, p, user := photosHere(t, 3)
	log := slog.New(slog.DiscardHandler)
	d.SetPhotoText(t.Context(), true)
	r := &fakeReader{say: func(n int) (string, error) {
		switch n {
		case 1:
			return "", errors.New("the picture cannot be read")
		case 2:
			return "", fmt.Errorf("%w: gone", faces.ErrHelper)
		}
		return "swordfish", nil
	}}
	if err := readTexts(t.Context(), log, d, p, r, one, noRest); !errors.Is(err, faces.ErrHelper) {
		t.Fatal("it says nothing of the helper: ", err)
	}
	// The one that cannot be read is not tried for ever; the one the helper stopped at is read next time.
	if err := readTexts(t.Context(), log, d, p, r, one, noRest); err != nil || r.asked != 4 {
		t.Fatal(r.asked, err)
	}
	if hits, _ := d.SearchContent(t.Context(), user, "swordfish", 10); len(hits) != 2 {
		t.Fatalf("%d found", len(hits))
	}
	if done, total, _ := d.PhotosRead(t.Context()); done != 3 || total != 3 {
		t.Fatal(done, total)
	}
}

// How long it pauses is asked after each photo, with the time that one took, and nothing more is waited for.
func TestReadingRestsOnlyAsLongAsItIsTold(t *testing.T) {
	// A computer that is busy with other things takes longer by itself, but not each time; a rest nobody asked for would come each time.
	for try := 1; ; try++ {
		d, p, _ := photosHere(t, 4)
		d.SetPhotoText(t.Context(), true)
		r := &fakeReader{say: func(int) (string, error) { time.Sleep(300 * time.Millisecond); return "", nil }}
		var paused time.Duration
		asked := 0
		started := time.Now()
		err := readTexts(t.Context(), slog.New(slog.DiscardHandler), d, p, r, one, func(took time.Duration) time.Duration {
			asked++
			paused += took
			return 0
		})
		all := time.Since(started)
		if err != nil || asked != 4 || paused < 1200*time.Millisecond || all > 2200*time.Millisecond && try == 5 {
			t.Fatalf("%d asked, %v read, %v in all, %v", asked, paused, all, err)
		}
		if all <= 2200*time.Millisecond {
			return
		}
	}
}

// Several at once, each with its own text: one that cannot be read, or is not there to read, costs the others nothing.
func TestPhotosAreReadSeveralAtOnce(t *testing.T) {
	d, p, user := photosHere(t, 10)
	log := slog.New(slog.DiscardHandler)
	d.SetPhotoText(t.Context(), true)
	r := &fakeReader{say: func(n int) (string, error) {
		if n == 6 {
			return "", errors.New("no picture")
		}
		return fmt.Sprintf("word%dx", n), nil
	}}
	if err := readTexts(t.Context(), log, d, p, r, func() int { return 4 }, noRest); err != nil || !slices.Equal(r.batches, []int{4, 4, 2}) {
		t.Fatal(r.batches, err)
	}
	found := map[string]bool{}
	for n := 1; n <= 10; n++ {
		hits, err := d.SearchContent(t.Context(), user, fmt.Sprintf("word%dx", n), 10)
		if err != nil || (len(hits) == 1) != (n != 6) {
			t.Fatalf("word%dx: %d found, %v", n, len(hits), err)
		}
		if n != 6 {
			found[hits[0].Node.ID] = true
		}
	}
	if len(found) != 9 {
		t.Fatalf("nine texts are in %d photos", len(found))
	}
	if done, total, _ := d.PhotosRead(t.Context()); done != 10 || total != 10 {
		t.Fatal(done, total)
	}
	// Turned off meanwhile: those in hand are the last.
	d, p, _ = photosHere(t, 6)
	d.SetPhotoText(t.Context(), true)
	r = &fakeReader{say: func(int) (string, error) { d.SetPhotoText(t.Context(), false); return "", nil }}
	if err := readTexts(t.Context(), log, d, p, r, func() int { return 4 }, noRest); err != nil || r.asked != 4 {
		t.Fatal(r.asked, err)
	}
}

// A folder goes to the trash between the list being made and a photo in it being opened: that photo is not taken for one
// with no text, the round still ends, and it is read once the folder is back.
func TestAPhotoWhoseFolderJustWentToTheTrashIsReadWhenItComesBack(t *testing.T) {
	d, p, user := photosHere(t, 2)
	log := slog.New(slog.DiscardHandler)
	d.SetPhotoText(t.Context(), true)
	list, err := d.PhotosToRead(t.Context(), 10)
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	box, err := d.Mkdir(t.Context(), user, *list[1].ParentID, "Box", false)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := d.Update(t.Context(), user, list[1].ID, list[1].Rev, drive.Change{ParentID: &box.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.IndexPhotos(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := d.MarkPrepared(t.Context(), moved, nil); err != nil {
		t.Fatal(err)
	}
	if list, err = d.PhotosToRead(t.Context(), 10); err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	r := &fakeReader{}
	r.say = func(asked int) (string, error) {
		if asked == 1 {
			if err := d.Trash(t.Context(), user, box.ID, box.Rev); err != nil {
				t.Error(err)
			}
		}
		return "swordfish", nil
	}
	if err := readTexts(t.Context(), log, d, p, r, one, noRest); err != nil || r.asked != 1 {
		t.Fatal(r.asked, err)
	}
	if _, err := d.Restore(t.Context(), user, box.ID); err != nil {
		t.Fatal(err)
	}
	if err := readTexts(t.Context(), log, d, p, r, one, noRest); err != nil || r.asked != 2 {
		t.Fatalf("%d read, %v: the one that came back was taken for read", r.asked, err)
	}
	if hits, _ := d.SearchContent(t.Context(), user, "swordfish", 10); len(hits) != 2 {
		t.Fatalf("%d found", len(hits))
	}
}
