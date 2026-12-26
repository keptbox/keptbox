//go:build unix

package drive

import (
	"errors"
	"io"
	"os"

	"github.com/keptbox/keptbox/server/internal/names"
	"golang.org/x/sys/unix"
)

// renameAt renames from (in folder src) to to (in folder dst), relative to
// the open folders, so nothing on the way is looked up again by path. It
// never replaces an existing entry, except the same entry under another case
// on a case-insensitive file system.
func renameAt(src *os.File, from string, dst *os.File, to string) error {
	sfd, dfd := int(src.Fd()), int(dst.Fd())
	var tst unix.Stat_t
	if err := unix.Fstatat(dfd, to, &tst, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		var fst unix.Stat_t
		if err := unix.Fstatat(sfd, from, &fst, unix.AT_SYMLINK_NOFOLLOW); err != nil || fst.Dev != tst.Dev || fst.Ino != tst.Ino {
			return ErrDiskConflict
		}
		// The same file, but a second name of it (a hard link) is in the way as any other: renaming the one onto the
		// other does nothing and says nothing.
		var sd, dd unix.Stat_t
		if unix.Fstat(sfd, &sd) != nil || unix.Fstat(dfd, &dd) != nil || sd.Dev != dd.Dev || sd.Ino != dd.Ino || names.Key(from) != names.Key(to) {
			return ErrDiskConflict
		}
		return unix.Renameat(sfd, from, dfd, to) // the same entry: a case-only rename
	} else if !errors.Is(err, unix.ENOENT) {
		return err
	}
	err := renameNoReplace(sfd, from, dfd, to)
	switch {
	case errors.Is(err, unix.EEXIST):
		return ErrDiskConflict
	case errors.Is(err, unix.EXDEV):
		return moveAcross(sfd, from, dfd, to)
	}
	return err
}

// moveAcross copies a regular file to another file system, then removes the
// source. Used when the data folder spans mounts (e.g. files/ on a NAS).
func moveAcross(sfd int, from string, dfd int, to string) error {
	in, err := openAt(sfd, from, unix.O_RDONLY)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("moving folders across file systems is not supported yet")
	}
	tmp := names.Fit(to, ".kept-partial")
	out, err := openAt(dfd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = renameNoReplace(dfd, tmp, dfd, to)
		if errors.Is(err, unix.EEXIST) {
			err = ErrDiskConflict
		}
	}
	if err != nil {
		unix.Unlinkat(dfd, tmp, 0)
		return err
	}
	unix.Fsync(dfd)
	return unix.Unlinkat(sfd, from, 0)
}

// openAt opens name in the folder dfd, never following a symbolic link there.
func openAt(dfd int, name string, flags int) (*os.File, error) {
	fd, err := unix.Openat(dfd, name, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o640)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: name, Err: err}
	}
	return os.NewFile(uintptr(fd), name), nil
}
