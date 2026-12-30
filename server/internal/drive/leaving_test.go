package drive_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// A stop in the middle of deleting an account leaves its folder under a waiting name: a new account of the
// same name never finds it, and the next start finishes what was begun, either way.
func TestStopWhileDeletingAnAccount(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	files, trash := e.cfg.FilesDir(), filepath.Join(e.cfg.StateDir(), "trash")
	if err := os.MkdirAll(trash, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "bob", "keep.txt"), []byte("bob's"), 0o640); err != nil {
		t.Fatal(err)
	}

	// Stopped before the account went: the folder comes back to the account, whole.
	if err := os.Rename(filepath.Join(files, "bob"), filepath.Join(trash, "leaving-"+bob.ID)); err != nil {
		t.Fatal(err)
	}
	e.settle()
	if got := readFile(t, filepath.Join(files, "bob", "keep.txt")); got != "bob's" {
		t.Fatalf("bob's file after the start: %q", got)
	}

	// Stopped after the account went: never found by a new account, removed on the next start.
	gone := filepath.Join(trash, "leaving-01NOSUCHACCOUNT0000000000")
	if err := os.MkdirAll(gone, 0o750); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(gone, "old.txt"), []byte("old"), 0o640)
	e.settle()
	for _, p := range []string{gone, filepath.Join(trash, "account-01NOSUCHACCOUNT0000000000")} {
		if e.exists(p) {
			t.Errorf("still there: %s", p)
		}
	}

	// The folder cannot come back where something is in its place now: it stays where it is, nothing is
	// written over.
	if err := os.Rename(filepath.Join(files, "bob"), filepath.Join(trash, "leaving-"+bob.ID)); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(files, "bob"), 0o750)
	os.WriteFile(filepath.Join(files, "bob", "new.txt"), []byte("new"), 0o640)
	e.settle()
	if readFile(t, filepath.Join(trash, "leaving-"+bob.ID, "keep.txt")) != "bob's" || readFile(t, filepath.Join(files, "bob", "new.txt")) != "new" {
		t.Fatal("one folder was written over the other")
	}
}

// Deleting moves the folder out of its place before the account goes: what a stop at any point leaves, a new
// account of that name does not see.
func TestDeletedAccountFolderIsAsideBeforeTheAccountGoes(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	os.WriteFile(filepath.Join(e.cfg.FilesDir(), "bob", "keep.txt"), []byte("bob's"), 0o640)
	if err := e.d.DeleteAccount(e.ctx, bob.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	if e.exists(filepath.Join(e.cfg.FilesDir(), "bob")) || e.exists(filepath.Join(e.cfg.StateDir(), "trash", "leaving-"+bob.ID)) {
		t.Fatal("the folder is in its place or still waiting after a deletion that finished")
	}
}

// The trash emptied while an account is being deleted: it must not put the folder back between the move aside and
// the account's end, or the folder of a deleted account is in its place again for a new account of that name.
func TestEmptyingWhileAnAccountGoesLeavesItsFolderAside(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	os.WriteFile(filepath.Join(e.cfg.FilesDir(), "bob", "keep.txt"), []byte("bob's"), 0o640)
	leaving := filepath.Join(e.cfg.StateDir(), "trash", "leaving-"+bob.ID)
	var other sync.WaitGroup
	e.d.SetBeforeCommit(func() error {
		if _, err := os.Stat(leaving); err == nil {
			other.Go(func() { e.d.FinishDeleting(e.ctx) })
			time.Sleep(300 * time.Millisecond) // time for it to find the folder waiting
		}
		return nil
	})
	if err := e.d.DeleteAccount(e.ctx, bob.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	e.d.SetBeforeCommit(nil)
	other.Wait()
	if e.exists(filepath.Join(e.cfg.FilesDir(), "bob")) {
		t.Fatal("the deleted account's folder is back in its place")
	}
}

// Somebody deleted the files by hand first, or the folder with them. That account can go.
func TestAnAccountWhoseFilesWereDeletedByHandCanGo(t *testing.T) {
	for name, folder := range map[string]bool{"the files": false, "the folder too": true} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			anotherAdmin(t, e)
			e.upload(e.root, "a.txt", "one", "")
			if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
				t.Fatal(err)
			}
			p := e.disk("a.txt")
			if folder {
				p = filepath.Dir(p)
			}
			inside, _ := filepath.Glob(e.disk("*"))
			if !folder && len(inside) != 1 {
				t.Fatalf("%v", inside)
			}
			if err := os.RemoveAll(p); err != nil {
				t.Fatal(err)
			}
			if err := e.d.DeleteAccount(e.ctx, e.user.ID, "alice"); err != nil {
				t.Error(err)
			}
		})
	}
}
