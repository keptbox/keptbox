package drive_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/drive"
)

var ownDisk = disks.Mounts{{Point: "/", Type: "ext4", Source: "/dev/sda1"}}

type following struct {
	e      *env
	s      *drive.Scanner
	looks  *drive.Looks
	mounts atomic.Pointer[disks.Mounts]
}

// follow runs a scanner that answers fast, with the timers long unless set says otherwise, and waits for its first scan.
func (e *env) follow(set func(s *drive.Scanner)) *following {
	e.t.Helper()
	f := &following{e: e, s: e.d.NewScanner(drive.ScanAuto, true)}
	f.mounts.Store(&ownDisk)
	f.s.Debounce, f.s.Look = 60*time.Millisecond, 40*time.Millisecond
	if set != nil {
		set(f.s)
	}
	f.looks = f.s.Record(func() disks.Mounts { return *f.mounts.Load() })
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() { f.s.Run(ctx); close(done) }()
	e.t.Cleanup(func() { cancel(); <-done })
	e.write("begun.txt", "seen by the first scan or right after it")
	f.sees("begun.txt")
	f.rest()
	return f
}

// rest waits until nothing is on its way any more, and gives the scans made meanwhile.
func (f *following) rest() []drive.Look {
	var all []drive.Look
	for {
		time.Sleep(300 * time.Millisecond)
		got := f.looks.Take()
		if len(got) == 0 {
			return all
		}
		all = append(all, got...)
	}
}

func (f *following) until(what string, is func() bool) {
	f.e.t.Helper()
	f.within(5*time.Second, what, is)
}

func (f *following) within(most time.Duration, what string, is func() bool) {
	f.e.t.Helper()
	for start := time.Now(); !is(); time.Sleep(20 * time.Millisecond) {
		if time.Since(start) > most {
			f.e.t.Fatalf("not within %v: %s", most, what)
		}
	}
}

func (f *following) sees(path string) {
	f.e.t.Helper()
	f.until(path, func() bool { _, ok := f.e.find(path); return ok })
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
}

// twoDisks: alice has Big, which she writes to, and Old, which she reads.
func twoDisks(t *testing.T) (*env, string, string) {
	t.Helper()
	e, big, _ := writableDisk(t)
	old := filepath.Join(filepath.Dir(big), "old")
	put(t, filepath.Join(old, "Papers", "p.txt"), "a paper")
	e.attach(drive.DiskSpec{Name: "Old", Path: old, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID}}})
	return e, big, old
}

// opens reads one of the files, as somebody who looks at it.
func (e *env) opens(path string) {
	e.t.Helper()
	f, _, err := e.d.Open(e.ctx, e.user.ID, e.mustFind(path).ID)
	if err != nil {
		e.t.Fatal(err)
	}
	f.Close()
}

func TestWhatIsPutOnADiskIsSeenAtOnce(t *testing.T) {
	e, big, old := twoDisks(t)
	f := e.follow(nil)
	put(t, filepath.Join(big, "Films", "new.mkv"), "a film")
	f.sees("Big/Films/new.mkv")
	put(t, filepath.Join(old, "Papers", "deep", "er", "q.txt"), "another")
	f.sees("Old/Papers/deep/er/q.txt")
	os.Remove(filepath.Join(big, "Films", "new.mkv"))
	f.until("the film is gone", func() bool { _, ok := e.find("Big/Films/new.mkv"); return !ok })
}

// A disk of the server's settings (KEPT_DISKS) is watched like one attached in the web app.
func TestADiskOfTheSettingsIsWatched(t *testing.T) {
	disk := t.TempDir()
	put(t, filepath.Join(disk, "a.txt"), "a")
	e := setupWith(t, []config.Disk{{User: "alice", Name: "Photos", Path: disk}})
	f := e.follow(nil)
	put(t, filepath.Join(disk, "b.txt"), "b")
	f.sees("Photos/b.txt")
}

// The settings can name someone whose account is made later, as on every new server: their disk was then there only after
// the daily scan, as nothing had changed on it since the start.
func TestADiskOfSomeoneWhoComesLaterShowsAtOnce(t *testing.T) {
	disk := t.TempDir()
	put(t, filepath.Join(disk, "a.txt"), "a")
	e := setupWith(t, []config.Disk{{User: "bob", Name: "Photos", Path: disk}})
	f := e.follow(nil)
	bob := addUser(t, e, "bob").ID
	f.until("bob's disk", func() bool { all, err := e.d.Disks(e.ctx, bob); return err == nil && len(all) == 1 && all[0].Online })
	f.rest()
	// From then on it is left in peace like any other.
	put(t, filepath.Join(e.cfg.FilesDir(), "bob", "note.txt"), "in the own folder")
	f.until("a scan for the note", func() bool {
		for _, l := range f.looks.Take() {
			if l.User == "bob" {
				if l.Left != "Photos" {
					t.Fatalf("left only %q", l.Left)
				}
				return true
			}
		}
		return false
	})
}

// A disk where nothing changed is not looked at, so it can go on sleeping.
func TestADiskWhereNothingChangedIsLeftInPeace(t *testing.T) {
	e, big, _ := twoDisks(t)
	f := e.follow(nil)
	e.write("note.txt", "in the own folder")
	f.sees("note.txt")
	for _, l := range f.rest() {
		if l.Left != "Big,Old" {
			t.Fatalf("looked at a disk for a change elsewhere: left only %q", l.Left)
		}
	}
	put(t, filepath.Join(big, "x.txt"), "x")
	f.sees("Big/x.txt")
	for _, l := range f.rest() {
		if l.Left != "Old" {
			t.Fatalf("left %q", l.Left)
		}
	}
	// What was left alone is all still there.
	e.mustFind("Old/Papers/p.txt")
	e.mustFind("Big/Films/old.mkv")
}

// KeptBox's own work on a disk (uploads on their way, the trash) is no change to look for.
func TestKeptBoxsOwnFolderOnADiskCausesNoScan(t *testing.T) {
	e, big, _ := writableDisk(t)
	f := e.follow(nil)
	put(t, filepath.Join(big, ".keptbox", "uploads", "u"), "half a film")
	os.Remove(filepath.Join(big, ".keptbox", "uploads", "u"))
	if got := f.rest(); len(got) != 0 {
		t.Fatalf("scanned: %v", got)
	}
}

// With the data folder on the disk itself, everything KeptBox writes for itself would look like a change there.
func TestTheDataFolderOnADiskCausesNoScan(t *testing.T) {
	e, disk := setupRootsData(t, "kept")
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	f := e.follow(nil)
	put(t, filepath.Join(disk, "kept", "scratch"), "x")
	if got := f.rest(); len(got) != 0 {
		t.Fatalf("scanned: %v", got)
	}
	put(t, filepath.Join(disk, "Films", "n.mkv"), "n")
	f.sees("Big/Films/n.mkv")
}

// Moved between the own folder and a disk on the same file system, a file stays the same one, with its shares.
func TestMovedBetweenADiskAndTheOwnFolderItStaysTheSame(t *testing.T) {
	e, big, _ := twoDisks(t)
	f := e.follow(nil)
	film := e.mustFind("Big/Films/old.mkv")
	if err := os.Rename(filepath.Join(big, "Films", "old.mkv"), e.disk("old.mkv")); err != nil {
		t.Skip(err)
	}
	f.sees("old.mkv")
	if n := e.mustFind("old.mkv"); n.ID != film.ID {
		t.Fatal("another file now")
	}
	f.rest()
	if err := os.Rename(e.disk("old.mkv"), filepath.Join(big, "Films", "back.mkv")); err != nil {
		t.Fatal(err)
	}
	f.sees("Big/Films/back.mkv")
	if n := e.mustFind("Big/Films/back.mkv"); n.ID != film.ID {
		t.Fatal("another file after going back")
	}
}

// Also when the disk was scanned a moment ago and rests: what is missing is looked for there before it counts as deleted.
func TestWhatIsMissingIsLookedForOnADiskThatRests(t *testing.T) {
	e, big, _ := writableDisk(t)
	e.d.SetBeforeApply(func() { time.Sleep(100 * time.Millisecond) }) // a slow disk: it rests for two seconds after a scan
	f := e.follow(nil)
	e.write("a.txt", "mine")
	f.sees("a.txt")
	f.rest()
	id := e.mustFind("a.txt").ID
	put(t, filepath.Join(big, "busy.txt"), "b")
	f.sees("Big/busy.txt")
	time.Sleep(200 * time.Millisecond)
	if err := os.Rename(e.disk("a.txt"), filepath.Join(big, "a.txt")); err != nil {
		t.Skip(err)
	}
	f.sees("Big/a.txt")
	if n := e.mustFind("Big/a.txt"); n.ID != id {
		t.Fatal("another file now")
	}
}

func TestADiskWrittenAllTheTimeIsNotScannedAllTheTime(t *testing.T) {
	e, big, _ := writableDisk(t)
	e.d.SetBeforeApply(func() { time.Sleep(50 * time.Millisecond) })
	f := e.follow(nil)
	for start := time.Now(); time.Since(start) < 3*time.Second; time.Sleep(150 * time.Millisecond) {
		put(t, filepath.Join(big, "log.txt"), time.Now().String())
	}
	if n := len(f.looks.Take()); n == 0 || n > 4 {
		t.Fatalf("%d scans in three seconds", n)
	}
	// The last of it is seen all the same, once the disk has rested: many times as long as the scan before took, which is long on a busy machine.
	put(t, filepath.Join(big, "end.txt"), "end")
	f.within(time.Minute, "Big/end.txt", func() bool { _, ok := e.find("Big/end.txt"); return ok })
}

// With everything watched, the frequent look finds nothing to do; a share, which says nothing, is looked at, and only it.
func TestOnlyWhatIsNotSurelyWatchedIsLookedAtOften(t *testing.T) {
	e, _, old := twoDisks(t)
	f := e.follow(func(s *drive.Scanner) { s.Often = 100 * time.Millisecond })
	if got := f.rest(); len(got) != 0 {
		t.Fatalf("scanned for nothing: %v", got)
	}
	share := append(disks.Mounts{{Point: old, Type: "nfs4", Source: "nas:/x"}}, ownDisk...)
	f.mounts.Store(&share)
	time.Sleep(700 * time.Millisecond)
	got := f.looks.Take()
	if len(got) < 3 {
		t.Fatalf("%d scans of a share", len(got))
	}
	for _, l := range got {
		if l.Left != "Big" {
			t.Fatalf("left %q", l.Left)
		}
	}
}

// A pool of this machine's disks (Unraid, mergerfs) is looked through while somebody uses them, and not all night: that wakes every one of them.
func TestAPoolIsLookedAtWhileItsDisksAreUsed(t *testing.T) {
	for _, fast := range []string{"", "apart"} { // with the database on a disk of its own, looking at lists does not wake them
		t.Run("the database "+fast, func(t *testing.T) {
			if fast != "" {
				t.Setenv("KEPT_TEST_FAST", "1")
			}
			e, _, old := twoDisks(t)
			apart := e.cfg.FastDir != ""
			f := e.follow(func(s *drive.Scanner) { s.Often = 100 * time.Millisecond })
			pool := append(disks.Mounts{{Point: old, Type: "fuse.shfs", Source: "shfs"}}, ownDisk...)
			f.mounts.Store(&pool)
			f.rest() // the one that follows what is mounted, and what the tests did to begin with
			for name, c := range map[string]struct {
				use   func()
				looks bool
			}{"nobody is there": {func() {}, false}, "somebody looks at lists": {e.d.Used, !apart}, "somebody opens a file": {func() { e.d.Used(); e.opens("begun.txt") }, true}} {
				time.Sleep(300 * time.Millisecond)
				f.looks.Take()
				c.use()
				got := f.looks.Take()
				for start := time.Now(); c.looks && len(got) == 0 && time.Since(start) < 10*time.Second; { // a busy computer rests longer after a scan
					time.Sleep(20 * time.Millisecond)
					got = f.looks.Take()
				}
				time.Sleep(500 * time.Millisecond)
				got = append(got, f.looks.Take()...)
				if (len(got) > 0) != c.looks || len(got) > 2 {
					t.Errorf("%s: looked at %d times: %v", name, len(got), got)
				}
				for _, l := range got {
					if l.Left != "Big" {
						t.Errorf("%s: left %q", name, l.Left)
					}
				}
			}
			// What somebody changes on it is seen all the same, at once.
			put(t, filepath.Join(old, "new.txt"), "n")
			f.until("the change", func() bool { _, ok := e.find("Old/new.txt"); return ok })
		})
	}
}

// The daily scan comes early after somebody was there, as the disks are awake then. With the database on a disk of its own, whoever only looked at
// lists did not wake them.
func TestLookingAtListsDoesNotBringTheDailyScan(t *testing.T) {
	t.Setenv("KEPT_TEST_FAST", "1")
	e, _, _ := twoDisks(t)
	f := e.follow(func(s *drive.Scanner) { s.Unused, s.Rarely = 300*time.Millisecond, 8*time.Second })
	time.Sleep(4200 * time.Millisecond) // more than half of the day
	f.looks.Take()
	e.d.Used()
	time.Sleep(1200 * time.Millisecond)
	if got := f.looks.Take(); len(got) != 0 {
		t.Fatalf("scanned: %v", got)
	}
}

// The look that waited comes with the use, and not a quarter of an hour after it, when the disks may be asleep again.
func TestAPoolThatWaitedIsLookedAtAtOnce(t *testing.T) {
	for _, fast := range []string{"", "apart"} {
		t.Run("the database "+fast, func(t *testing.T) {
			if fast != "" {
				t.Setenv("KEPT_TEST_FAST", "1")
			}
			e, _, old := twoDisks(t)
			const often = 4 * time.Second
			f := e.follow(func(s *drive.Scanner) { s.Often = often })
			pool := append(disks.Mounts{{Point: old, Type: "fuse.shfs", Source: "shfs"}}, ownDisk...)
			f.mounts.Store(&pool)
			f.rest()
			f.within(3*often, "it waits", e.d.PoolsWait) // from one of its rounds on: the next is as long away as can be
			f.looks.Take()
			if e.cfg.FastDir == "" {
				e.d.Used()
			} else {
				e.opens("begun.txt")
			}
			f.within(often/2, "a look at once", func() bool { return len(f.looks.Take()) > 0 })
		})
	}
}

func TestEverythingIsStillScannedNowAndThen(t *testing.T) {
	e, _, _ := twoDisks(t)
	var scans atomic.Int64
	e.d.SetBeforeApply(func() { scans.Add(1) })
	f := e.follow(func(s *drive.Scanner) { s.Rarely = 700 * time.Millisecond })
	was := scans.Load()
	f.until("three full scans", func() bool { return scans.Load() >= was+3 })
}

// A disk that goes takes nothing out of KeptBox, and what was changed on it elsewhere shows once it is back.
func TestADiskThatGoesAndComesBack(t *testing.T) {
	e, big, _ := writableDisk(t)
	f := e.follow(nil)
	film := e.mustFind("Big/Films/old.mkv")
	if err := os.Rename(big, big+"-elsewhere"); err != nil {
		t.Fatal(err)
	}
	gone := append(disks.Mounts{{Point: "/nowhere", Type: "ext4", Source: "x"}}, ownDisk...)
	f.mounts.Store(&gone)
	time.Sleep(200 * time.Millisecond)
	e.write("meanwhile.txt", "m")
	f.sees("meanwhile.txt")
	f.rest()
	if n := e.mustFind("Big/Films/old.mkv"); n.ID != film.ID {
		t.Fatal("not the same any more")
	}
	put(t, filepath.Join(big+"-elsewhere", "Films", "added.mkv"), "added")
	if err := os.Rename(big+"-elsewhere", big); err != nil {
		t.Fatal(err)
	}
	back := append(disks.Mounts{{Point: big, Type: "ext4", Source: "x"}}, ownDisk...)
	f.mounts.Store(&back)
	f.sees("Big/Films/added.mkv")
	if n := e.mustFind("Big/Films/old.mkv"); n.ID != film.ID {
		t.Fatal("not the same after coming back")
	}
	put(t, filepath.Join(big, "Films", "live.mkv"), "live")
	f.sees("Big/Films/live.mkv")
}

// A place that is mounted when somebody goes there is not gone to: that would keep the disk in use for ever.
func TestADiskMountedOnDemandIsNotWokenUp(t *testing.T) {
	e, big, _ := writableDisk(t)
	f := e.follow(nil)
	waits := append(disks.Mounts{{Point: big, Type: "autofs", Source: "systemd-1"}}, ownDisk...)
	f.mounts.Store(&waits)
	time.Sleep(200 * time.Millisecond)
	put(t, filepath.Join(big, "unseen.txt"), "u")
	e.write("own.txt", "o")
	f.sees("own.txt")
	for _, l := range f.rest() {
		if l.Left != "Big" {
			t.Fatal("the disk was looked at")
		}
	}
	e.mustFind("Big/Films/old.mkv")
	there := append(waits, disks.Mount{Point: big, Type: "ext4", Source: "/dev/sdb1"})
	f.mounts.Store(&there)
	f.sees("Big/unseen.txt")
}

func TestADiskAttachedLaterIsWatched(t *testing.T) {
	e, big := setupRoots(t)
	f := e.follow(nil)
	m := e.attach(drive.DiskSpec{Name: "Big", Path: big, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	f.rest()
	put(t, filepath.Join(big, "Films", "new.mkv"), "n")
	f.sees("Big/Films/new.mkv")
	if err := e.d.RemoveDisk(e.ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	e.d.WaitDisks()
	f.rest()
	put(t, filepath.Join(big, "Films", "after.mkv"), "n")
	if got := f.rest(); len(got) != 0 {
		t.Fatalf("still watched: %v", got)
	}
}

// Renamed on the disk, a folder was no longer watched: what was put in it next waited for the periodic scan.
func TestAFolderRenamedOutsideStaysWatched(t *testing.T) {
	e := setup(t)
	f := e.follow(nil)
	e.write("old/sub/a.txt", "a")
	f.sees("old/sub/a.txt")
	f.rest()
	os.Rename(e.disk("old"), e.disk("new"))
	f.sees("new/sub/a.txt")
	f.rest()
	e.write("new/b.txt", "b")
	f.sees("new/b.txt")
	e.write("new/sub/c.txt", "c")
	f.sees("new/sub/c.txt")
}

// A disk that is left out of a scan is not touched, not even to ask whether it is there, and keeps all that is known of it.
func TestAScanThatLeavesADiskOut(t *testing.T) {
	e, big, _ := writableDisk(t)
	put(t, filepath.Join(big, "new.txt"), "n")
	os.Remove(filepath.Join(big, "Films", "old.mkv"))
	e.write("own.txt", "o")
	leaving := func() {
		t.Helper()
		res, err := e.d.ScanLeaving(e.ctx, e.user.ID, "Big")
		if err != nil || res.Removed != 0 || res.Withheld != 0 || len(res.Skipped) != 0 {
			t.Fatalf("%+v %v", res, err)
		}
		e.mustFind("Big/Films/old.mkv")
		if _, ok := e.find("Big/new.txt"); ok {
			t.Fatal("looked at the disk")
		}
	}
	leaving()
	e.mustFind("own.txt")
	if err := os.Rename(big, big+"-away"); err != nil {
		t.Fatal(err)
	}
	leaving()
	if err := os.Rename(big+"-away", big); err != nil {
		t.Fatal(err)
	}
	if res := e.scan(); res.Removed != 1 || res.Added != 1 {
		t.Fatalf("%+v", res)
	}
}

// The kernel tells of a change once: when the scan for it fails, another has to follow by itself.
func TestAScanThatFailsIsMadeUpFor(t *testing.T) {
	for name, interval := range map[string]time.Duration{"by itself": drive.ScanAuto, "no scans asked for": 0, "twice a day": 12 * time.Hour} {
		t.Run(name, func(t *testing.T) { failedScan(t, interval) })
	}
}

func failedScan(t *testing.T, interval time.Duration) {
	e := setup(t)
	f := e.follow(func(s *drive.Scanner) { s.Often, s.Interval = 700*time.Millisecond, interval })
	exec := func(q string) {
		t.Helper()
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`ALTER TABLE nodes RENAME TO nodes_away`)
	e.write("during.txt", "d")
	f.until("a scan", func() bool { return len(f.looks.Take()) > 0 })
	time.Sleep(100 * time.Millisecond)
	exec(`ALTER TABLE nodes_away RENAME TO nodes`)
	f.sees("during.txt")
}

// The other way round: moved off a disk that rests, a file is not taken for a new one.
func TestWhatIsNewIsLookedForOnADiskThatRests(t *testing.T) {
	e, big, _ := writableDisk(t)
	e.d.SetBeforeApply(func() { time.Sleep(100 * time.Millisecond) })
	f := e.follow(nil)
	id := e.mustFind("Big/Films/old.mkv").ID
	put(t, filepath.Join(big, "busy.txt"), "b")
	f.sees("Big/busy.txt")
	time.Sleep(200 * time.Millisecond)
	if err := os.Mkdir(e.disk("Here"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(big, "Films", "old.mkv"), e.disk("Here", "old.mkv")); err != nil {
		t.Skip(err)
	}
	f.sees("Here/old.mkv")
	if n := e.mustFind("Here/old.mkv"); n.ID != id {
		t.Fatal("another file now")
	}
}

// A camera that writes to an attached disk day and night had each film put in the list at once, and the list is on another
// disk: that one never slept. While nobody uses KeptBox it is only kept in mind, and there as soon as somebody does.
func TestWhatComesToADiskWhileNobodyLooksWaits(t *testing.T) {
	e, big, old := twoDisks(t)
	f := e.follow(func(s *drive.Scanner) { s.Unused = 700 * time.Millisecond })
	time.Sleep(800 * time.Millisecond)
	f.looks.Take()
	put(t, filepath.Join(big, "Films", "night-1.mkv"), "a film")
	put(t, filepath.Join(big, "Films", "night-2.mkv"), "another")
	if got := f.rest(); len(got) != 0 {
		t.Fatalf("scanned with nobody there: %v", got)
	}
	if _, ok := e.find("Big/Films/night-1.mkv"); ok {
		t.Fatal("written with nobody there")
	}
	e.d.Used()
	f.sees("Big/Films/night-1.mkv")
	f.sees("Big/Films/night-2.mkv")
	for _, l := range f.rest() {
		if l.Left != "Old" {
			t.Fatalf("left %q", l.Left)
		}
	}
	// With somebody there it shows at once, as before.
	e.d.Used()
	put(t, filepath.Join(old, "Papers", "day.txt"), "d")
	f.sees("Old/Papers/day.txt")

	// The own folder is where the list is: what comes there is seen, and what waits goes along.
	time.Sleep(800 * time.Millisecond)
	f.rest()
	put(t, filepath.Join(big, "Films", "night-3.mkv"), "a third")
	f.rest()
	e.write("mine.txt", "in the own folder")
	f.sees("mine.txt")
	f.sees("Big/Films/night-3.mkv")

	// Moved from a disk where it waits to the own folder, it stays the same item.
	time.Sleep(800 * time.Millisecond)
	f.rest()
	before := e.mustFind("Big/Films/night-2.mkv")
	if err := os.Rename(filepath.Join(big, "Films", "night-2.mkv"), e.disk("night-2.mkv")); err != nil {
		t.Fatal(err)
	}
	f.sees("night-2.mkv")
	if after := e.mustFind("night-2.mkv"); after.ID != before.ID {
		t.Fatal("another item after the move")
	}
}

// What waited is found by the daily scan too, when nobody comes.
func TestWhatWaitsIsScannedOnceADay(t *testing.T) {
	e, big, _ := twoDisks(t)
	f := e.follow(func(s *drive.Scanner) { s.Unused, s.Rarely = time.Millisecond, 3*time.Second })
	put(t, filepath.Join(big, "Films", "night.mkv"), "a film")
	f.sees("Big/Films/night.mkv")
}

// The daily scan reads every folder, and came at the time of day the server was started, at night as well. Once half a day has
// passed it comes right after somebody used KeptBox, while the disks are awake anyway.
func TestTheDailyScanFollowsTheLastUse(t *testing.T) {
	const day = 6 * time.Second
	whole := func(looks []drive.Look) (n int) {
		for _, l := range looks {
			if l.Left == "" {
				n++
			}
		}
		return n
	}
	// The times are real ones. On a computer that stood still for a second in the middle they were others than these, and what was
	// seen says nothing: it is done again.
	for try := 1; ; try++ {
		var began time.Time
		until := func(at time.Duration) (inTime bool) {
			time.Sleep(time.Until(began.Add(at)))
			return time.Since(began) < at+300*time.Millisecond
		}
		wrong, inTime := func() (string, bool) {
			e, big, _ := twoDisks(t)
			began = time.Now()
			f := e.follow(func(s *drive.Scanner) { s.Unused, s.Rarely = 500*time.Millisecond, day })
			put(t, filepath.Join(big, "Films", "a.mkv"), "a") // it waits
			ok := until(1200 * time.Millisecond)
			e.d.Used() // less than half a day after the last one: only what waited
			f.sees("Big/Films/a.mkv")
			ok = until(1200*time.Millisecond) && ok // seen late, the last word of it may wait for the next use, which is no whole scan
			ok = until(2400*time.Millisecond) && ok
			if n := whole(f.looks.Take()); n != 0 {
				return fmt.Sprintf("%d whole scans too early", n), ok
			}
			ok = until(3400*time.Millisecond) && ok
			e.d.Used()
			if e.cfg.FastDir != "" { // with the database elsewhere, only a file that is opened says that the disks are awake
				e.opens("begun.txt")
			}
			f.looks.Take()
			ok = until(3700*time.Millisecond) && ok
			if n := whole(f.looks.Take()); n != 0 {
				return "a whole scan while somebody is there", ok
			}
			ok = until(4600*time.Millisecond) && ok
			if n := whole(f.looks.Take()); n != 1 {
				return fmt.Sprintf("%d whole scans after the last use, want one", n), ok
			}
			ok = until(6600*time.Millisecond) && ok // the day begins anew with it
			if n := whole(f.looks.Take()); n != 0 {
				return fmt.Sprintf("%d more", n), ok
			}
			return "", ok
		}()
		if wrong == "" {
			return
		}
		if inTime || try == 6 {
			t.Fatalf("%s (try %d)", wrong, try)
		}
		t.Logf("%s, but this computer stood still in the middle: again", wrong)
	}
}
