//go:build !windows

package desktop

import (
	"io/fs"
	"os"
)

// nameTaken is for tests: it runs between taking a name and giving it to the file.
var nameTaken = func() {}

// renameReserved is for disks that cannot rename "unless there is one" in one step (exFAT, a network share). It
// takes the name first, with an empty file only one program can make, and puts the file over that. What another
// program wrote there meanwhile stays. A folder needs none of it: no folder with something in it is ever replaced.
func renameReserved(from, to string) error {
	own, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if own.IsDir() {
		if _, err := os.Lstat(to); err == nil {
			return fs.ErrExist
		}
		return os.Rename(from, to)
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	nameTaken()
	if now, err := os.Lstat(to); err == nil && now.Size() > 0 {
		return fs.ErrExist
	}
	if err := os.Rename(from, to); err != nil {
		if now, look := os.Lstat(to); look == nil && now.Size() == 0 {
			os.Remove(to)
		}
		return err
	}
	return nil
}
