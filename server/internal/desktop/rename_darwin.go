package desktop

import (
	"errors"

	"golang.org/x/sys/unix"
)

// renameNew looks and renames in one step. A disk of another system's (exFAT, a network share) may not know how.
func renameNew(from, to string) error {
	err := unix.RenamexNp(from, to, unix.RENAME_EXCL)
	if !errors.Is(err, unix.ENOTSUP) && !errors.Is(err, unix.EINVAL) {
		return err
	}
	return renameReserved(from, to)
}
