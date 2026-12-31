package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// signpost is a file in the data folder named at start that says the data is elsewhere, so that
// moving to a bigger disk never changes the start command (ADR 0025).
const signpost = "location"

// ErrDiskMissing means the data is not where it should be, which nearly always means a disk that
// is not connected. Starting anyway would look like an empty new server.
var ErrDiskMissing = errors.New("data missing")

// ErrMoved: this is the old copy that a move left, and not the data.
var ErrMoved = errors.New("the data are elsewhere")

// HasData says whether a folder holds a server's data. It looks for the database, or the mark a server
// leaves in its state folder (ADR 0040: on PostgreSQL there is no database file), not for the folder
// around them: that one can exist on the system disk, under a disk that is not mounted.
func HasData(dir string) bool {
	for _, name := range []string{"db.sqlite", dataMark} {
		if st, err := os.Stat(filepath.Join(dir, ".kept", name)); err == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// Seen is the data folder as a server saw it when it began to start. Its disk may go at any moment from then on.
type Seen struct {
	SQLite bool // the database is among them
	c      Config
	state  fs.FileInfo // nil when there were no data
	fast   fs.FileInfo // the fast folder, nil without one
}

// See looks at the data folder.
func (c Config) See() Seen {
	state, err := os.Stat(c.StateDir())
	if err != nil || !HasData(c.DataDir) {
		state = nil
	}
	var fast fs.FileInfo
	if c.FastDir != "" {
		fast, _ = os.Stat(c.FastState())
	}
	file, err := os.Stat(c.DBPath())
	return Seen{state != nil && err == nil && file.Mode().IsRegular(), c, state, fast}
}

// StillThere answers ErrDiskMissing when there were data and they are not there any more, or in another folder under the same name.
func (s Seen) StillThere() error {
	if s.state == nil {
		return nil
	}
	if now, err := os.Stat(s.c.StateDir()); err != nil || !os.SameFile(s.state, now) {
		return fmt.Errorf("%w: %s had this server's data a moment ago", ErrDiskMissing, s.c.DataDir)
	}
	if s.c.FastDir == "" {
		return nil
	}
	if now, err := os.Stat(s.c.FastState()); s.fast == nil || err != nil || !os.SameFile(s.fast, now) {
		return fmt.Errorf("%w: %s had this server's database a moment ago", ErrDiskMissing, s.c.FastDir)
	}
	return nil
}

// EnsureDirs is Config.EnsureDirs, for where there may be data already.
func (s Seen) EnsureDirs() error {
	if s.state == nil {
		return s.c.EnsureDirs()
	}
	if err := s.StillThere(); err != nil {
		return err
	}
	return s.c.ensureIn()
}

// dataMark is the file a server leaves in its state folder: data lives here, whatever the database.
const dataMark = "kept-data"

// DataMark is where that file is.
func (c Config) DataMark() string { return filepath.Join(c.StateDir(), dataMark) }

// markData leaves the mark, once the folders are made.
func (c Config) markData() {
	path := c.DataMark()
	if _, err := os.Stat(path); err == nil {
		return
	}
	os.WriteFile(path, []byte("KeptBox keeps its data in this folder; the files are in files/.\n"), 0o640)
}

// Follow gives the folder the data really is in: dir, or where its signpost points.
func Follow(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, signpost))
	if errors.Is(err, os.ErrNotExist) {
		if to, err := os.ReadFile(filepath.Join(dir, movedMark)); err == nil {
			return "", fmt.Errorf("%w: they were moved from %s to %s, and the file here that says so (%s) is gone. This is the old copy. Say where they are with: kept move --found <folder>. Nothing was changed", ErrMoved, dir, strings.TrimSpace(string(to)), signpost)
		}
		return dir, nil
	}
	if err != nil {
		return "", fmt.Errorf("read the data location: %w", err)
	}
	target := strings.TrimSpace(string(b))
	if !filepath.IsAbs(target) {
		return "", fmt.Errorf("%s does not hold a full path; nothing was started", filepath.Join(dir, signpost))
	}
	if !HasData(target) {
		return "", fmt.Errorf("%w: KeptBox keeps its data in %s, and it is not there. Is the disk connected and mounted? If it now has another path, say so with: kept move --found <folder>. Nothing was changed", ErrDiskMissing, target)
	}
	return target, nil
}

// movedMark is in the old copy that a move leaves: with the signpost beside it gone, it would start as if nothing had been moved, as old as it
// is, and with PostgreSQL on the very database of the server that is used.
const movedMark = ".kept/moved-to"

// LeaveMoved marks dir as the old copy of target, and Unmoved takes that back for one that is to be used again.
func LeaveMoved(dir, target string) error {
	return writeDown(filepath.Join(dir, movedMark), target+"\n", 0o640)
}

func Unmoved(dir string) error {
	if err := os.Remove(filepath.Join(dir, movedMark)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// PointTo makes dir's signpost name target. It is replaced in one step: a crash leaves the old
// location or the new one, never half a path.
func PointTo(dir, target string) error {
	return replaceWith(filepath.Join(dir, signpost), target+"\n", 0o640)
}

// toDisk has the disk write down a file, or the names in a folder. Tests watch it.
var toDisk = (*os.File).Sync

// replaceWith puts text in the place of the file at path, whole or not at all, and answers once the disk has it, its name as well: the signpost
// lies on another disk than the data. Lost with the power it would have the server start with the old copy, a day's changes ago.
func replaceWith(path, text string, mode os.FileMode) error {
	tmp := path + ".tmp"
	err := writeDown(tmp, text, mode)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	syncNames(filepath.Dir(path))
	return nil
}

// writeDown writes text into the file at path, and answers once the disk has it.
func writeDown(path, text string, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err == nil {
		err = toDisk(f)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		syncNames(filepath.Dir(path))
	}
	return err
}

// SyncNames has the disk write down the names in a folder.
func SyncNames(dir string) { syncNames(dir) }

// Not every disk can be asked for this, and the file itself is there.
func syncNames(dir string) {
	if f, err := os.Open(dir); err == nil {
		toDisk(f)
		f.Close()
	}
}

// mountRoots are where disks get mounted. An unmounted disk leaves an empty folder here, on the
// system disk, which looks just like a place for a new server.
var mountRoots = []string{"/mnt", "/media", "/run/media"}

// onSystemDisk is a variable so tests can say which disk a folder is on.
var onSystemDisk = sameDiskAsRoot

// CheckNewData refuses to create a data folder in a place that looks like a disk that is not
// mounted. Whoever really wants that says so with --new-data.
func (c Config) CheckNewData() error {
	if c.NewData || HasData(c.DataDir) {
		return nil
	}
	if b, err := os.ReadFile(c.DataSeen); err == nil && string(b) == c.DataDir {
		return fmt.Errorf("%w: %s held this server's data when it was last started here, and now it is empty. Is the disk connected and mounted? To start a new server there, add --new-data, or make the container anew (docker compose down, then docker compose up -d)", ErrDiskMissing, c.DataDir)
	}
	if IsFast(c.FastWanted) {
		return fmt.Errorf("%w: %s holds the database of a KeptBox, and here (%s) there are none of its files. Is their disk connected and mounted?", ErrDiskMissing, c.FastWanted, c.DataDir)
	}
	if WithoutItsDisk(c.DataDir) {
		return fmt.Errorf("%w: %s has no data, and it is on the system disk, not on a disk of its own. Is the disk connected and mounted? To start a new server there, add --new-data", ErrDiskMissing, c.DataDir)
	}
	return nil
}

// NoteData leaves word outside of the data folder that the data is there, where there is a place for that. Docker makes an empty folder for a
// disk or a NAS that is not mounted when the machine starts, which is not that of a new server. The same container knows better.
func (c Config) NoteData() error {
	if c.DataSeen == "" {
		return nil
	}
	if b, err := os.ReadFile(c.DataSeen); err == nil && string(b) == c.DataDir {
		return nil // written once, and not cut in two by a stop at one of the later starts
	}
	return writeDown(c.DataSeen, c.DataDir, 0o600)
}

// WithoutItsDisk reports whether a folder is where disks get mounted, with no disk mounted there now.
func WithoutItsDisk(dir string) bool {
	return slices.ContainsFunc(mountRoots, func(root string) bool {
		return dir != root && strings.HasPrefix(dir, root+string(filepath.Separator))
	}) && onSystemDisk(dir)
}
