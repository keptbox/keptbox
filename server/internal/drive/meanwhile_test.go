package drive_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// unplug leaves the empty mount point of a disk that is away; the function returned brings the disk back.
func unplug(t *testing.T, disk string) func() {
	t.Helper()
	if err := errors.Join(os.Rename(disk, disk+"-away"), os.Mkdir(disk, 0o750)); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := errors.Join(os.RemoveAll(disk), os.Rename(disk+"-away", disk)); err != nil {
			t.Fatal(err)
		}
	}
}

func nothingIn(t *testing.T, dir string) {
	t.Helper()
	if in, err := os.ReadDir(dir); err != nil || len(in) != 0 {
		t.Errorf("on the empty mount point: %v %v", in, err)
	}
}

// moving is a folder on its way to a disk.
type moving struct {
	*env
	disk    string
	trip, a drive.Node
}

// meanwhile moves /Trip (a/1.txt, b/2.txt) to the disk, and does something as the nth folder of it is about to be listed.
func meanwhile(t *testing.T, nth int, do func(m moving, call int)) (e *env, disk string, trip, moved drive.Node, err error) {
	t.Helper()
	e, disk, top := writableDisk(t)
	trip = e.mkdir(e.root, "Trip")
	a, b := e.mkdir(trip, "a"), e.mkdir(trip, "b")
	e.upload(a, "1.txt", "one", "")
	e.upload(b, "2.txt", "two", "")
	trip, _ = e.d.Get(e.ctx, e.user.ID, trip.ID)
	calls := 0
	e.d.SetBeforeCopyList(func() {
		if calls++; calls >= nth {
			do(moving{e, disk, trip, a}, calls)
		}
	})
	moved, err = e.d.Update(e.ctx, e.user.ID, trip.ID, trip.Rev, drive.Change{ParentID: &top.ID})
	e.d.SetBeforeCopyList(nil)
	return e, disk, trip, moved, err
}

// 2026-12-26: what came into a folder while it went to another disk went to the trash with the original, and was not in the copy.
func TestWhatComesIntoAMovedFolderMeanwhileGoesToo(t *testing.T) {
	e, disk, trip, _, err := meanwhile(t, 3, func(m moving, call int) {
		if call != 3 {
			return
		}
		m.upload(m.trip, "new.txt", "new", "")
		m.upload(m.a, "new.txt", "new in a", "")
		m.upload(m.mkdir(m.mkdir(m.trip, "c"), "d"), "deep.txt", "deep", "")
	})
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"a/1.txt": "one", "b/2.txt": "two", "new.txt": "new", "a/new.txt": "new in a", "c/d/deep.txt": "deep"} {
		if got := readFile(t, filepath.Join(disk, "Trip", p)); got != want {
			t.Errorf("%s: %q", p, got)
		}
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, trip.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Errorf("the original is there still: %v", err)
	}
}

// Something changed in it after it was copied: the copy is not all of it, so the original stays.
func TestAMovedFolderChangedMeanwhileStays(t *testing.T) {
	for what, do := range map[string]func(m moving){
		"another content": func(m moving) { m.upload(m.a, "1.txt", "one, written on", "replace") },
		"another name": func(m moving) {
			name, n := "11.txt", m.child(m.a.ID, "1.txt")
			if _, err := m.d.Update(m.ctx, m.user.ID, n.ID, n.Rev, drive.Change{Name: &name}); err != nil {
				m.t.Fatal(err)
			}
		},
		"a folder's name": func(m moving) {
			name, n := "aa", m.child(m.trip.ID, "a")
			if _, err := m.d.Update(m.ctx, m.user.ID, n.ID, n.Rev, drive.Change{Name: &name}); err != nil {
				m.t.Fatal(err)
			}
		},
	} {
		t.Run(what, func(t *testing.T) {
			e, disk, trip, _, err := meanwhile(t, 3, func(m moving, call int) {
				if call == 3 {
					do(m)
				}
			})
			if !errors.Is(err, drive.ErrStale) {
				t.Errorf("%v", err)
			}
			if _, err := e.d.Get(e.ctx, e.user.ID, trip.ID); err != nil {
				t.Errorf("the original: %v", err)
			}
			if in, err := e.d.ListTrash(e.ctx, e.user.ID); err != nil || len(in) != 0 {
				t.Errorf("in the trash: %v %v", in, err)
			}
			if got := readFile(t, filepath.Join(disk, "Trip", "b", "2.txt")); got != "two" {
				t.Errorf("the copy: %q", got)
			}
		})
	}
}

// Deleted meanwhile is no reason to stay, and something that never stops coming does not keep the move going for ever.
func TestAMoveEndsWhateverHappensInTheFolder(t *testing.T) {
	e, _, trip, _, err := meanwhile(t, 3, func(m moving, call int) {
		if call == 3 {
			n := m.child(m.a.ID, "1.txt")
			if err := m.d.Trash(m.ctx, m.user.ID, n.ID, n.Rev); err != nil {
				m.t.Fatal(err)
			}
		}
	})
	if _, gerr := e.d.Get(e.ctx, e.user.ID, trip.ID); err != nil || !errors.Is(gerr, drive.ErrNotFound) {
		t.Errorf("one deleted: %v, the original %v", err, gerr)
	}

	e, _, trip, _, err = meanwhile(t, 3, func(m moving, call int) { m.mkdir(m.trip, fmt.Sprint("more ", call)) })
	if !errors.Is(err, drive.ErrStale) {
		t.Errorf("always more: %v", err)
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, trip.ID); err != nil {
		t.Errorf("always more: the original %v", err)
	}
}

// A disk that is away leaves an empty folder. What was written into it lay on the wrong disk, and made that folder pass for the disk.
func TestNothingIsWrittenOnTheMountPointOfADiskAway(t *testing.T) {
	e, disk, top := writableDisk(t)
	photo := e.upload(e.root, "photo.jpg", "a photo", "")
	unplug(t, disk)
	if _, err := e.d.Copy(e.ctx, e.user.ID, photo.ID, top.ID); !errors.Is(err, drive.ErrDiskAway) {
		t.Errorf("a copy: %v", err)
	}
	if _, err := e.d.Compress(e.ctx, e.user.ID, top.ID, "photos.zip", []string{photo.ID}, ""); !errors.Is(err, drive.ErrDiskAway) {
		t.Errorf("a zip: %v", err)
	}
	if f, err := e.d.TempFor(e.ctx, e.user.ID, top.ID); !errors.Is(err, drive.ErrDiskAway) {
		t.Errorf("a file on its way in: %v %v", f, err)
	}
	nothingIn(t, disk)

	// In the middle of a move.
	var back func()
	e, disk, trip, _, err := meanwhile(t, 2, func(m moving, call int) {
		if call == 2 {
			back = unplug(m.t, m.disk)
		}
	})
	if !errors.Is(err, drive.ErrDiskAway) {
		t.Errorf("a move: %v", err)
	}
	nothingIn(t, disk)
	if _, err := e.d.Get(e.ctx, e.user.ID, trip.ID); err != nil {
		t.Errorf("the original: %v", err)
	}
	back()
}

// Its rows alone came back, as if it had gone to the trash with nothing on the disk, and the file stayed in the disk's trash.
func TestNothingComesBackFromADiskThatIsAway(t *testing.T) {
	e, disk, top := writableDisk(t)
	films := e.child(top.ID, "Films")
	n := e.upload(films, "mine.mkv", "a film", "")
	if err := e.d.Trash(e.ctx, e.user.ID, n.ID, n.Rev); err != nil {
		t.Fatal(err)
	}
	back := unplug(t, disk)
	if _, err := e.d.Restore(e.ctx, e.user.ID, n.ID); !errors.Is(err, drive.ErrDiskAway) {
		t.Errorf("away: %v", err)
	}
	nothingIn(t, disk)
	back()
	if in, err := e.d.ListTrash(e.ctx, e.user.ID); err != nil || len(in) != 1 {
		t.Fatalf("in the trash: %v %v", in, err)
	}
	if _, err := e.d.Restore(e.ctx, e.user.ID, n.ID); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(disk, "Films", "mine.mkv")); got != "a film" {
		t.Errorf("%q", got)
	}
}

// A link put in a file's place, by somebody who may write in the folder itself, goes to the trash and the locked folder with its name. It
// is not followed there.
func TestALinkIsNotFollowedFromTheTrash(t *testing.T) {
	e := setup(t)
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("of somebody else"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := func(p string) {
		t.Helper()
		if err := errors.Join(os.RemoveAll(p), os.Symlink(secret, p)); err != nil {
			t.Fatal(err)
		}
	}
	read := func(what string, id string, open func(string) (*os.File, error)) {
		t.Helper()
		f, err := open(id)
		if err == nil {
			f.Close()
			t.Errorf("%s: it was opened", what)
		}
	}
	trashed := func(id string) (*os.File, error) { f, _, err := e.d.OpenTrashed(e.ctx, e.user.ID, id); return f, err }

	whole := e.upload(e.root, "whole.txt", "whole", "")
	n := e.upload(e.root, "a.txt", "mine", "")
	dir := e.mkdir(e.root, "dir")
	in := e.upload(dir, "secret", "mine too", "")
	link(e.disk("a.txt"))
	if err := errors.Join(os.RemoveAll(e.disk("dir")), os.Symlink(filepath.Dir(secret), e.disk("dir"))); err != nil {
		t.Fatal(err)
	}
	for _, x := range []drive.Node{whole, n, dir} {
		if x, err := e.d.Get(e.ctx, e.user.ID, x.ID); err != nil {
			t.Fatal(err)
		} else if err := e.d.Trash(e.ctx, e.user.ID, x.ID, x.Rev); err != nil {
			t.Fatal(err)
		}
	}
	read("a file", n.ID, trashed)
	read("in a folder", in.ID, trashed)
	l := e.upload(e.root, "l.txt", "mine", "")
	link(e.disk("l.txt"))
	if done, _, err := e.d.LockMany(e.ctx, e.user.ID, []string{l.ID}); err == nil && len(done) == 1 {
		read("a locked file", l.ID, func(id string) (*os.File, error) { f, _, err := e.d.OpenLocked(e.ctx, e.user.ID, id); return f, err })
	}
	if f, err := trashed(whole.ID); err != nil {
		t.Errorf("a file as it should be: %v", err)
	} else {
		f.Close()
	}
}

// A folder goes to the trash with all that is in it, also with a link that was put in the place of a folder. What is brought back or deleted
// out of it must not be what the link leads to.
func TestALinkInTheTrashLeadsToNobodysFiles(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		e := setup(t)
		bob := addUser(t, e, "bob")
		theirs := filepath.Join(e.cfg.FilesDir(), "bob", "Private")
		if err := errors.Join(os.MkdirAll(theirs, 0o750), os.WriteFile(filepath.Join(theirs, "a.txt"), []byte("of Bob"), 0o640)); err != nil {
			t.Fatal(err)
		}
		if _, err := e.d.ScanUser(e.ctx, bob.ID); err != nil {
			t.Fatal(err)
		}
		box := e.mkdir(e.root, "box")
		sub := e.mkdir(box, "sub")
		n, beside := e.upload(sub, "a.txt", "mine", ""), e.upload(box, "beside.txt", "mine too", "")
		if err := errors.Join(os.RemoveAll(e.disk("box", "sub")), os.Symlink(theirs, e.disk("box", "sub"))); err != nil {
			t.Fatal(err)
		}
		box, _ = e.d.Get(e.ctx, e.user.ID, box.ID)
		if err := e.d.Trash(e.ctx, e.user.ID, box.ID, box.Rev); err != nil {
			t.Fatal(err)
		}
		if deleted {
			if err := errors.Join(e.d.Purge(e.ctx, e.user.ID, n.ID), e.d.FinishDeleting(e.ctx)); err != nil {
				t.Logf("deleting: %v", err)
			}
		} else if back, err := e.d.Restore(e.ctx, e.user.ID, n.ID); err == nil {
			t.Errorf("brought back: %q", e.read(back.ID))
		}
		if got, err := os.ReadFile(filepath.Join(theirs, "a.txt")); string(got) != "of Bob" {
			t.Errorf("deleted %v: Bob's file is gone: %q %v", deleted, got, err)
		}
		if back, err := e.d.Restore(e.ctx, e.user.ID, beside.ID); err != nil || e.read(back.ID) != "mine too" {
			t.Errorf("what is beside the link: %v", err)
		}
	}
}

// A file is saved anew while the folder it is in is copied: the copy has what it holds now, and does not fail for it.
func TestAFileChangedWhileItsFolderIsCopied(t *testing.T) {
	e := setup(t)
	trip := e.mkdir(e.root, "Trip")
	e.mkdir(trip, "a folder") // looked into after the files beside it were listed
	e.upload(trip, "z.txt", "one", "")
	looked := 0
	e.d.SetBeforeCopyList(func() {
		if looked++; looked == 2 {
			e.upload(trip, "z.txt", "two, longer", "replace")
		}
	})
	n, err := e.d.Copy(e.ctx, e.user.ID, trip.ID, e.root.ID)
	e.d.SetBeforeCopyList(nil)
	if err != nil {
		t.Fatal(err)
	}
	if looked != 2 {
		t.Fatalf("looked into %d folders", looked)
	}
	if got := readFile(t, e.disk(n.Name, "z.txt")); got != "two, longer" {
		t.Errorf("the copy holds %q", got)
	}
}
