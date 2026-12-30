package backup

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// shy cannot say what is under one name, and may leave that out of its lists too.
type shy struct {
	*Folder
	name   string
	err    error
	listed bool
}

func (s *shy) List(ctx context.Context, prefix string) (map[string]int64, error) {
	out, err := s.Folder.List(ctx, prefix)
	if !s.listed {
		delete(out, s.name)
	}
	return out, err
}

func (s *shy) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	if name == s.name {
		return nil, s.err
	}
	return s.Folder.Get(ctx, name)
}

// A place that cannot say whether it holds a name does not say that the name is free. What is put there takes the place of the backup that was.
func TestANameThatCannotBeAskedForIsNotFree(t *testing.T) {
	ctx, place := context.Background(), &Folder{Dir: t.TempDir()}
	e := newRepo(t, place)
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	e.Now = func() time.Time { return at }
	first, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": "older"}})
	if err != nil {
		t.Fatal(err)
	}
	broken := errors.New("the line is broken")
	for _, listed := range []bool{true, false} {
		e.Last, e.Target = "", &shy{place, first.Snapshot, broken, listed}
		res, err := e.Run(ctx, &memSource{files: map[string]string{"a.txt": "newer"}})
		if listed && (err != nil || res.Snapshot == first.Snapshot) {
			t.Errorf("another name was free: %q, %v", res.Snapshot, err)
		}
		if !listed && !errors.Is(err, fs.ErrExist) {
			t.Errorf("the place says nothing of it, and this: %v", err)
		}
	}
	e.Target = place
	if got := restored(t, e, first.Snapshot)["a.txt"]; got != "older" {
		t.Errorf("the first backup holds %q", got)
	}
}

// The disk goes after somebody was told that it is there, and before the backup is begun on it. On the empty folder it leaves, the backup would be
// on the system's own disk, and say so to nobody.
func TestABackupIsNotBegunWhereTheDiskWas(t *testing.T) {
	was := withoutItsDisk
	t.Cleanup(func() { withoutItsDisk = was })
	for name, folder := range map[string]string{"the disk itself": "", "a folder on it": "KeptBox"} {
		t.Run(name, func(t *testing.T) {
			disk := filepath.Join(t.TempDir(), "usb")
			if err := os.Mkdir(disk, 0o750); err != nil {
				t.Fatal(err)
			}
			withoutItsDisk = func(string) bool { return true }
			f := &Folder{Dir: filepath.Join(disk, folder)}
			if err := CreateRepo(context.Background(), f, "r", Config{}); !errors.Is(err, ErrTargetGone) {
				t.Errorf("it says %v", err)
			}
			if _, err := claimMirror(f.Dir, "ada", "u1", "", time.Now()); !errors.Is(err, ErrTargetGone) {
				t.Errorf("a plain copy: %v", err)
			}
			if in, _ := os.ReadDir(disk); len(in) > 0 {
				t.Errorf("made there: %v", in)
			}
			withoutItsDisk = func(string) bool { return false }
			if err := CreateRepo(context.Background(), f, "r", Config{}); err != nil {
				t.Error("with the disk there:", err)
			}
			// It goes right after that was asked.
			asked := 0
			withoutItsDisk = func(string) bool {
				if asked++; asked == 1 {
					if err := errors.Join(os.Rename(disk, disk+"-away"), os.Mkdir(disk, 0o750)); err != nil {
						t.Fatal(err)
					}
				}
				return asked > 1
			}
			if err := errors.Join(os.RemoveAll(f.Dir), os.MkdirAll(f.Dir, 0o750)); err != nil {
				t.Fatal(err)
			}
			if err := CreateRepo(context.Background(), f, "r2", Config{}); !errors.Is(err, ErrTargetGone) || asked != 2 {
				t.Errorf("gone right after it was asked (%d): %v", asked, err)
			}
			if _, err := os.Lstat(filepath.Join(f.Dir, "r2")); err == nil {
				t.Error("made where the disk was")
			}
		})
	}
}

// meanwhile does something when it is read first.
type meanwhile struct {
	io.Reader
	do func()
}

func (m *meanwhile) Read(p []byte) (int, error) {
	if m.do != nil {
		m.do()
		m.do = nil
	}
	return m.Reader.Read(p)
}

// Another server that backs up to the same place takes the name between the question and the answer. Both backups stay.
func TestANameTakenMeanwhileIsNotTakenAgain(t *testing.T) {
	ctx, place := context.Background(), &Folder{Dir: t.TempDir()}
	if err := place.Put(ctx, "r/config", strings.NewReader("{}")); err != nil {
		t.Fatal(err)
	}
	const name = "r/snapshots/20261230T120000.000Z"
	err := place.Put(ctx, name, &meanwhile{strings.NewReader("second"), func() {
		if err := place.Put(ctx, name, strings.NewReader("first")); err != nil {
			t.Fatal(err)
		}
	}})
	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("the second one: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(place.Dir, name)); err != nil || string(b) != "first" {
		t.Errorf("it holds %q, %v", b, err)
	}
	in, err := os.ReadDir(filepath.Join(place.Dir, "r/snapshots"))
	if err != nil || len(in) != 1 {
		t.Errorf("left there: %v, %v", in, err)
	}
}
