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

	"github.com/keptbox/keptbox/server/internal/disks"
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
	if d.fastMarker != "" {
		if _, err := os.Stat(d.fastMarker); err != nil {
			return ErrStorageOffline
		}
	}
	if free, _, ok := d.statfs(d.quickDir); ok && free < ballastRelease {
		d.ReleaseBallast(false)
	}
	return nil
}

// OrAway is err, or that the disk is away where something was only not found because of that.
func (d *Drive) OrAway(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrVersionNotFound) {
		if away := d.StorageProblem(); away != nil {
			return away
		}
	}
	return err
}

// ownFolder makes a folder of KeptBox's own in the data folder, and those above it as far as the state folder, which is only made at a start:
// where that is missing, or the one the accounts' folders are in, the disk is.
func (d *Drive) ownFolder(p string) error {
	err := disks.MakeFolder(p)
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if state := filepath.Join(d.dataDir, ".kept"); p == state || !inside(p, state) || filepath.Dir(p) == state {
		return ErrStorageOffline
	}
	if err := d.ownFolder(filepath.Dir(p)); err != nil {
		return err
	}
	return disks.MakeFolder(p)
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

// StorageError is that of the package, but for a folder that holds all it may (a quota, as a NAS gives a shared folder): SQLite calls that a fault
// of the disk, and the server took the disk for gone and started again, for ever (ADR 0135).
func (d *Drive) StorageError(err error) error {
	known := StorageError(err)
	if errors.Is(known, ErrStorageOffline) && d.anyFull(func(state string) bool { return takesNothing(state, d.statfs) }) {
		known = ErrDiskFull
	}
	if errors.Is(known, ErrDiskFull) {
		d.tight.Add(1)
	}
	return known
}

// isTight says whether something did not fit a while ago and there still is not much room. Uploads wait for that: with the numbers of the disk
// saying that there is plenty, a phone that backs up its photos took each piece that was given up for a person to sign in with.
func (d *Drive) isTight() bool {
	seen := d.tight.Load()
	if seen == 0 {
		return false
	}
	if d.anyFull(func(state string) bool { return isFull(tryMuch(filepath.Join(state, "room-much"))) }) {
		return true
	}
	return !d.tight.CompareAndSwap(seen, 0) // else something did not fit while this was asked
}

// anyFull asks about the disk of the database, and about that of the files where it is another (ADR 0139).
func (d *Drive) anyFull(full func(state string) bool) bool {
	return full(d.quickDir) || d.quickDir != d.stateDir && full(d.stateDir)
}

// quickFull says whether only the reserve is left on the disk of the database, where that is not the one of the files: nothing that is sent can be
// written down then, whatever room there is for the files.
func (d *Drive) quickFull() bool {
	if d.quickDir == d.stateDir {
		return false
	}
	free, _, ok := d.statfs(d.quickDir)
	return ok && free < DiskReserve
}

// QuickSpace is DiskSpace for the disk of the database and the small pictures; ok is false when they are in the data folder.
func (d *Drive) QuickSpace() (free, total int64, ok bool) {
	if d.quickDir == d.stateDir {
		return 0, 0, false
	}
	return d.statfs(d.quickDir)
}

// takesNothing says whether a state folder takes nothing more: the disk is full, or the folder holds all it may, of which the numbers of the disk say
// nothing. It writes a little to find that out, so it is asked only when something could not be written, and at a start.
func takesNothing(state string, statfs func(string) (free, total int64, ok bool)) bool {
	if free, _, ok := statfs(state); ok && free < ballastRelease {
		return true
	}
	return isFull(tryRoom(filepath.Join(state, "room")))
}

func isFull(err error) bool { return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) }

// Tests imagine a quota here.
var (
	tryRoom = func(p string) error {
		defer os.Remove(p)
		return writeRandom(p, 1<<20, nil)
	}
	tryMuch = func(p string) error {
		defer os.Remove(p)
		return writeRandom(p, 1<<20, func(f *os.File) error { return hasRoom(f, 256<<20) })
	}
)

// writeRandom makes the file p with size bytes that no file system can make smaller, on the disk. first may look at the open file before.
func writeRandom(p string, size int64, first func(*os.File) error) error {
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if first != nil {
		err = first(f)
	}
	if err == nil {
		_, err = io.CopyN(f, rand.Reader, size)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// pieces are the files of the ballast in the order they are given up. The first goes as soon as the disk is nearly full. What fills it is often
// another program (a log, a container), which goes on and takes that room as well: so the last is kept until somebody was told that the
// disk is full, or the server starts (ADR 0135).
var pieces = []struct {
	name          string
	size, minFree int64
}{
	{"reserve", 64 << 20, ballastMinFree},
	{"reserve-last", 16 << 20, 256 << 20},
}

func piece(state string, i int) string { return filepath.Join(state, pieces[i].name) }

// GiveUpRoom deletes them in a state folder that has not the database any more: they are kept for that.
func GiveUpRoom(state string) {
	for i := range pieces {
		os.Remove(piece(state, i))
	}
}

// EnsureBallast sets the room aside again once there is plenty, the last piece first: it needs less. The bytes are random: zeros would
// take no room on a compressing file system.
func (d *Drive) EnsureBallast() error {
	for i := len(pieces) - 1; i >= 0; i-- {
		if err := d.setAside(piece(d.quickDir, i), pieces[i].size, pieces[i].minFree); err != nil {
			return err
		}
	}
	return nil
}

func (d *Drive) setAside(p string, size, minFree int64) error {
	if _, err := os.Stat(p); err == nil || !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if free, _, ok := d.statfs(d.quickDir); !ok || free < minFree {
		return nil
	}
	tmp := p + ".tmp"
	// Twice as much again has to be left where a folder may hold only so much: what was just given up for a person would be taken back.
	err := writeRandom(tmp, size, func(f *os.File) error { return hasRoom(f, 3*size) })
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		os.Remove(tmp)
		if isFull(err) {
			return nil
		}
		return fmt.Errorf("set room aside: %w", err)
	}
	return nil
}

// ReleaseBallast gives the room up, so that people can sign in and delete something. The last piece goes only when asked says that somebody's
// change could not be written, and when there still is no room.
func (d *Drive) ReleaseBallast(asked bool) {
	if err := os.Remove(piece(d.quickDir, 0)); err == nil {
		d.log.Warn("the disk is full: gave up the room set aside, so people can still sign in and make room")
		return
	}
	if !asked || !takesNothing(d.quickDir, d.statfs) {
		return
	}
	if err := os.Remove(piece(d.quickDir, 1)); err == nil {
		d.log.Warn("the disk is still full: gave up the last of the room set aside. Another program may be filling it")
	}
}

var statfsAtStart = statfs // tests have their own

// TakesNothing says whether a state folder has no room for anything more.
func TakesNothing(state string) bool { return takesNothing(state, statfsAtStart) }

// RoomToStart gives up one piece when the state folder with the database takes nothing more: opening it needs a little, and a server that does not
// start lets nobody delete anything. It is asked before the database is opened, and answers whether there was a piece.
func RoomToStart(state string) bool {
	if !TakesNothing(state) {
		return false
	}
	for i := range pieces {
		if os.Remove(piece(state, i)) == nil {
			return true
		}
	}
	return false
}
