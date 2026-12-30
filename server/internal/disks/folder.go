package disks

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// MakeFolder makes a folder in one that is there, unless it is there itself. os.MkdirAll would make the ones above it too, and so begin the
// data folder anew on the empty folder that a disk leaves when it goes.
func MakeFolder(p string) error {
	if err := os.Mkdir(p, 0o750); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}

// MakeFolders makes p, and what is missing above it as far as base, which has to be there.
func MakeFolders(base, p string) error {
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.MkdirAll(rel, 0o750)
}
