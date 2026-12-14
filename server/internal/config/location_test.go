package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
