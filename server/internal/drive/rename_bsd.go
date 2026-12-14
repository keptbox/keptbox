//go:build unix && !linux

package drive

import "golang.org/x/sys/unix"

// renameNoReplace: these systems have no portable RENAME_NOREPLACE; renameAt
// has checked the destination just before.
func renameNoReplace(sfd int, from string, dfd int, to string) error {
	return unix.Renameat(sfd, from, dfd, to)
}
