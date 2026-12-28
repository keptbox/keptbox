package pgrun

import (
	"os"
	"path/filepath"
	"testing"
)

// Somebody else on the machine can put a link where the socket's folder goes, and point it elsewhere once it was looked at.
func TestALinkIsNoSocketFolder(t *testing.T) {
	mine := filepath.Join(t.TempDir(), "mine")
	if err := os.Mkdir(mine, 0o755); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(t.TempDir(), "keptbox-pg-1")
	if err := os.Symlink(mine, at); err != nil {
		t.Fatal(err)
	}
	if err := makeSocketDir(at); err == nil {
		t.Error("a link was taken for the folder")
	}
	if fi, err := os.Stat(mine); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("what it leads to was changed: %v %v", fi.Mode(), err)
	}
	if err := os.Remove(at); err != nil {
		t.Fatal(err)
	}
	for range 2 { // made, and there already
		if err := makeSocketDir(at); err != nil {
			t.Fatal(err)
		}
	}
	if fi, err := os.Lstat(at); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Errorf("%v %v", fi, err)
	}
}
