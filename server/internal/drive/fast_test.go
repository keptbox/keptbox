package drive_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// The database in a folder of its own, on a fast disk (ADR 0139): KeptBox's alone, as the data folder is.

// A disk can be attached whole with the fast folder on it: KeptBox's own folder is not among what it shows.
func TestTheFastFolderIsLeftOutOfADisk(t *testing.T) {
	for _, at := range []string{"", "apps/keptbox"} { // the disk itself is the folder named, or one below
		t.Run("at "+at, func(t *testing.T) {
			e, disk := setupRootsFast(t, "", cmpOr(at, "."))
			state := e.cfg.FastState()
			if err := os.WriteFile(filepath.Join(state, "secret-of-keptbox.txt"), []byte("kept"), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{state, filepath.Join(state, "thumbs")} {
				if _, err := e.d.CheckPlace(p); !errors.Is(err, drive.ErrPlaceDataFolder) {
					t.Errorf("a backup place at %s: %v", p, err)
				}
				if _, err := e.d.AttachDisk(e.ctx, e.user.ID, drive.DiskSpec{Name: "Inside", Path: p, Layout: drive.LayoutShared}); !errors.Is(err, drive.ErrPlaceDataFolder) {
					t.Errorf("a disk at %s: %v", p, err)
				}
				for _, here := range []drive.PlaceHere{e.d.LookAtPlace(p), e.d.LookAtDiskPlace(p)} {
					if here.Choose || here.Write {
						t.Errorf("a folder can be made in %s: %+v", p, here)
					}
				}
			}
			if _, err := e.d.CheckPlace(disk); !errors.Is(err, drive.ErrPlaceDataFolder) { // backups are sorted out, and what is not theirs goes
				t.Errorf("a backup place around the database: %v", err)
			}
			hidden, _, _ := strings.Cut(at, "/")
			if here := e.d.LookAtDiskPlace(disk); !here.Choose || here.Hides != hidden {
				t.Errorf("the disk, to attach: %+v", here)
			}
			e.attach(drive.DiskSpec{Name: "Fast", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
			if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
				t.Fatal(err)
			}
			top := e.child(e.root.ID, "Fast")
			if got := e.namesIn(top.ID); !slices.Equal(got, []string{"Films"}) {
				t.Fatalf("shows %v", got)
			}
			if found, _ := e.d.Search(e.ctx, e.user.ID, "secret-of-keptbox", 10); len(found) != 0 {
				t.Fatalf("found: %v", found)
			}
			films := e.child(top.ID, "Films")
			for _, name := range []string{cmpOr(hidden, ".kept"), strings.ToUpper(cmpOr(hidden, ".kept"))} {
				if n, err := e.d.Mkdir(e.ctx, e.user.ID, top.ID, name, true); err == nil {
					t.Errorf("a folder %s in its place: %+v", name, n)
				}
				if _, err := e.d.Update(e.ctx, e.user.ID, films.ID, films.Rev, drive.Change{Name: &name}); err == nil {
					t.Errorf("renamed to %s, into its place", name)
				}
			}
			if _, err := os.Stat(e.cfg.FastMark()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The database is written to all the time. Were its folder watched with the disk it is on, that would be scanned for ever.
func TestTheFastFolderOnADiskCausesNoScan(t *testing.T) {
	for _, at := range []string{".", "apps/keptbox"} {
		t.Run(at, func(t *testing.T) {
			e, disk := setupRootsFast(t, "", at)
			other := filepath.Join(disk, "other server", ".kept") // nor another server's
			put(t, filepath.Join(other, "kept-data"), "x")
			e.attach(drive.DiskSpec{Name: "Fast", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
			f := e.follow(nil)
			put(t, filepath.Join(e.cfg.FastState(), "scratch"), "x")
			put(t, filepath.Join(e.cfg.FastState(), "thumbs", "a-1-256.jpg"), "x")
			put(t, filepath.Join(other, "scratch"), "x")
			if at != "." { // the folder that holds it is passed over whole
				put(t, filepath.Join(e.cfg.FastDir, "KeptBox.txt"), "x")
			}
			if got := f.rest(); len(got) != 0 {
				t.Fatalf("scanned: %v", got)
			}
			put(t, filepath.Join(disk, "Films", "n.mkv"), "n")
			f.sees("Fast/Films/n.mkv")
		})
	}
}

func TestEitherDiskAwayStopsTheServer(t *testing.T) {
	e, _ := setupRootsFast(t, "", "apps")
	if err := e.d.StorageProblem(); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{e.cfg.FastDir, e.cfg.DataDir} {
		if err := os.Rename(dir, dir+".away"); err != nil {
			t.Fatal(err)
		}
		if err := e.d.StorageProblem(); !errors.Is(err, drive.ErrStorageOffline) {
			t.Fatalf("without %s: %v", dir, err)
		}
		if err := os.Rename(dir+".away", dir); err != nil {
			t.Fatal(err)
		}
		if err := e.d.StorageProblem(); err != nil {
			t.Fatal(err)
		}
	}
}

// The room set aside is for the database, so it is on its disk. And with that one full nothing that is sent can be written down, whatever room there
// is for the files.
func TestTheDiskOfTheDatabaseIsFull(t *testing.T) {
	e, disk := setupRootsFast(t, "", "apps")
	const plenty = 5 << 40
	files, fast := int64(plenty), int64(plenty)
	e.d.SetStatfs(func(p string) (int64, int64, bool) {
		if strings.HasPrefix(p, e.cfg.FastDir) {
			return fast, 2 * plenty, true
		}
		return files, 2 * plenty, true
	})
	if free, _, ok := e.d.QuickSpace(); !ok || free != plenty {
		t.Fatalf("%d %v", free, ok)
	}
	if err := e.d.EnsureBallast(); err != nil {
		t.Fatal(err)
	}
	reserve := filepath.Join(e.cfg.FastState(), "reserve")
	if there(filepath.Join(e.cfg.StateDir(), "reserve")) || !there(reserve) {
		t.Fatal("the room is not set aside where the database is")
	}
	send := func() error {
		_, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "a.bin", 5, "")
		return err
	}
	if err := errors.Join(send(), e.d.Full()); err != nil {
		t.Fatal(err)
	}
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	big := e.child(e.root.ID, "Big")
	fast = drive.DiskReserve - 1
	if err := send(); !errors.Is(err, drive.ErrDiskFull) {
		t.Fatalf("an upload: %v", err)
	}
	if _, err := e.d.CreateUpload(e.ctx, e.user.ID, big.ID, "a.bin", 5, ""); !errors.Is(err, drive.ErrDiskFull) {
		t.Fatalf("an upload to another disk: %v", err)
	}
	if err := e.d.Full(); !errors.Is(err, drive.ErrDiskFull) {
		t.Fatalf("a picture: %v", err)
	}
	files = 1 << 20 // the big disk's room is not the database's
	fast = plenty
	if e.d.StorageProblem(); !there(reserve) {
		t.Fatal("given up though the database has room")
	}
	files, fast = plenty, 1<<20
	if e.d.StorageProblem(); there(reserve) {
		t.Fatal("kept, and nobody can sign in")
	}
	fast = plenty
	if err := send(); err != nil {
		t.Fatal(err)
	}
}

// Either folder may hold all it may (a NAS gives a shared folder a limit) with the disk saying that there is plenty. SQLite calls that a fault of the
// disk: it is not taken for gone, and uploads wait.
func TestEitherFolderHoldsAllItMay(t *testing.T) {
	for _, which := range []string{"files", "database"} {
		t.Run(which, func(t *testing.T) {
			e, _ := setupRootsFast(t, "", "apps")
			at, full := e.cfg.StateDir(), false
			if which == "database" {
				at = e.cfg.FastState()
			}
			drive.ImagineQuotaAt(t, func(p string) bool { return full && filepath.Dir(p) == at })
			fault := errors.New("disk I/O error: input/output error (1546)")
			if err := e.d.StorageError(fault); !errors.Is(err, drive.ErrStorageOffline) {
				t.Fatalf("with room: %v", err)
			}
			full = true
			if err := e.d.StorageError(fault); !errors.Is(err, drive.ErrDiskFull) {
				t.Fatalf("without: %v", err)
			}
			if _, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "a.bin", 5, ""); !errors.Is(err, drive.ErrDiskFull) {
				t.Fatalf("an upload meanwhile: %v", err)
			}
			full = false
			if _, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "a.bin", 5, ""); err != nil {
				t.Fatalf("an upload after: %v", err)
			}
		})
	}
}

func there(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func cmpOr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
