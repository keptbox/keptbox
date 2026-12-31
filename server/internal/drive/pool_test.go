package drive_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// On a pool (Unraid's shares, mergerfs) a folder's number says where it is and not which it is. These tests run on an ordinary disk, and what the server
// knows of the numbers is changed to what it would be there. On a real pool all tests of this package say the same (ADR 0140).

func (e *env) pool() { e.d.SetRenumbers(func(string) bool { return true }) }

// movedFolders gives the folders the server knows other numbers than they have.
func (e *env) movedFolders() {
	e.t.Helper()
	if _, err := e.db.Exec(`UPDATE nodes SET disk_ino = disk_ino + 1000000000 WHERE kind = 'dir' AND parent_id IS NOT NULL`); err != nil {
		e.t.Fatal(err)
	}
}

// sameNumber gives the folder id the number of what is at path.
func (e *env) sameNumber(id, path string) {
	e.t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE nodes SET disk_ino = ? WHERE id = ?`, int64(fi.Sys().(*syscall.Stat_t).Ino), id); err != nil {
		e.t.Fatal(err)
	}
}

func must(t *testing.T, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

func TestAFolderMovedOnAPoolStaysItself(t *testing.T) {
	e := setup(t)
	e.pool()
	trip := e.mkdir(e.root, "Trip")
	day, empty, was := e.mkdir(trip, "Day 1"), e.mkdir(trip, "Empty"), e.mkdir(trip, "Was full")
	a, b := e.upload(trip, "a.jpg", "a", ""), e.upload(day, "b.jpg", "b", "")
	gone, alone := e.upload(was, "gone.txt", "gone", ""), e.mkdir(e.root, "Alone")
	e.housekeeping()
	must(t, os.Remove(e.disk("Trip", "Was full", "gone.txt")), os.MkdirAll(e.disk("Old"), 0o750))
	e.housekeeping()
	if _, err := e.d.Get(e.ctx, e.user.ID, gone.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Fatal(err)
	}
	must(t, os.Rename(e.disk("Trip"), e.disk("Old", "Trip 2025")), os.Rename(e.disk("Alone"), e.disk("Old", "Alone 2")))
	e.movedFolders()
	if res := e.housekeeping(); res.Added != 0 || res.Removed != 0 || res.Withheld != 0 {
		t.Errorf("%+v", res)
	}
	for at, id := range map[string]string{"Old/Trip 2025": trip.ID, "Old/Trip 2025/Day 1": day.ID, "Old/Trip 2025/Empty": empty.ID, "Old/Trip 2025/Was full": was.ID,
		"Old/Trip 2025/a.jpg": a.ID, "Old/Trip 2025/Day 1/b.jpg": b.ID, "Old/Alone 2": alone.ID} {
		if got := e.mustFind(at); got.ID != id {
			t.Errorf("%s is something new", at)
		}
	}
	if res := e.housekeeping(); res.Changed() {
		t.Errorf("once more: %+v", res)
	}
}

// Many folders are made in the same moment by a program. An empty one in a folder that was moved is known by its name in there, whatever other empty one that
// is gone too had its time: it neither gets that one's shares nor makes the folder around it something new.
func TestAnEmptyFolderInAMovedOneIsNotAnotherOfTheSameTime(t *testing.T) {
	for _, first := range []string{"A", "Z"} { // looked at before the other, and after
		e := setup(t)
		e.pool()
		trip := e.mkdir(e.root, "Trip")
		a, was := e.upload(trip, "a.jpg", "a", ""), e.mkdir(trip, "Was full")
		time.Sleep(10 * time.Millisecond) // two that were made in one moment, and are not in a folder that is known, say nothing: some machines have 4 ms for one
		alone := e.mkdir(e.root, "Alone")
		gone := e.upload(was, "gone.txt", "gone", "")
		e.upload(e.root, "other.txt", "other", "")
		e.housekeeping()
		must(t, os.Remove(e.disk("Trip", "Was full", "gone.txt")))
		e.housekeeping()
		if _, err := e.d.Get(e.ctx, e.user.ID, gone.ID); !errors.Is(err, drive.ErrNotFound) {
			t.Fatal(err)
		}
		var at int64
		must(t, e.db.QueryRow(`SELECT disk_mtime FROM nodes WHERE id = ?`, alone.ID).Scan(&at))
		must(t, os.Chtimes(e.disk("Trip", "Was full"), time.Unix(0, at), time.Unix(0, at)),
			os.Rename(e.disk("Trip"), e.disk(first+" trip")), os.Rename(e.disk("Alone"), e.disk("M alone")))
		e.movedFolders()
		if res := e.housekeeping(); res.Added != 0 || res.Removed != 0 {
			t.Errorf("%s: %+v", first, res)
		}
		for path, id := range map[string]string{first + " trip": trip.ID, first + " trip/Was full": was.ID, first + " trip/a.jpg": a.ID, "M alone": alone.ID} {
			if got := e.mustFind(path); got.ID != id {
				t.Errorf("%s: %s is something else", first, path)
			}
		}
	}
}

// A folder that got some of another's files is not that other one.
func TestAFolderThatGotFilesOfAnotherOnAPoolIsItsOwn(t *testing.T) {
	for name, move := range map[string]func(e *env) error{
		"with something else in it": func(e *env) error {
			return errors.Join(os.WriteFile(e.disk("New", "mine.txt"), []byte("mine"), 0o640),
				os.Rename(e.disk("Shared", "a.txt"), e.disk("New", "a.txt")), os.Rename(e.disk("Shared", "b.txt"), e.disk("New", "b.txt")), os.Remove(e.disk("Shared")))
		},
		"with one of the two": func(e *env) error {
			return errors.Join(os.Rename(e.disk("Shared", "a.txt"), e.disk("New", "a.txt")), os.RemoveAll(e.disk("Shared")))
		},
		"with those of two folders": func(e *env) error {
			return errors.Join(os.Rename(e.disk("Shared", "a.txt"), e.disk("New", "a.txt")), os.Rename(e.disk("Shared", "b.txt"), e.disk("New", "b.txt")),
				os.Rename(e.disk("Private", "p.txt"), e.disk("New", "p.txt")), os.Remove(e.disk("Shared")), os.Remove(e.disk("Private")))
		},
		"with something else in a folder in it": func(e *env) error {
			return errors.Join(os.Mkdir(e.disk("New", "Sub"), 0o750), os.WriteFile(e.disk("New", "Sub", "mine.txt"), []byte("mine"), 0o640),
				os.Rename(e.disk("Shared", "a.txt"), e.disk("New", "a.txt")), os.Rename(e.disk("Shared", "b.txt"), e.disk("New", "b.txt")), os.Remove(e.disk("Shared")))
		},
		"with an empty folder more": func(e *env) error {
			return errors.Join(os.Mkdir(e.disk("New", "Sub"), 0o750),
				os.Rename(e.disk("Shared", "a.txt"), e.disk("New", "a.txt")), os.Rename(e.disk("Shared", "b.txt"), e.disk("New", "b.txt")), os.Remove(e.disk("Shared")))
		},
		"with a link in it": func(e *env) error {
			return errors.Join(os.Symlink("/etc/hostname", e.disk("New", "link")),
				os.Rename(e.disk("Shared", "a.txt"), e.disk("New", "a.txt")), os.Rename(e.disk("Shared", "b.txt"), e.disk("New", "b.txt")), os.Remove(e.disk("Shared")))
		},
		"while the old one is there": func(e *env) error {
			return errors.Join(os.Rename(e.disk("Shared", "a.txt"), e.disk("New", "a.txt")), os.Rename(e.disk("Shared", "b.txt"), e.disk("New", "b.txt")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			e.pool()
			shared, private := e.mkdir(e.root, "Shared"), e.mkdir(e.root, "Private")
			a := e.upload(shared, "a.txt", "a", "")
			e.upload(shared, "b.txt", "b", "")
			e.upload(private, "p.txt", "p", "")
			e.upload(e.root, "other.txt", "other", "")
			e.housekeeping()
			must(t, os.Mkdir(e.disk("New"), 0o750), move(e))
			e.movedFolders()
			e.housekeeping()
			if now := e.mustFind("New"); now.ID == shared.ID || now.ID == private.ID {
				t.Error("it is taken for the other one")
			}
			if now := e.mustFind("New/a.txt"); now.ID != a.ID {
				t.Error("the file is another one")
			}
		})
	}
}

// On an ordinary disk a folder with another number is another folder, whatever is in it: nothing is guessed there.
func TestAFolderWithAnotherNumberIsAnotherElsewhere(t *testing.T) {
	e := setup(t)
	e.d.SetRenumbers(func(string) bool { return false })
	dir := e.mkdir(e.root, "Dir")
	e.upload(dir, "a.txt", "a", "")
	e.upload(e.root, "other.txt", "other", "")
	e.housekeeping()
	must(t, os.Rename(e.disk("Dir"), e.disk("Dir2")))
	e.movedFolders()
	e.housekeeping()
	if e.mustFind("Dir2").ID == dir.ID {
		t.Error("it is the same")
	}
}

// The server stopped after a folder had gone to the trash and another had come in its place. On a pool that one has the number of the first.
func TestWhatMadeWayOnAPoolIsInTheTrash(t *testing.T) {
	for _, onDisk := range []bool{false, true} {
		e, disk := setupRoots(t)
		e.pool()
		top, base := e.root, e.disk()
		if onDisk {
			e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
			top, base = e.child(e.root.ID, "Big"), disk
		}
		place := e.mkdir(top, "place")
		sub := e.mkdir(place, "Sub")
		e.upload(place, "in.txt", "old", "")
		old := e.upload(sub, "old.txt", "old", "")
		e.upload(e.root, "other.txt", "other", "")
		e.housekeeping()
		now, err := e.d.Get(e.ctx, e.user.ID, place.ID)
		must(t, err)
		e.dies(func() error { return e.d.Trash(e.ctx, e.user.ID, place.ID, now.Rev) })
		must(t, os.Mkdir(filepath.Join(base, "place"), 0o750), os.WriteFile(filepath.Join(base, "place", "new.txt"), []byte("new"), 0o640))
		e.sameNumber(place.ID, filepath.Join(base, "place"))
		e.housekeeping()
		e.housekeeping()
		if got := e.child(top.ID, "place"); got.ID == place.ID {
			t.Errorf("disk %v: the new folder is taken for the old one", onDisk)
		} else if e.read(e.child(got.ID, "new.txt").ID) != "new" {
			t.Errorf("disk %v: what is in the new one", onDisk)
		}
		back, err := e.d.Restore(e.ctx, e.user.ID, place.ID)
		if err != nil {
			t.Errorf("disk %v: it is not in the trash: %v", onDisk, err)
			continue
		}
		if back.Name == "place" {
			t.Errorf("disk %v: two of one name", onDisk)
		}
		if got := e.read(old.ID); got != "old" {
			t.Errorf("disk %v: %q", onDisk, got)
		}
	}
}

// And after one had come back from the trash, where it has another number again.
func TestWhatWasBeingBroughtBackOnAPoolIsBack(t *testing.T) {
	e := setup(t)
	e.pool()
	full, empty := e.mkdir(e.root, "Full"), e.mkdir(e.root, "Empty")
	in := e.upload(full, "in.txt", "in", "")
	e.upload(e.root, "other.txt", "other", "")
	e.housekeeping()
	for _, n := range []drive.Node{full, empty} {
		n, err := e.d.Get(e.ctx, e.user.ID, n.ID)
		must(t, err, e.d.Trash(e.ctx, e.user.ID, n.ID, n.Rev))
		e.dies(func() error { _, err := e.d.Restore(e.ctx, e.user.ID, n.ID); return err })
	}
	e.movedFolders()
	if res := e.housekeeping(); res.Added != 0 || res.Removed != 0 {
		t.Errorf("%+v", res)
	}
	if e.mustFind("Full").ID != full.ID || e.mustFind("Empty").ID != empty.ID || e.mustFind("Full/in.txt").ID != in.ID {
		t.Error("something new")
	}
	if left, err := e.d.ListTrash(e.ctx, e.user.ID); err != nil || len(left) != 0 {
		t.Errorf("in the trash: %+v %v", left, err)
	}
}

// A folder of the same time is not the one that was being brought back when something else is in it: the entry for that one stays.
func TestAnotherFolderOfTheSameTimeOnAPoolIsNotTheOneBroughtBack(t *testing.T) {
	for name, make := range map[string]func(e *env, dir string) error{
		"empty":     func(*env, string) error { return nil },
		"with more": func(e *env, dir string) error { return os.WriteFile(filepath.Join(dir, "in.txt"), []byte("in"), 0o640) },
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			e.pool()
			full := e.mkdir(e.root, "Full")
			e.upload(full, "in.txt", "in", "")
			e.upload(e.root, "other.txt", "other", "")
			e.housekeeping()
			n, err := e.d.Get(e.ctx, e.user.ID, full.ID)
			must(t, err, e.d.Trash(e.ctx, e.user.ID, full.ID, n.Rev))
			e.dies(func() error { _, err := e.d.Restore(e.ctx, e.user.ID, full.ID); return err })
			fi, err := os.Stat(e.disk("Full"))
			must(t, err, os.Rename(e.disk("Full"), filepath.Join(t.TempDir(), "Full")), os.Mkdir(e.disk("Other"), 0o750), make(e, e.disk("Other")),
				os.Chtimes(e.disk("Other"), fi.ModTime(), fi.ModTime()))
			e.movedFolders()
			e.housekeeping()
			if e.mustFind("Other").ID == full.ID {
				t.Error("it is taken for it")
			}
		})
	}
}

// What is in the trash as it should be stays there, though a new folder has its time.
func TestWhatIsInTheTrashOnAPoolStaysThere(t *testing.T) {
	e := setup(t)
	e.pool()
	dir := e.mkdir(e.root, "Dir")
	e.upload(dir, "in.txt", "in", "")
	e.housekeeping()
	n, err := e.d.Get(e.ctx, e.user.ID, dir.ID)
	must(t, err, e.d.Trash(e.ctx, e.user.ID, dir.ID, n.Rev))
	fi, err := os.Stat(e.inTrash(dir.ID))
	must(t, err, os.Mkdir(e.disk("Dir"), 0o750), os.Chtimes(e.disk("Dir"), fi.ModTime(), fi.ModTime()))
	e.housekeeping()
	if e.mustFind("Dir").ID == dir.ID {
		t.Error("the new one is taken for it")
	}
	if left, err := e.d.ListTrash(e.ctx, e.user.ID); err != nil || len(left) != 1 {
		t.Errorf("in the trash: %+v %v", left, err)
	}
}

// A folder moved out of the files to become a disk of a pool waits for the look through the account, as elsewhere.
func TestAFolderThatBecomesADiskOfAPoolStaysItself(t *testing.T) {
	for _, below := range []string{"", "2024/Summer"} {
		e, disk := setupRoots(t)
		e.pool()
		mine := e.disk("Archive")
		must(t, os.MkdirAll(filepath.Join(mine, below), 0o750), os.WriteFile(filepath.Join(mine, below, "a.txt"), []byte("a"), 0o640))
		e.housekeeping()
		was, file := e.child(e.root.ID, "Archive"), e.mustFind(filepath.Join("Archive", below, "a.txt"))
		to := filepath.Join(filepath.Dir(disk), "archive")
		must(t, os.Rename(mine, to))
		e.movedFolders()
		e.attach(drive.DiskSpec{Name: "Old things", Path: to, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
		if e.child(e.root.ID, "Old things").ID != was.ID || e.mustFind(filepath.Join("Old things", below, "a.txt")).ID != file.ID {
			t.Errorf("%q: it is another one now", below)
		}
	}
}
