package config

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func dataIn(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".kept"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".kept", "db.sqlite"), nil, 0o640); err != nil {
		t.Fatal(err)
	}
}

func TestDataIsFollowedToItsDisk(t *testing.T) {
	named, disk := t.TempDir(), t.TempDir()
	dataIn(t, disk)
	if got, err := Follow(named); err != nil || got != named {
		t.Fatalf("no signpost: %q %v", got, err)
	}
	if err := PointTo(named, disk); err != nil {
		t.Fatal(err)
	}
	if got, err := Follow(named); err != nil || got != disk {
		t.Fatalf("%q %v", got, err)
	}
	cfg, err := Load([]string{"--data-dir", named}, func(string) string { return "" }, os.Stderr)
	if err != nil || cfg.DataDir != disk || cfg.Signpost != named {
		t.Fatalf("%+v %v", cfg, err)
	}
}

// The heart of it: a disk that is not there must never look like a new, empty server.
func TestAMissingDiskStopsTheStart(t *testing.T) {
	named, disk := t.TempDir(), t.TempDir()
	if err := PointTo(named, filepath.Join(disk, "keptbox")); err != nil {
		t.Fatal(err)
	}
	_, err := Load([]string{"--data-dir", named}, func(string) string { return "" }, os.Stderr)
	if !errors.Is(err, ErrDiskMissing) || !strings.Contains(err.Error(), "--found") {
		t.Fatalf("got %v", err)
	}
	if entries, _ := os.ReadDir(disk); len(entries) != 0 {
		t.Fatal("something was created in place of the disk")
	}
}

// Requests made while the disk was gone can leave a .kept folder on the system disk.
func TestAFolderLeftBehindIsNotData(t *testing.T) {
	named, disk := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(disk, ".kept", "uploads"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := PointTo(named, disk); err != nil {
		t.Fatal(err)
	}
	if _, err := Follow(named); !errors.Is(err, ErrDiskMissing) {
		t.Fatalf("got %v", err)
	}
}

func TestASignpostWithoutAFullPathIsRefused(t *testing.T) {
	named := t.TempDir()
	if err := os.WriteFile(filepath.Join(named, signpost), []byte("disk/keptbox\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Follow(named); err == nil {
		t.Fatal("followed a relative path")
	}
}

func TestPointingLeavesNoTemporaryFile(t *testing.T) {
	named := t.TempDir()
	if err := PointTo(named, "/mnt/a"); err != nil {
		t.Fatal(err)
	}
	if err := PointTo(named, "/mnt/b"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(named)
	if len(entries) != 1 {
		t.Fatalf("%v", entries)
	}
	b, _ := os.ReadFile(filepath.Join(named, signpost))
	if string(b) != "/mnt/b\n" {
		t.Fatalf("%q", b)
	}
}

func TestANewServerOnAnUnmountedDiskIsRefused(t *testing.T) {
	old := onSystemDisk
	defer func() { onSystemDisk = old }()
	for _, c := range []struct {
		path     string
		system   bool
		newData  bool
		refused  bool
		scenario string
	}{
		{"/mnt/hdd/keptbox", true, false, true, "the disk is not mounted"},
		{"/media/pi/HDD/kept", true, false, true, "automount folder without its disk"},
		{"/run/media/pi/HDD/kept", true, false, true, "automount folder without its disk"},
		{"/mnt/hdd/keptbox", false, false, false, "the disk is mounted"},
		{"/mnt/hdd/keptbox", true, true, false, "asked for by hand"},
		{"/srv/kept", true, false, false, "a normal place on the system disk"},
		{"/home/pi/data", true, false, false, "a normal place on the system disk"},
		{"/mntfoo/x", true, false, false, "only looks like /mnt"},
	} {
		onSystemDisk = func(string) bool { return c.system }
		err := Config{DataDir: c.path, NewData: c.newData}.CheckNewData()
		if (err != nil) != c.refused {
			t.Errorf("%s: %s: %v", c.scenario, c.path, err)
		}
	}
}

// A container is started again while the NAS behind its data folder is not mounted yet: the folder is there and empty.
func TestAnEmptyFolderWhereTheDataWasBeginsNoServer(t *testing.T) {
	dir, seen := t.TempDir(), filepath.Join(t.TempDir(), "seen")
	c, err := Load(nil, func(k string) string { return map[string]string{"KEPT_DATA_DIR": dir, "KEPT_DATA_SEEN": seen}[k] }, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CheckNewData(); err != nil {
		t.Fatal("the first start:", err)
	}
	if err := c.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := c.NoteData(); err != nil {
		t.Fatal(err)
	}
	if err := c.CheckNewData(); err != nil {
		t.Error("with its data:", err)
	}
	before, err := os.Stat(seen)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(seen, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if err := c.NoteData(); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(seen); err != nil || !os.SameFile(before, after) || !after.ModTime().Equal(time.Unix(1, 0)) {
		t.Error("written again, and a stop in the middle of that would have lost it:", err)
	}
	nowhere := c
	nowhere.DataSeen = t.TempDir()
	if err := nowhere.NoteData(); err == nil {
		t.Error("nobody is told that it could not be noted")
	}
	if err := os.RemoveAll(c.StateDir()); err != nil {
		t.Fatal(err)
	}
	if err := c.CheckNewData(); !errors.Is(err, ErrDiskMissing) {
		t.Error("with an empty folder:", err)
	}
	other := c
	other.DataDir = t.TempDir()
	if err := other.CheckNewData(); err != nil {
		t.Error("another folder:", err)
	}
	c.NewData = true
	if err := c.CheckNewData(); err != nil {
		t.Error("said that it is meant:", err)
	}
}

func TestDataThatIsThereIsNeverRefused(t *testing.T) {
	old := onSystemDisk
	defer func() { onSystemDisk = old }()
	onSystemDisk = func(string) bool { return true }
	dir := t.TempDir()
	dataIn(t, dir)
	if err := (Config{DataDir: dir}).CheckNewData(); err != nil {
		t.Fatal(err)
	}
}

func TestNamingTheDataFolderMeansTheChoiceIsMade(t *testing.T) {
	none := func(string) string { return "" }
	dir := t.TempDir()
	env := func(k string) string {
		if k == "KEPT_DATA_DIR" {
			return dir
		}
		return ""
	}
	for name, c := range map[string]struct {
		args []string
		env  func(string) string
		want bool
	}{
		"nothing said": {nil, none, false},
		"a flag":       {[]string{"--data-dir", dir}, none, true},
		"the variable": {nil, env, true},
		// Docker's image: /data to start with, and the disk still asked about (KEPT_ASK_DISK).
		"the variable, the disk still asked": {nil, func(k string) string {
			if k == "KEPT_ASK_DISK" {
				return "true"
			}
			return env(k)
		}, false},
		"a flag beats it": {[]string{"--data-dir", dir}, func(k string) string {
			if k == "KEPT_ASK_DISK" {
				return "1"
			}
			return ""
		}, true},
	} {
		cfg, err := Load(c.args, c.env, os.Stderr)
		if err != nil || cfg.DataDirGiven != c.want {
			t.Errorf("%s: %+v %v", name, cfg.DataDirGiven, err)
		}
	}
}

// The signpost lies on another disk than the data: lost with the power, the server started with the old copy. So it is on the disk with its name
// before a move is said to be done.
func TestTheSignpostIsOnTheDisk(t *testing.T) {
	was := toDisk
	defer func() { toDisk = was }()
	named := t.TempDir()
	if err := os.Mkdir(filepath.Join(named, ".kept"), 0o750); err != nil {
		t.Fatal(err)
	}
	disk := map[string]string{} // what a power cut leaves
	toDisk = func(f *os.File) error {
		if fi, err := f.Stat(); err != nil || !fi.IsDir() {
			return err
		}
		in, err := os.ReadDir(f.Name())
		for _, e := range in {
			if !e.IsDir() {
				b, _ := os.ReadFile(filepath.Join(f.Name(), e.Name()))
				disk[e.Name()] = string(b)
			}
		}
		return err
	}
	if err := PointTo(named, "/mnt/a"); err != nil {
		t.Fatal(err)
	}
	if disk[signpost] != "/mnt/a\n" {
		t.Fatalf("the signpost: %q", disk)
	}
	if err := LeaveMoved(named, "/mnt/a"); err != nil {
		t.Fatal(err)
	}
	if disk["moved-to"] != "/mnt/a\n" {
		t.Fatalf("the mark of the old copy: %q", disk)
	}
	toDisk = func(*os.File) error { return errors.New("the disk is gone") }
	if PointTo(named, "/mnt/b") == nil || LeaveMoved(named, "/mnt/b") == nil {
		t.Fatal("said yes to what the disk did not take")
	}
	if b, _ := os.ReadFile(filepath.Join(named, signpost)); string(b) != "/mnt/a\n" {
		t.Fatalf("%q", b)
	}
}
