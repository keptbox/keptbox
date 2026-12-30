package drive

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestChoosingStartsFromTheDisks(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	for _, p := range []string{"big-disk", "usb stick", "data-disk/kept", "not-a-mount"} {
		if err := os.MkdirAll(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	outside := t.TempDir()
	d := &Drive{diskRoots: []string{root}, home: home, dataDir: filepath.Join(root, "data-disk", "kept"), statfs: func(string) (int64, int64, bool) { return 0, 0, false }}
	info := `22 1 8:1 / / rw,relatime - ext4 /dev/sda1 rw
30 22 8:17 / ` + root + `/big-disk rw,relatime - ext4 /dev/sdb1 rw
31 22 8:33 / ` + root + `/usb\040stick rw - vfat /dev/sdc1 rw
32 22 0:44 / ` + root + `/big-disk rw - tmpfs tmpfs rw
33 22 8:49 / ` + root + `/data-disk rw - ext4 /dev/sdd1 rw
34 22 8:65 / ` + outside + ` rw - ext4 /dev/sde1 rw
35 22 0:5 / /proc rw - proc proc rw
garbage line`
	type seen struct {
		path, kind string
		data       bool
	}
	want := []seen{{home, PlaceMain, false}, {root + "/big-disk", PlaceDisk, false}, {root + "/data-disk", PlaceDisk, true}, {root + "/usb stick", PlaceDisk, false}, {root, "", false}}
	got := d.startPlaces(mountsIn(info))
	if len(got) != len(want) {
		t.Fatalf("offered %+v: want the main disk, the three disks below the root and the root; not the system's, not outside", got)
	}
	for i, w := range want {
		if (seen{got[i].Path, got[i].Kind, got[i].Data}) != w {
			t.Errorf("%d: %+v, want %+v", i, got[i], w)
		}
	}
	// The disk with the data is there to be opened; whole, it cannot be chosen.
	if _, err := d.CheckPlace(root + "/data-disk"); !errors.Is(err, ErrPlaceDataFolder) {
		t.Fatalf("the data's disk: %v", err)
	}
	if _, err := d.CheckPlace(root + "/big-disk"); err != nil {
		t.Fatal(err)
	}
}

func TestARootWithNothingButDisksInItIsNotShownBesideThem(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "e"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := &Drive{diskRoots: []string{root}, dataDir: t.TempDir(), statfs: func(string) (int64, int64, bool) { return 0, 0, false }}
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(root, 0o755) })
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	mounts := []mount{{root + "/e", "ext4"}}
	if got := d.startPlaces(mounts); len(got) != 1 || got[0].Path != root+"/e" {
		t.Fatalf("%+v", got)
	}
	if got := d.startPlaces(nil); len(got) != 1 || got[0].Path != root {
		t.Fatalf("a folder that is no disk must still be reached: %+v", got)
	}
}

func TestTheProgramsOwnFolderIsNotChosenInTheHomeFolder(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "apps", "KeptBox"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, "apps", "Music"), 0o755)
	d := &Drive{home: home, dataDir: t.TempDir(), program: filepath.Join(home, "apps", "KeptBox", "kept")}
	for _, p := range []string{"apps", "apps/KeptBox"} {
		if _, err := d.CheckPlace(filepath.Join(home, p)); !errors.Is(err, ErrPlaceProgram) {
			t.Errorf("%s: %v", p, err)
		}
	}
	if _, err := d.CheckPlace(filepath.Join(home, "apps", "Music")); err != nil {
		t.Error(err)
	}
}

// An empty folder is an unmounted disk, unless it carries the mark that was written on the disk itself.
func TestAnEmptyMountPointIsStillAway(t *testing.T) {
	dir := t.TempDir()
	if diskReady(dir) {
		t.Fatal("empty")
	}
	if err := os.MkdirAll(filepath.Join(dir, keptOnDisk, "uploads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if diskReady(dir) {
		t.Fatal("KeptBox's own folder alone does not make it there")
	}
	put := func(name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(keptOnDisk + "/uploads/left")
	if diskReady(dir) {
		t.Fatal("what an older version left on its way there does not either (ADR 0132)")
	}
	if err := makeEachFolder(dir, "bob"); !errors.Is(err, ErrDiskAway) {
		t.Fatalf("a person's folder on the mount point: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, eachFolder)); err == nil {
		t.Fatal("a person's folder was made on the mount point")
	}
	if _, _, err := (mountPoint{Path: dir}).open(".", true); !errors.Is(err, ErrDiskAway) {
		t.Fatalf("opened: %v", err)
	}
	put(keptOnDisk + "/trash/deleted")
	if !diskReady(dir) {
		t.Fatal("a disk with everything on it in the trash is there")
	}
	os.RemoveAll(filepath.Join(dir, keptOnDisk, "trash"))
	if err := (&Drive{}).MarkDisk(dir); err != nil || !diskReady(dir) {
		t.Fatalf("marked: %v", err)
	}
}

func TestNoHomeFolderWhereItWouldBeWrong(t *testing.T) {
	for _, h := range []string{"/", "/root", "", "/no/such/folder"} {
		t.Setenv("HOME", h)
		if rest, home := homeIn([]string{"/mnt", "~"}); home != "" || len(rest) != 1 {
			t.Errorf("HOME=%q: %v %q", h, rest, home)
		}
	}
	h := t.TempDir()
	t.Setenv("HOME", h)
	if _, home := homeIn([]string{"/mnt"}); home != "" {
		t.Error("offered though the settings leave it out")
	}
	if _, home := homeIn([]string{"~"}); home != h {
		t.Errorf("%q", home)
	}
}

// Chosen while its disk is away, /mnt/disk is an empty folder of the system's disk: not to be marked.
func TestAnEmptyFolderOfTheSystemsDiskIsNotMarked(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	systemDisk = dir
	t.Cleanup(func() { systemDisk = "/" })
	d := &Drive{home: home}
	d.markIfThere(dir)
	if diskReady(dir) {
		t.Fatal("an empty mount point was marked as a disk")
	}
	d.markIfThere(home) // in the home folder no disk is mounted
	if !diskReady(home) {
		t.Fatal("not marked")
	}
}
