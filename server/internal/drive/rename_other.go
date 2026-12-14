//go:build !unix

package drive

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// renameAt on platforms without *at system calls: by path, after a check.
// The folders were opened safely (see safefs.go), but can in principle be
// swapped between that and the rename.
func renameAt(src *os.File, from string, dst *os.File, to string) error {
	f, t := filepath.Join(src.Name(), from), filepath.Join(dst.Name(), to)
	if fi, err := os.Lstat(t); err == nil {
		if s, serr := os.Lstat(f); serr != nil || !os.SameFile(fi, s) {
			return ErrDiskConflict
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(f, t)
}
