package drive

import (
	"errors"

	"golang.org/x/sys/unix"
)

// renameNoReplace renames atomically without replacing: if something
// appears at the destination at the last moment (a change made outside
// KeptBox), the rename fails instead of destroying it. File systems
// without RENAME_NOREPLACE fall back to a plain rename after the check that
// renameAt already made.
func renameNoReplace(sfd int, from string, dfd int, to string) error {
	err := unix.Renameat2(sfd, from, dfd, to, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) {
		return unix.Renameat(sfd, from, dfd, to)
	}
	return err
}
