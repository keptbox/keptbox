//go:build unix

package drive

import (
	"errors"
	"io"
	"os"

	"github.com/keptbox/keptbox/server/internal/ids"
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
	var is unix.Stat_t
	if err := unix.Fstatat(sfd, from, &is, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if t := is.Mode & unix.S_IFMT; t != unix.S_IFREG && t != unix.S_IFDIR {
		return errors.New("not a regular file")
	}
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
	tmp := names.Fit(to, "."+ids.New()+partialEnd) // one of its own: what is left of a move that was cut off is in nobody's way (dropPartials)
	out, err := openAt(dfd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return err
	}
	// Each of these decides whether the file is deleted where it was: a full disk is said by the copy, or only by the sync or the close.
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = asItWas(sfd, from, is)
	}
	if err == nil {
		at := unix.NsecToTimespec(st.ModTime().UnixNano())
		unix.UtimesNanoAt(dfd, tmp, []unix.Timespec{at, at}, unix.AT_SYMLINK_NOFOLLOW) // the same file still, where the disk can say so
		err = renameNoReplace(dfd, tmp, dfd, to)
		if errors.Is(err, unix.EEXIST) {
			err = ErrDiskConflict
		}
	}
	if err != nil {
		unix.Unlinkat(dfd, tmp, 0)
		return err
	}
	if whileMovingAcross != nil {
		whileMovingAcross()
	}
	err = unix.Fsync(dfd)
	if !errors.Is(err, unix.EIO) && !errors.Is(err, unix.ENOSPC) && !errors.Is(err, unix.EDQUOT) {
		err = asItWas(sfd, from, is) // what a person has there now was never copied: it stays. And not every disk can sync a folder
	}
	if err == nil {
		err = unix.Unlinkat(sfd, from, 0)
	}
	if err != nil && !errors.Is(err, unix.ENOENT) && unix.Fstatat(sfd, from, &is, unix.AT_SYMLINK_NOFOLLOW) == nil { // it is where it was: the copy goes, or it would be in the way of the next try
		unix.Unlinkat(dfd, to, 0)
	}
	return err
}

// whileMovingAcross is for tests: called when the copy is in its place, and the file still in its own.
var whileMovingAcross func()

// asItWas says whether name is still the file of was, with nothing written to it since: a copy of a large one takes minutes, and whoever has the
// folder open over the network may save it meanwhile. Its number is not asked (ADR 0133): there are disks that give another one at each look.
func asItWas(dfd int, name string, was unix.Stat_t) error {
	var now unix.Stat_t
	if err := unix.Fstatat(dfd, name, &now, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if now.Mode&unix.S_IFMT != was.Mode&unix.S_IFMT || now.Size != was.Size || !keptTime(was.Mtim.Nano(), now.Mtim.Nano()) {
		return ErrStale
	}
	return nil
}

// openAt opens name in the folder dfd, never following a symbolic link there.
func openAt(dfd int, name string, flags int) (*os.File, error) {
	fd, err := unix.Openat(dfd, name, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o640)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: name, Err: err}
	}
	return os.NewFile(uintptr(fd), name), nil
}
