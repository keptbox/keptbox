package drive_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The disk goes between the two steps of a replace: the file that was there is in the disk's trash, and what was to come in its place cannot
// get there. Nor can the first step be taken back now. It is, before anything else is done once the disk is there again: the folder may go
// to the trash then, and no scan looks for what is missing in there.
func TestWhatCouldNotBeTakenBackIsTakenBackFirst(t *testing.T) {
	for _, then := range []string{"the folder is deleted", "the disk is attached no more"} {
		t.Run(then, func(t *testing.T) {
			e, disk, top := writableDisk(t)
			trash := filepath.Join(disk, ".keptbox", "trash")
			folder := e.mkdir(top, "Folder")
			e.upload(folder, "a.txt", "before", "")
			u, err := e.d.CreateUpload(e.ctx, e.user.ID, folder.ID, "a.txt", 5, "replace")
			if err != nil {
				t.Fatal(err)
			}
			away := false
			e.d.SetNow(func() time.Time {
				if aside, _ := os.ReadDir(trash); len(aside) > 0 && !away {
					away = true
					if err := os.Rename(disk, disk+"-away"); err != nil {
						t.Error(err)
					}
					if err := os.Mkdir(disk, 0o755); err != nil {
						t.Error(err)
					}
				}
				return time.Now()
			})
			if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("after")); err == nil || !away {
				t.Fatalf("it did not stop where it should have: %v", err)
			}
			if left, _ := os.ReadDir(disk); len(left) > 0 {
				t.Errorf("on the mount point: %v", left)
			}
			back := func() {
				t.Helper()
				if err := os.Remove(disk); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(disk+"-away", disk); err != nil {
					t.Fatal(err)
				}
			}
			if then == "the folder is deleted" {
				back()
				if err := e.d.Trash(e.ctx, e.user.ID, folder.ID, folder.Rev); err != nil {
					t.Fatal(err)
				}
				if got := readFile(t, filepath.Join(trash, folder.ID, "a.txt")); got != "before" {
					t.Errorf("in the folder in the trash: %q", got)
				}
				return
			}
			disks, err := e.d.ManagedDisks(e.ctx)
			if err != nil || len(disks) != 1 {
				t.Fatal(disks, err)
			}
			if err := e.d.RemoveDisk(e.ctx, disks[0].ID); err != nil {
				t.Fatal(err)
			}
			e.d.WaitDisks()
			back()
			e.mkdir(e.root, "Something else")
			if got := e.namesIn(e.root.ID); len(got) != 1 {
				t.Errorf("in My files: %v", got)
			}
			if _, err := os.Lstat(e.disk("Big")); err == nil {
				t.Error("a folder was made where the disk had shown")
			}
		})
	}
}

// What is taken back on one disk is taken back in its order, also when the disk comes back between two steps: a file's place is free only
// once what had come there is out of it again.
func TestWhatIsTakenBackGoesInItsOrder(t *testing.T) {
	e, disk, top := writableDisk(t)
	e.upload(top, "a.txt", "came", "")
	was, tmp := filepath.Join(disk, ".keptbox", "trash", "was"), filepath.Join(disk, ".keptbox", "uploads", "tmp")
	for _, p := range []string{filepath.Dir(was), filepath.Dir(tmp)} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(was, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(disk, disk+"-away"); err != nil {
		t.Fatal(err)
	}
	e.d.RenameBack(e.disk("Big/a.txt"), tmp)
	if err := os.Rename(disk+"-away", disk); err != nil {
		t.Fatal(err)
	}
	e.d.RenameBack(was, e.disk("Big/a.txt"))
	e.mkdir(e.root, "Something else")
	if got := readFile(t, filepath.Join(disk, "a.txt")); got != "before" {
		t.Errorf("in its place: %q", got)
	}
	if got := readFile(t, tmp); got != "came" {
		t.Errorf("what had come: %q", got)
	}
}

// A copy of the disk, or another one altogether, is put in its place while a change on it waits to be taken back. Its own file of that name is
// not what had come there: taken for it, it went where things on their way in are, to be cleared up, and nothing said so.
func TestWhatIsTakenBackIsNotAnotherDisksFile(t *testing.T) {
	for name, there := range map[string]string{"another disk": "of the other disk", "a copy of it": "before", "as long": "beforehand"} {
		t.Run(name, func(t *testing.T) {
			e, disk, top := writableDisk(t)
			f := e.upload(top, "a.txt", "before", "")
			var back func() []string
			e.d.SetBeforeCommit(func() error {
				if back != nil {
					return nil
				}
				back = e.leaves()
				at := time.Unix(1, 0)
				if name == "another disk" { // known by its size alone
					at = time.Now()
				}
				if err := errors.Join(os.Rename(disk, disk+"-away"), os.MkdirAll(filepath.Join(disk, "Films"), 0o755), os.MkdirAll(filepath.Join(disk, ".keptbox", "uploads"), 0o755),
					os.WriteFile(filepath.Join(disk, "a.txt"), []byte(there), 0o644), os.Chtimes(filepath.Join(disk, "a.txt"), at, at)); err != nil {
					t.Fatal(err)
				}
				return nil
			})
			if err := e.replaceWith(top, "a.txt", "afterwards")(); err == nil {
				t.Fatal("it went through")
			}
			e.d.SetBeforeCommit(nil)
			back()
			e.mkdir(e.root, "Next")
			if got, err := os.ReadFile(filepath.Join(disk, "a.txt")); err != nil || string(got) != there {
				t.Errorf("on the other disk: %q, %v", got, err)
			}
			if n, err := e.d.Get(e.ctx, e.user.ID, f.ID); err != nil || n.Rev != f.Rev {
				t.Errorf("the list says %+v, %v", n, err)
			}
		})
	}
}
