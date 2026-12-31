package disks

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const pi = `22 28 0:21 / /sys rw shared:7 - sysfs sysfs rw
28 1 179:2 / / rw,noatime shared:1 - ext4 /dev/mmcblk0p2 rw
30 28 179:1 / /boot/firmware rw shared:2 - vfat /dev/mmcblk0p1 rw
40 28 8:1 / /mnt/My\040Disk rw shared:3 - ext4 /dev/sda1 rw
41 28 8:17 / /media/pi/WIN rw shared:4 - fuseblk /dev/sdb1 rw,user_id=0
42 28 8:33 / /mnt/stick rw shared:5 - exfat /dev/sdc1 rw
43 28 8:49 / /mnt/old rw shared:6 - vfat /dev/sdd1 rw
44 28 0:50 / /mnt/nas rw shared:7 - nfs4 nas:/share rw
45 40 8:1 /sub /srv/bind rw shared:3 - ext4 /dev/sda1 rw
`

func machine(t *testing.T, text string) {
	t.Helper()
	old := mounted
	t.Cleanup(func() { mounted = old })
	mounted = func() []Mount { return parseMountinfo(strings.NewReader(text)) }
}

func TestAPathWithASpaceIsRead(t *testing.T) {
	m := parseMountinfo(strings.NewReader(pi))
	if m[3].Point != "/mnt/My Disk" || m[3].Type != "ext4" || m[3].Source != "/dev/sda1" {
		t.Fatalf("%+v", m[3])
	}
}

func TestAFolderYetToBeMadeBelongsToTheDiskAboveIt(t *testing.T) {
	all := parseMountinfo(strings.NewReader(pi))
	for path, want := range map[string]string{
		"/mnt/My Disk/keptbox/new": "/dev/sda1",
		"/mnt/My Diskette/x":       "/dev/mmcblk0p2",
		"/home/pi/data":            "/dev/mmcblk0p2",
		"/mnt/nas/kept":            "nas:/share",
	} {
		if m, ok := mountOf(all, path); !ok || m.Source != want {
			t.Errorf("%s: %+v", path, m)
		}
	}
}

func TestWhatEachFileSystemMeans(t *testing.T) {
	machine(t, pi)
	for _, c := range []struct {
		path               string
		problems, warnings int
	}{
		{"/mnt/My Disk/keptbox", 0, 0},
		{"/media/pi/WIN/keptbox", 0, 1},
		{"/mnt/stick/keptbox", 0, 2},
		{"/mnt/old/keptbox", 1, 0},
		{"/mnt/nas/keptbox", 1, 0},
	} {
		r := Check(c.path)
		if len(r.Problems) != c.problems || len(r.Warnings) != c.warnings {
			t.Errorf("%s: %+v", c.path, r)
		}
	}
}

func TestOnlyRealDisksAreOffered(t *testing.T) {
	oldRoom, oldFolder := room, isFolder
	t.Cleanup(func() { room, isFolder = oldRoom, oldFolder })
	room = func(string) (int64, int64, bool) { return 100, 200, true }
	isFolder = func(path string) bool { return path != "/mnt/hostname" } // Docker mounts files too
	machine(t, `28 1 179:2 / / rw - ext4 /dev/mmcblk0p2 rw
30 28 179:1 / /boot/firmware rw - vfat /dev/mmcblk0p1 rw
31 28 179:3 / /var/log rw - ext4 /dev/mmcblk0p3 rw
40 28 8:1 / /mnt/big rw - ext4 /dev/sda1 rw
41 40 8:1 /again /mnt/big/bind rw - ext4 /dev/sda1 rw
42 28 8:2 / /mnt/old rw - vfat /dev/sda2 rw
43 28 0:50 / /mnt/nas rw - nfs4 nas:/share rw
44 28 8:3 / /mnt/hostname rw - ext4 /dev/sda3 rw
45 28 8:4 / /run/media/pi/WIN rw - fuseblk /dev/sdb1 rw
46 28 0:60 / /run/user/1000 rw - tmpfs tmpfs rw
47 28 8:5 / /mnt/wsl-c rw - 9p drvfs rw
`)
	got := List("/home/pi/data")
	var paths []string
	for _, p := range got {
		paths = append(paths, p.Path)
	}
	if strings.Join(paths, " ") != "/home/pi/data /mnt/big /run/media/pi/WIN" {
		t.Fatalf("%v", paths)
	}
	if !got[0].Current || !got[0].Card || got[1].Card {
		t.Fatalf("%+v", got)
	}
}

func TestADockerVolumeLeavesNothingToChoose(t *testing.T) {
	oldRoom, oldFolder := room, isFolder
	t.Cleanup(func() { room, isFolder = oldRoom, oldFolder })
	room = func(string) (int64, int64, bool) { return 100, 200, true }
	isFolder = func(path string) bool { return path == "/data" }
	machine(t, `28 1 0:40 / / rw - overlay overlay rw
40 28 8:1 /var/lib/kept /data rw - ext4 /dev/sda1 rw
41 28 8:1 /etc/hostname /etc/hostname rw - ext4 /dev/sda1 rw
`)
	if got := List("/data"); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestTheBiggerDiskIsRecommendedOnlyWhenItIsClearlyBetter(t *testing.T) {
	big := []Place{{Current: true, Writable: true, FreeBytes: 40}, {Writable: true, FreeBytes: 900}}
	recommend(big)
	if big[0].Recommended || !big[1].Recommended {
		t.Fatalf("%+v", big)
	}
	close := []Place{{Current: true, Writable: true, FreeBytes: 100}, {Writable: true, FreeBytes: 110}}
	recommend(close)
	if !close[0].Recommended || close[1].Recommended {
		t.Fatalf("%+v", close)
	}
	locked := []Place{{Current: true, Writable: true, FreeBytes: 40}, {Writable: false, FreeBytes: 900}}
	recommend(locked)
	if !locked[0].Recommended {
		t.Fatalf("a disk nobody can write to: %+v", locked)
	}
}

func TestAChosenDiskGetsItsOwnFolder(t *testing.T) {
	if got := Folder(Place{Path: "/mnt/big"}); got != "/mnt/big/keptbox" {
		t.Fatal(got)
	}
	if got := Folder(Place{Path: "/srv/kept", Current: true}); got != "/srv/kept" {
		t.Fatal(got)
	}
}

func TestACopyKeepsContentModesAndTimes(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	write(t, from, "files/alice/a.txt", "hello")
	write(t, from, ".kept/db.sqlite", "db")
	write(t, from, "location", "not this")
	old := mustStat(t, filepath.Join(from, "files/alice/a.txt")).ModTime().Add(-48 * 3600e9)
	if err := os.Chtimes(filepath.Join(from, "files/alice/a.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	skip := func(rel string) bool { return rel == "location" }
	if _, err := Copy(from, to, skip, nil); err != nil {
		t.Fatal(err)
	}
	if err := Same(from, to, skip, nil); err != nil {
		t.Fatal(err)
	}
	if got := mustStat(t, filepath.Join(to, "files/alice/a.txt")).ModTime(); !got.Equal(old) {
		t.Fatalf("time %v, want %v: the scanner would take it for changed", got, old)
	}
	if _, err := os.Stat(filepath.Join(to, "location")); err == nil {
		t.Fatal("copied what was to be left out")
	}
	if n, err := Size(from, skip); err != nil || n != 7 {
		t.Fatalf("%d %v", n, err)
	}
}

func TestAWrongCopyIsNoticed(t *testing.T) {
	for name, change := range map[string]func(to string){
		"a changed byte": func(to string) { os.WriteFile(filepath.Join(to, "a"), []byte("hellO"), 0o640) },
		"cut short":      func(to string) { os.WriteFile(filepath.Join(to, "a"), []byte("hell"), 0o640) },
		"too long":       func(to string) { os.WriteFile(filepath.Join(to, "a"), []byte("hello!"), 0o640) },
		"missing":        func(to string) { os.Remove(filepath.Join(to, "a")) },
	} {
		from, to := t.TempDir(), t.TempDir()
		write(t, from, "a", "hello")
		if _, err := Copy(from, to, nil, nil); err != nil {
			t.Fatal(err)
		}
		change(to)
		if err := Same(from, to, nil, nil); err == nil {
			t.Errorf("%s went unnoticed", name)
		}
	}
}

func TestALargeFileIsComparedToTheEnd(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	big := make([]byte, 3<<20+5)
	if err := os.WriteFile(filepath.Join(from, "a"), big, 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(from, to, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := Same(from, to, nil, nil); err != nil {
		t.Fatal(err)
	}
	big[len(big)-1] = 1
	if err := os.WriteFile(filepath.Join(to, "a"), big, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := Same(from, to, nil, nil); err == nil {
		t.Fatal("the last byte went unnoticed")
	}
}

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
}

func mustStat(t *testing.T, p string) os.FileInfo {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestWhetherAFolderTellsOfItsChanges(t *testing.T) {
	at := func(lines ...string) Mounts {
		return parseMountinfo(strings.NewReader("1 0 8:1 / / rw - ext4 /dev/sda1 rw\n" + strings.Join(lines, "\n")))
	}
	big := "2 1 8:17 / /mnt/big rw - ext4 /dev/sdb1 rw"
	for name, c := range map[string]struct {
		all          Mounts
		tells, waits bool
	}{
		"a disk":                     {at(big), true, false},
		"a Windows disk":             {at("2 1 8:17 / /mnt/big rw - fuseblk /dev/sdb1 rw"), true, false},
		"nothing mounted there":      {at(), true, false},
		"a share":                    {at("2 1 0:9 / /mnt/big rw - cifs //nas/x rw"), false, false},
		"a pool":                     {at("2 1 0:9 / /mnt/big rw - fuse.mergerfs a:b rw"), false, false},
		"a share inside a disk":      {at(big, "3 2 0:9 / /mnt/big/films/nas rw - nfs4 nas:/x rw"), false, false},
		"a share beside the folder":  {at(big, "3 2 0:9 / /mnt/big/filmsnas rw - nfs4 nas:/x rw"), true, false},
		"another mounted over it":    {at(big, "3 2 0:9 / /mnt/big rw - nfs4 nas:/x rw"), false, false},
		"mounted when gone to":       {at("2 1 0:9 / /mnt/big rw - autofs systemd-1 rw"), false, true},
		"mounted since it was asked": {at("2 1 0:9 / /mnt/big rw - autofs systemd-1 rw", big), true, false},
		"nothing known":              {nil, false, false},
	} {
		if _, tells, waits := c.all.Under("/mnt/big/films"); tells != c.tells || waits != c.waits {
			t.Errorf("%s: tells %v, waits %v", name, tells, waits)
		}
	}
	for name, c := range map[string]struct {
		all    Mounts
		pooled bool
	}{
		"a disk":                 {at(big), false},
		"a share":                {at("2 1 0:9 / /mnt/big rw - cifs //nas/x rw"), false},
		"a pool":                 {at("2 1 0:9 / /mnt/big rw - fuse.mergerfs a:b rw"), true},
		"Unraid's":               {at("2 1 0:9 / /mnt/big rw - fuse.shfs shfs rw"), true},
		"a pool inside a disk":   {at(big, "3 2 0:9 / /mnt/big/films/all rw - fuse.mergerfs a:b rw"), true},
		"a share inside a pool":  {at("2 1 0:9 / /mnt/big rw - fuse.mergerfs a:b rw", "3 2 0:9 / /mnt/big/films/nas rw - nfs4 nas:/x rw"), false},
		"a share beside, a pool": {at("2 1 0:9 / /mnt/big rw - fuse.mergerfs a:b rw", "3 2 0:9 / /mnt/big/nas rw - nfs4 nas:/x rw"), true},
		"a cloud":                {at("2 1 0:9 / /mnt/big rw - fuse.rclone gdrive: rw"), false},
		"nothing known":          {nil, false},
	} {
		if pooled := c.all.Pooled("/mnt/big/films"); pooled != c.pooled {
			t.Errorf("%s: a pool %v", name, pooled)
		}
	}
	key := func(m Mounts) string { k, _, _ := m.Under("/mnt/big/films"); return k }
	if key(at()) == key(at(big)) || key(at(big)) == key(at(big, "3 2 0:9 / /mnt/big/films/x rw - ext4 /dev/sdc1 rw")) {
		t.Error("a mount that matters does not show")
	}
	if key(at(big)) == key(at("2 1 8:17 /other /mnt/big rw - ext4 /dev/sdb1 rw")) {
		t.Error("another folder of the same disk mounted there does not show")
	}
	if key(at(big)) != key(at("9 1 0:40 / /run/x rw - tmpfs t rw", big)) {
		t.Error("a mount elsewhere shows")
	}
}

// With the database on another disk, what is said of a pool or a share for its sake is not said.
func TestWhatIsSaidOfADiskWithTheFilesAlone(t *testing.T) {
	r := Report{Type: "fuse.shfs", Problems: []string{netNote, "too small"}, Warnings: []string{noOwners, fuseNote}}
	if got := r.OfFiles(); got.Type != r.Type || !slices.Equal(got.Problems, []string{"too small"}) || !slices.Equal(got.Warnings, []string{noOwners}) {
		t.Errorf("%+v", got)
	}
	if len(r.Problems) != 2 || len(r.Warnings) != 2 {
		t.Errorf("the report itself was changed: %+v", r)
	}
}
