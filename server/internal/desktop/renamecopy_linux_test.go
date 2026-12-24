package desktop

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/hanwen/go-fuse/v2/fuse"
)

func trashFiles(t *testing.T, e *Engine) []string {
	t.Helper()
	var found []string
	filepath.WalkDir(e.abs(trashDir), func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			found = append(found, p)
		}
		return nil
	})
	return found
}

// An editor's save on a disk without hard links keeps a copy of the old file, with its mode when the system
// lets it be given (on FAT or exFAT it may not, and the save goes on).
func TestSaveByRenameKeepsCopy(t *testing.T) {
	e := viewEngine(t)
	for name, mode := range map[string]os.FileMode{"notes.txt": 0644, "notes.tmp": 0600} {
		if err := os.WriteFile(e.abs(name), []byte(name), mode); err != nil {
			t.Fatal(err)
		}
	}
	e, v := renameViewOn(t, e, func(string, string) error { return syscall.EPERM }, "notes.txt", "notes.tmp")
	if code := v.Rename(nil, &fuse.RenameIn{InHeader: fuse.InHeader{NodeId: 1}, Newdir: 1}, "notes.tmp", "notes.txt"); code != fuse.OK {
		t.Fatal("save by rename failed:", code)
	}
	got := trashFiles(t, e)
	if len(got) != 1 {
		t.Fatalf("safety copies %v", got)
	}
	b, _ := os.ReadFile(got[0])
	fi, _ := os.Stat(got[0])
	if string(b) != "notes.txt" || fi.Mode().Perm() != 0644 {
		t.Errorf("copy %q, mode %v", b, fi.Mode())
	}
}

// A rename the system refuses leaves no extra link or copy of the target in the trash.
func TestRefusedRenameLeavesNoCopy(t *testing.T) {
	e := viewEngine(t)
	if err := os.Mkdir(e.abs("folder"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.abs("file"), []byte("words"), 0600); err != nil {
		t.Fatal(err)
	}
	e, v := renameViewOn(t, e, os.Link, "folder", "file")
	if code := v.Rename(nil, &fuse.RenameIn{InHeader: fuse.InHeader{NodeId: 1}, Newdir: 1}, "folder", "file"); code == fuse.OK {
		t.Fatal("a folder replaced a file")
	}
	if got := trashFiles(t, e); len(got) != 0 {
		t.Fatalf("left in the trash: %v", got)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if n := len(e.copies.files); n != 0 {
		t.Fatalf("%d safety copies listed", n)
	}
}

func renameViewOn(t *testing.T, e *Engine, link func(string, string) error, names ...string) (*Engine, fuse.RawFileSystem) {
	t.Helper()
	e.publish(false)
	if err := e.prepare(); err != nil {
		t.Fatal(err)
	}
	v := e.ViewWithLink(link)
	for _, name := range names {
		var out fuse.EntryOut
		if code := v.Lookup(nil, &fuse.InHeader{NodeId: 1}, name, &out); code != fuse.OK {
			t.Fatal(name, code)
		}
	}
	return e, v
}
