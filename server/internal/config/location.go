package config

import (
	"errors"
	"fmt"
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

// dataMark is the file a server leaves in its state folder: data lives here, whatever the database.
const dataMark = "kept-data"

// markData leaves the mark, once the folders are made.
func (c Config) markData() {
	path := filepath.Join(c.StateDir(), dataMark)
	if _, err := os.Stat(path); err == nil {
		return
	}
	os.WriteFile(path, []byte("KeptBox keeps its data in this folder; the files are in files/.\n"), 0o640)
}

// Follow gives the folder the data really is in: dir, or where its signpost points.
func Follow(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, signpost))
	if errors.Is(err, os.ErrNotExist) {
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

// PointTo makes dir's signpost name target. It is replaced in one step: a crash leaves the old
// location or the new one, never half a path.
func PointTo(dir, target string) error {
	tmp := filepath.Join(dir, signpost+".tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	_, err = f.WriteString(target + "\n")
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(dir, signpost))
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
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
	if WithoutItsDisk(c.DataDir) {
		return fmt.Errorf("%w: %s has no data, and it is on the system disk, not on a disk of its own. Is the disk connected and mounted? To start a new server there, add --new-data", ErrDiskMissing, c.DataDir)
	}
	return nil
}

// WithoutItsDisk reports whether a folder is where disks get mounted, with no disk mounted there now.
func WithoutItsDisk(dir string) bool {
	return slices.ContainsFunc(mountRoots, func(root string) bool {
		return dir != root && strings.HasPrefix(dir, root+string(filepath.Separator))
	}) && onSystemDisk(dir)
}
