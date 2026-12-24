package drive

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// What people are told when the disk under the server is the problem (ADR 0025).
var (
	ErrStorageOffline  = errors.New("the disk with your files is not available right now; nothing was lost, check that it is connected and mounted")
	ErrStorageReadOnly = errors.New("the disk with your files has become read-only, so nothing can be saved; your files can still be there, check the disk")
	// Files on a disk may belong to another user there: a container running as root made them (Spotizerr),
	// and KeptBox, never root, may not move or delete them.
	ErrDiskPermission    = errors.New("KeptBox has no permission for this on the server's disk, often because another program or container made it; whoever runs the server can give it to the user KeptBox runs as")
	ErrFileTooBigForDisk = errors.New("this file is too big for the file system of the server's disk")
)

const (
	// The ballast is a file kept only to be given up. Signing in writes to the database, so on a
	// completely full disk nobody could get in to make room: this is the room for that.
	ballastSize    = 64 << 20
	ballastRelease = 32 << 20 // let go of it below this much free space
	ballastMinFree = 1 << 30  // only set one aside with this much free space
)

// StorageProblem says whether the disk is there, at every request. An answer a few seconds old let
// uploads through to the system disk the moment the disk went. It costs a stat and a statfs, which
// are answered from memory: nothing is written, so a memory card does not wear and a disk can
// still spin down.
func (d *Drive) StorageProblem() error {
	if d.marker == "" {
		return nil
	}
	if _, err := os.Stat(d.marker); err != nil {
		return ErrStorageOffline
	}
	if free, _, ok := d.statfs(d.dataDir); ok && free < ballastRelease {
		d.ReleaseBallast()
	}
	return nil
}

// StorageError turns what the system said into something people can act on, or nil when the
// error is about something else.
func StorageError(err error) error {
	text := err.Error()
	switch {
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT), strings.Contains(text, "database or disk is full"):
		return ErrDiskFull
	case errors.Is(err, syscall.EROFS), strings.Contains(text, "readonly database"):
		return ErrStorageReadOnly
	case errors.Is(err, syscall.EIO), errors.Is(err, syscall.ENOTCONN), errors.Is(err, syscall.ENODEV),
		errors.Is(err, syscall.ENXIO), errors.Is(err, syscall.ESTALE), strings.Contains(text, "disk I/O error"):
		return ErrStorageOffline
	case errors.Is(err, fs.ErrPermission): // EACCES and EPERM
		return ErrDiskPermission
	case errors.Is(err, syscall.EFBIG):
		return ErrFileTooBigForDisk
	}
	return nil
}

func (d *Drive) ballast() string { return filepath.Join(d.dataDir, ".kept", "reserve") }

// EnsureBallast sets the room aside again once there is plenty. Its bytes are random: zeros would
// take no room on a compressing file system.
func (d *Drive) EnsureBallast() error {
	if _, err := os.Stat(d.ballast()); err == nil || !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if free, _, ok := d.statfs(d.dataDir); !ok || free < ballastMinFree {
		return nil
	}
	tmp := d.ballast() + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	_, err = io.CopyN(f, rand.Reader, ballastSize)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, d.ballast())
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("set room aside: %w", err)
	}
	return nil
}

// ReleaseBallast gives the room up, so that people can sign in and delete something.
func (d *Drive) ReleaseBallast() {
	if err := os.Remove(d.ballast()); err == nil {
		d.log.Warn("the disk is full: gave up the room set aside, so people can still sign in and make room")
	}
}
