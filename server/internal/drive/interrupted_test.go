package drive_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// The review before the release, report 09: a server that stops between moving a file and committing it.

// dies runs do as if the server were killed right before the database commits: what is on the disk stays as
// it is, and nothing of it is in the database.
func (e *env) dies(do func() error) { e.t.Helper(); e.diesAt(1, do) }

// diesAt is dies at the nth commit.
func (e *env) diesAt(nth int, do func() error) {
	e.t.Helper()
	dead := errors.New("killed")
	e.d.SetBeforeCommit(func() error {
		if nth--; nth == 0 {
			return dead
		}
		return nil
	})
	err := do()
	e.d.SetBeforeCommit(nil)
	if !errors.Is(err, dead) {
		e.t.Fatalf("it did not stop where it should have: %v", err)
	}
}

// housekeeping is what runs after a start: a scan, and all that deletes what nothing refers to.
func (e *env) housekeeping() drive.ScanResult {
	e.t.Helper()
	res, err := e.d.ScanUser(e.ctx, e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	e.settle()
	if _, err := e.d.CollectVersionBlobs(e.ctx); err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *env) versionsOf(id string) (out []string) {
	e.t.Helper()
	vs, err := e.d.Versions(e.ctx, e.user.ID, id)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, v := range vs {
		f, _, _, err := e.d.OpenVersion(e.ctx, e.user.ID, id, v.ID)
		if err != nil {
			e.t.Fatalf("version %s: %v", v.ID, err)
		}
		b := make([]byte, v.Size)
		f.Read(b)
		f.Close()
		out = append(out, string(b))
	}
	return out
}

func (e *env) replaceWith(parent drive.Node, name, content string) func() error {
	return func() error {
		tmp := filepath.Join(e.t.TempDir(), "in")
		if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
			return err
		}
		_, err := e.d.ImportFile(e.ctx, e.user.ID, parent.ID, name, tmp)
		return err
	}
}

func TestAReplaceThatNeverEndedLosesNothing(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.txt", "one", "")
	e.upload(e.root, "a.txt", "two", "replace")
	// The whole of it was on the disk, and the commit was not: the new content is in place.
	e.dies(e.replaceWith(e.root, "a.txt", "three"))
	e.housekeeping()
	if got := e.read(f.ID); got != "three" {
		t.Errorf("now %q", got)
	}
	if got := e.versionsOf(f.ID); len(got) != 2 || got[0] != "two" || got[1] != "one" {
		t.Errorf("versions: %q", got)
	}
}

// The server stopped right after the old content was moved away and before the new one came in its place.
func TestAReplaceThatStoppedHalfwayLosesNothing(t *testing.T) {
	for _, stored := range []bool{false, true} { // whether a version with the same content was there already
		e := setup(t)
		f := e.upload(e.root, "a.txt", "one", "")
		e.upload(e.root, "a.txt", "two", "replace")
		if stored {
			e.upload(e.root, "b.txt", "two", "")
			e.upload(e.root, "b.txt", "other", "replace")
		}
		e.dies(e.replaceWith(e.root, "a.txt", "three"))
		if err := os.Remove(e.disk("a.txt")); err != nil { // the last step undone
			t.Fatal(err)
		}
		// Collecting first must not take it either.
		if _, err := e.d.CollectVersionBlobs(e.ctx); err != nil {
			t.Fatal(err)
		}
		if res := e.housekeeping(); res.Removed != 0 {
			t.Errorf("%d removed", res.Removed)
		}
		if got := e.read(f.ID); got != "two" {
			t.Errorf("now %q", got)
		}
		if got := e.versionsOf(f.ID); len(got) != 1 || got[0] != "one" {
			t.Errorf("versions: %q", got)
		}
		if left, _ := filepath.Glob(e.disk("*.kept-old-*")); len(left) != 0 {
			t.Errorf("left beside it: %v", left)
		}
		e.upload(e.root, "a.txt", "four", "replace") // and all goes on
		if got := e.versionsOf(f.ID); len(got) != 2 || got[0] != "two" {
			t.Errorf("versions after the next: %q", got)
		}
	}
}

// A file found on the disk and not read yet has no hash to find its content by: it gets one first.
func TestAReplaceOfAFileNotReadYetThatStoppedHalfway(t *testing.T) {
	e := setup(t)
	if err := os.WriteFile(e.disk("a.txt"), []byte("put there"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	f := e.child(e.root.ID, "a.txt")
	e.diesAt(2, e.replaceWith(e.root, "a.txt", "new"))
	if err := os.Remove(e.disk("a.txt")); err != nil {
		t.Fatal(err)
	}
	e.housekeeping()
	if got := e.read(f.ID); got != "put there" {
		t.Errorf("now %q", got)
	}
}

func TestAReplaceOnADiskThatStoppedHalfwayLosesNothing(t *testing.T) {
	e, disk, top := writableDisk(t)
	f := e.upload(top, "a.txt", "one", "")
	e.dies(e.replaceWith(top, "a.txt", "two"))
	if err := os.Remove(filepath.Join(disk, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if res := e.housekeeping(); res.Removed != 0 {
		t.Errorf("%d removed", res.Removed)
	}
	if got := e.read(f.ID); got != "one" {
		t.Errorf("now %q", got)
	}
	if left, _ := os.ReadDir(filepath.Join(disk, ".keptbox", "trash")); len(left) != 0 {
		t.Errorf("left in the trash: %v", left)
	}
}

// On its way to the trash, alone or with many, when the server stopped: it is where it was.
func TestATrashThatNeverEndedLosesNothing(t *testing.T) {
	for _, onDisk := range []bool{false, true} {
		e, _, top := writableDisk(t)
		if !onDisk {
			top = e.root
		}
		f := e.upload(top, "a.txt", "one", "")
		dir := e.mkdir(top, "Folder")
		in := e.upload(dir, "b.txt", "two", "")
		e.dies(func() error { return e.d.Trash(e.ctx, e.user.ID, f.ID, f.Rev) })
		e.dies(func() error {
			_, _, err := e.d.TrashMany(e.ctx, e.user.ID, []drive.TrashItem{{ID: dir.ID, Rev: dir.Rev}})
			return err
		})
		if res := e.housekeeping(); res.Removed != 0 {
			t.Errorf("%d removed", res.Removed)
		}
		if a, b := e.read(f.ID), e.read(in.ID); a != "one" || b != "two" {
			t.Errorf("now %q and %q", a, b)
		}
	}
}

// A file someone took away is still forgotten, also when its content is stored as another's version.
func TestAFileTakenAwayOutsideIsStillForgotten(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.txt", "same", "")
	e.upload(e.root, "b.txt", "same", "")
	e.upload(e.root, "b.txt", "other", "replace")
	if err := os.Remove(e.disk("a.txt")); err != nil {
		t.Fatal(err)
	}
	if res := e.housekeeping(); res.Removed != 1 {
		t.Errorf("%d removed", res.Removed)
	}
	_, err := e.d.Get(e.ctx, e.user.ID, f.ID)
	mustErr(t, err, drive.ErrNotFound)
	if b := e.child(e.root.ID, "b.txt"); len(e.versionsOf(b.ID)) != 1 {
		t.Error("the other file's version went")
	}
}

// What is inside a folder in the trash is not among what a person has: all of it missing is all of it.
func TestAllOfItMissingIsSeenWithAFolderInTheTrash(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	var f drive.Node
	for _, n := range []string{"a", "b", "c", "d"} {
		f = e.upload(docs, n+".txt", n, "")
	}
	old := e.mkdir(e.root, "Old")
	e.upload(old, "o.txt", "old", "")
	now, err := e.d.Get(e.ctx, e.user.ID, old.ID)
	if err == nil {
		err = e.d.Trash(e.ctx, e.user.ID, old.ID, now.Rev)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.disk("Docs"), filepath.Join(t.TempDir(), "away")); err != nil {
		t.Fatal(err)
	}
	if res := e.housekeeping(); res.Removed != 0 || res.Withheld == 0 {
		t.Errorf("removed %d, withheld %d", res.Removed, res.Withheld)
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, f.ID); err != nil {
		t.Errorf("forgotten: %v", err)
	}
}

// A disk whose every file went to its trash is still there: they come back, and the disk takes more.
func TestADiskWithEverythingInItsTrashIsThere(t *testing.T) {
	for _, purge := range []bool{false, true} {
		e, disk, top := writableDisk(t)
		films := e.child(top.ID, "Films")
		if err := e.d.Trash(e.ctx, e.user.ID, films.ID, films.Rev); err != nil {
			t.Fatal(err)
		}
		if purge {
			if err := e.d.Purge(e.ctx, e.user.ID, films.ID); err != nil {
				t.Fatal(err)
			}
			e.housekeeping()
			if got, _ := os.ReadDir(filepath.Join(disk, ".keptbox", "trash")); len(got) != 0 {
				t.Errorf("still in the trash: %v", got)
			}
		} else if _, err := e.d.Restore(e.ctx, e.user.ID, films.ID); err != nil {
			t.Errorf("it does not come back: %v", err)
		}
		e.upload(top, "new.txt", "more", "")
		// Taken away, its folder empty: away as before.
		if err := os.RemoveAll(disk); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(disk, 0o750); err != nil {
			t.Fatal(err)
		}
		_, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "x.txt", 1, "")
		mustErr(t, err, drive.ErrDiskAway)
	}
}

// As an older version left it: everything in the trash and no mark on the disk.
func TestADiskWithEverythingInItsTrashAndNoMarkIsThere(t *testing.T) {
	e, disk, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	if err := e.d.Trash(e.ctx, e.user.ID, films.ID, films.Rev); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(disk, ".keptbox", "disk")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := e.d.Restore(e.ctx, e.user.ID, films.ID); err != nil {
		t.Errorf("it does not come back: %v", err)
	}
}
