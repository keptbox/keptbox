package backup

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// lastRefused is a place that takes files in batches, and never the one that came last into the first batch.
type lastRefused struct {
	*Folder
	staged *Folder
	last   string
	refuse string
}

func (b *lastRefused) CanStage() bool { return true }
func (b *lastRefused) Drop()          { os.RemoveAll(b.staged.Dir) }

const stagedConfig = "repo1/config"

func (b *lastRefused) Stage(ctx context.Context, name string, r io.Reader) error {
	b.last = name
	if err := b.staged.Put(ctx, stagedConfig, strings.NewReader("{}")); err != nil { // a folder takes nothing for a repository that is not there
		return err
	}
	return b.staged.Put(ctx, name, r)
}

func (b *lastRefused) Put(ctx context.Context, name string, r io.Reader) error {
	if name == b.refuse {
		io.Copy(io.Discard, r)
		return errors.New("413 Request Entity Too Large")
	}
	return b.Folder.Put(ctx, name, r)
}

func (b *lastRefused) Flush(ctx context.Context, _ func(int64)) error {
	if b.refuse == "" {
		b.refuse = b.last
	}
	files, err := b.staged.List(ctx, "")
	if err != nil {
		return err
	}
	for name := range files {
		if name == stagedConfig {
			continue
		}
		if name == b.refuse {
			err = errors.New("one was not taken")
			continue
		}
		r, gerr := b.staged.Get(ctx, name)
		if gerr != nil {
			return gerr
		}
		perr := b.Folder.Put(ctx, name, r)
		r.Close()
		if perr != nil {
			return perr
		}
	}
	return err
}

// The file that makes a batch full is one of it: when it is the one that is not taken, no snapshot says it is there.
func TestTheLastOfABatchIsNotSaidToBeThere(t *testing.T) {
	ctx := context.Background()
	base := &Folder{Dir: t.TempDir()}
	e := newRepo(t, base)
	e.Target = &lastRefused{Folder: base, staged: &Folder{Dir: filepath.Join(t.TempDir(), "staging")}}
	for _, more := range []int{0, 5} { // the batch is the last one, and it is not
		n := stageFiles + more
		e.Target.(*lastRefused).refuse = ""
		files := map[string]string{}
		for i := range n {
			files[fmt.Sprintf("%d/%03d.jpg", more, i)] = fmt.Sprintf("photo %d of %d", i, more)
		}
		res, err := e.Run(ctx, &memSource{files: files})
		if err != nil || res.Files != n-1 || res.Uploaded != n-1 || res.Untaken != 1 {
			t.Fatalf("%+v %v", res, err)
		}
		if got := restored(t, e, ""); len(got) != n-1 {
			t.Fatalf("%d of %d came back", len(got), n-1)
		}
	}
}

// The snapshot of the run before is the one no other names yet. A listing without it costs it nothing: what a run wrote is known here.
func TestTheLastSnapshotIsKnownWithoutAListing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO users (id, username, display_name, email, password_hash, created_at, updated_at) VALUES ('u1', 'ada', 'Ada', 'a@example.com', 'x', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	files := map[string]string{}
	place := filepath.Join(dir, "place")
	m := &Manager{DB: d, Specs: map[string]string{"disk": place}, Names: []string{"disk"}, Now: func() time.Time { return now }, NewHash: sha256.New, Log: slog.New(slog.DiscardHandler),
		Source: func(string, []string) Source { return &memSource{files: files} }}
	if err := m.Enable(ctx, "u1", "disk", "a long passphrase"); err != nil {
		t.Fatal(err)
	}
	var repo string
	last := func() (name string) {
		t.Helper()
		if err := d.QueryRow(`SELECT repo, coalesce(last_snapshot, '') FROM backup_jobs`).Scan(&repo, &name); err != nil {
			t.Fatal(err)
		}
		return name
	}
	run := func(content string) {
		t.Helper()
		now = now.Add(24 * time.Hour)
		files["a.txt"] = content
		if _, err := m.run(ctx, "u1", "disk", &task{}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range Keep {
		run(fmt.Sprint("version ", i))
	}
	hidden := last()
	if hidden == "" {
		t.Fatal("not noted")
	}
	// It is out of the listing for two runs, and back then.
	at, away := filepath.Join(place, filepath.FromSlash(hidden)), filepath.Join(dir, "away")
	if err := os.Rename(at, away); err != nil {
		t.Fatal(err)
	}
	e, err := m.engineFor(ctx, "u1", "disk", "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(away)
	e.Target = &badPlace{Target: &alsoThere{e.Target.(*Folder), hidden, string(b)}}
	e.Last = last()
	for i := range 3 {
		now = now.Add(24 * time.Hour)
		if _, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": fmt.Sprint("later ", i)}}); err != nil {
			t.Fatal(err)
		}
	}
	os.Rename(away, at)
	e.Target = &Folder{Dir: place}
	if got := restored(t, e, hidden); got["a.txt"] != fmt.Sprint("version ", Keep-1) {
		t.Fatalf("%v", got)
	}
	// Turned on anew it is another backup, with none before it.
	if err := m.Enable(ctx, "u1", "disk", "a long passphrase"); err != nil {
		t.Fatal(err)
	}
	if n := last(); n != "" {
		t.Fatalf("still %s", n)
	}
}

// The server stops while a run tidies up, and the listings after that lag behind: what that run wrote is known all the same, as it is noted
// before anything older goes.
func TestASnapshotIsNotedBeforeAnythingGoes(t *testing.T) {
	ctx := context.Background()
	place := &Folder{Dir: t.TempDir()}
	base := newRepo(t, place)
	last := ""
	run := func(at Target, content string) string {
		t.Helper()
		e := &Engine{Target: at, Repo: base.Repo, Keys: base.Keys, NewHash: base.NewHash, Now: base.Now, Last: last, Wrote: func(name string) error {
			last = name
			return nil
		}}
		if _, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": content}}); err != nil {
			t.Fatal(err)
		}
		return last
	}
	for i := range Keep + 1 {
		run(place, fmt.Sprint("version ", i))
	}
	stopped := errors.New("the server stopped here")
	func() {
		defer func() {
			if r := recover(); r != stopped {
				t.Fatalf("it did not stop while tidying up: %v", r)
			}
		}()
		before := last
		run(&badPlace{Target: place, list: func(prefix string, _ map[string]int64) {
			if l, _ := place.List(ctx, base.Repo+"/snapshots"); len(l) > Keep && last != before {
				panic(stopped)
			} else if len(l) > Keep {
				t.Error("tidying up, and what was written is not noted")
				panic(stopped)
			}
		}}, "written before it stopped")
	}()
	cut := last
	late := &badPlace{Target: place, list: func(prefix string, l map[string]int64) { delete(l, cut) }}
	for i := range 3 {
		run(late, fmt.Sprint("later ", i))
	}
	base.Target = place
	if got := restored(t, base, cut); got["a.txt"] != "written before it stopped" {
		t.Fatalf("%v", got)
	}
}

// What could not be noted is a backup all the same, and nothing older goes for it.
func TestWithoutANoteNothingGoes(t *testing.T) {
	if os.Getenv("KEPT_TEST_DB") == "postgres" {
		t.Skip("the database's refusal is written for SQLite")
	}
	ctx := context.Background()
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO users (id, username, display_name, email, password_hash, created_at, updated_at) VALUES ('u1', 'ada', 'Ada', 'a@example.com', 'x', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	files := map[string]string{}
	place := filepath.Join(dir, "place")
	m := &Manager{DB: d, Specs: map[string]string{"disk": place}, Names: []string{"disk"}, Now: func() time.Time { return now }, NewHash: sha256.New, Log: slog.New(slog.DiscardHandler),
		Source: func(string, []string) Source { return &memSource{files: files} }}
	if err := m.Enable(ctx, "u1", "disk", "a long passphrase"); err != nil {
		t.Fatal(err)
	}
	run := func(content string) int {
		t.Helper()
		now = now.Add(24 * time.Hour)
		files["a.txt"] = content
		if res, err := m.run(ctx, "u1", "disk", &task{}); err != nil || res.Snapshot == "" {
			t.Fatalf("%+v %v", res, err)
		}
		var repo string
		if err := d.QueryRow(`SELECT repo FROM backup_jobs`).Scan(&repo); err != nil {
			t.Fatal(err)
		}
		l, err := (&Folder{Dir: place}).List(ctx, repo+"/snapshots")
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	for i := range Keep {
		run(fmt.Sprint("version ", i))
	}
	if _, err := d.Exec(`CREATE TRIGGER full BEFORE UPDATE OF last_snapshot ON backup_jobs BEGIN SELECT RAISE(FAIL, 'the disk is full'); END`); err != nil {
		t.Fatal(err)
	}
	if n := run("not noted"); n != Keep+1 {
		t.Fatalf("%d are there", n)
	}
	if _, err := d.Exec(`DROP TRIGGER full`); err != nil {
		t.Fatal(err)
	}
	if n := run("noted"); n != Keep {
		t.Fatalf("%d are there", n)
	}
}

// alsoThere gives out one object that its listing does not have.
type alsoThere struct {
	*Folder
	name, content string
}

func (a *alsoThere) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	if name == a.name {
		return io.NopCloser(strings.NewReader(a.content)), nil
	}
	return a.Folder.Get(ctx, name)
}

// A clock that is put back says the same time twice.
func TestTwoRunsAtOneMomentAreTwoSnapshots(t *testing.T) {
	ctx := context.Background()
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	when := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	e.Now = func() time.Time { return when }
	for i := range 3 {
		if _, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": fmt.Sprint("version ", i)}}); err != nil {
			t.Fatal(err)
		}
	}
	names, err := e.Snapshots(ctx)
	if err != nil || len(names) != 3 || !slices.IsSorted(names) {
		t.Fatalf("%v %v", names, err)
	}
	for i, name := range names {
		if got := restored(t, e, name); got["a.txt"] != fmt.Sprint("version ", i) {
			t.Fatalf("%s: %v", name, got)
		}
	}
}

// changing is a source whose file is written to while it is read.
type changing struct{ *memSource }

func (c changing) Open(context.Context, Entry) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("somebody writes to it")), nil
}

// A file is sent anew, as the listing left it out, and changes while it is read: what the place had stays whole.
func TestRcloneKeepsWhatWasWhole(t *testing.T) {
	bin := os.Getenv("KEPT_TEST_RCLONE")
	if bin == "" {
		t.Skip("KEPT_TEST_RCLONE not set")
	}
	ctx := context.Background()
	remote := &Rclone{Remote: ":local:" + t.TempDir(), Binary: bin}
	e := newRepo(t, remote)
	src := &memSource{files: map[string]string{"a.txt": "a photo"}}
	if _, err := e.Run(ctx, src); err != nil {
		t.Fatal(err)
	}
	blob := blobOf(t, e, "a photo")
	e.Target = &badPlace{Target: remote, list: func(prefix string, l map[string]int64) {
		if strings.HasSuffix(prefix, "/blobs") {
			delete(l, blob)
		}
	}}
	if res, err := e.Run(ctx, changing{src}); err != nil || res.Skipped != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	names, _ := e.Snapshots(ctx)
	e.Target = remote
	if got := restored(t, e, names[0]); got["a.txt"] != "a photo" {
		t.Fatalf("%v", got)
	}
	// A part of one, as a stopped transfer can leave it, goes away again.
	if err := remote.Put(ctx, blobOf(t, e, "another"), strings.NewReader("half")); err != nil {
		t.Fatal(err)
	}
	if res, err := e.Run(ctx, changing{&memSource{files: map[string]string{"b.txt": "another"}}}); err != nil || res.Skipped != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if l, _ := remote.List(ctx, e.Repo+"/blobs"); len(l) != 1 {
		t.Fatalf("%v", l)
	}
}
