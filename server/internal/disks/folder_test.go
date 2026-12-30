package disks

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// The folder a disk was mounted on is there and empty: nothing is made there, as far down as it may be asked for.
func TestNoFolderIsMadeWhereTheDiskWas(t *testing.T) {
	mount := t.TempDir()
	base := filepath.Join(mount, ".kept", "helpers")
	for _, p := range []string{base, filepath.Join(base, "a", "b")} {
		if err := MakeFolders(base, p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v", p, err)
		}
	}
	if err := MakeFolder(base); !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
	if left, _ := os.ReadDir(mount); len(left) != 0 {
		t.Errorf("made %v", left)
	}
	if err := os.Mkdir(filepath.Join(mount, ".kept"), 0o750); err != nil {
		t.Fatal(err)
	}
	for range 2 { // and it may be there already
		if err := errors.Join(MakeFolder(base), MakeFolders(base, base), MakeFolders(base, filepath.Join(base, "a", "b"))); err != nil {
			t.Fatal(err)
		}
	}
	if err := MakeFolders(base, filepath.Join(mount, "beside")); err == nil {
		t.Error("made a folder beside it")
	}
}
