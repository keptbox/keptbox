package desktop_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// powerCut is what the power going leaves of a file that a program had just saved: its name, its time, and nothing in it.
func (w *world) powerCut(rel string) {
	w.t.Helper()
	p := filepath.Join(w.local, rel)
	fi, err := os.Stat(p)
	if err == nil {
		err = os.Truncate(p, 0)
	}
	if err == nil {
		err = os.Chtimes(p, fi.ModTime(), fi.ModTime())
	}
	if err != nil {
		w.t.Fatal(err)
	}
	w.e.NotChangedSince(rel)
}

// Emptied on purpose with the old time put back, as some programs do: the system says that it was changed later than that, and it goes.
func TestAFileEmptiedWithItsOldTimeGoes(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("the time of the last change is not in what is read of a file here")
	}
	for _, oneWay := range []bool{false, true} {
		w := newWorld(t)
		w.way(oneWay)
		w.write("a.txt", "the good one")
		w.sync()
		p := filepath.Join(w.local, "a.txt")
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(p, 0); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, fi.ModTime(), fi.ModTime()); err != nil {
			t.Fatal(err)
		}
		w.sync()
		if there, ok := w.there()["a.txt"]; !ok || there != "" {
			t.Fatalf("only backed up %v: on the server %q (%v)", oneWay, there, ok)
		}
	}
}

// Renamed or given other rights after it was sent, just before the power went: the disk has that, and nothing of what is in the file. It was
// changed later than was noted, but before the computer started, so nobody emptied it, and the good one on the server stays.
func TestAFileChangedLaterThanNotedBeforeThePowerWent(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("the time of the last change is not in what is read of a file here")
	}
	for _, up := range []time.Duration{time.Nanosecond, 0} { // it has just started, or that is not known
		for _, oneWay := range []bool{false, true} {
			w := newWorld(t)
			w.way(oneWay)
			w.write("a.txt", "the good one")
			w.write("old.txt", "another good one")
			w.sync()
			w.mv("old.txt", "new.txt")
			for _, name := range []string{"a.txt", "new.txt"} {
				p := filepath.Join(w.local, name)
				fi, err := os.Stat(p)
				if err == nil {
					err = os.Truncate(p, 0)
				}
				if err == nil {
					err = os.Chtimes(p, fi.ModTime(), fi.ModTime())
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			desktop.StartedAgo(t, up)
			for range 3 {
				if _, err := w.e.Sync(w.ctx); err != nil { // only backed up, the person is told of it as a problem
					t.Fatal(err)
				}
			}
			there := w.there()
			if there["a.txt"] != "the good one" || there["new.txt"] != "another good one" && there["old.txt"] != "another good one" {
				t.Errorf("up %v, only backed up %v: on the server %q", up, oneWay, there)
			}
		}
	}
}

// What the disk here may lose is not said to be the same on both sides: each file is on it before the server is told of it.
func TestAFileIsOnTheDiskHereBeforeItGoes(t *testing.T) {
	var fails atomic.Bool
	var asked atomic.Int64
	disk := func(f *os.File) error {
		if fails.Load() {
			return syscall.EIO
		}
		asked.Add(1)
		return f.Sync()
	}
	for _, up := range []bool{false, true} {
		w := newWorld(t)
		w.way(up)
		w.write("known.txt", "one") // there on both sides from the start: the server is not told, but the state is
		w.sync()
		desktop.ImagineDisk(t, disk)
		asked.Store(0)
		w.write("a.txt", "one")
		w.write("known.txt", "another")
		fails.Store(true)
		rep, err := w.e.Sync(w.ctx)
		if err != nil || len(rep.Problems) != 2 {
			t.Fatalf("only up %v: a disk that fails: %v %v", up, rep.Problems, err)
		}
		if there := w.there(); there["a.txt"] != "" || there["known.txt"] != "one" {
			t.Fatalf("only up %v: went although the disk does not have it: %v", up, there)
		}
		fails.Store(false)
		w.sync()
		if there := w.there(); asked.Load() != 2 || there["a.txt"] != "one" || there["known.txt"] != "another" {
			t.Fatalf("only up %v: the disk was asked %d times, %v", up, asked.Load(), there)
		}
		w.sync()
		if asked.Load() != 2 {
			t.Fatalf("only up %v: asked again with nothing new", up)
		}
	}
	s := newSafe(t)
	s.keep()
	s.write("a.txt", "one")
	fails.Store(true)
	if said := s.pass(); said == "" || len(s.inside()) != 0 {
		t.Fatalf("into the vault, on a disk that fails: %q, %v", said, s.inside())
	}
	fails.Store(false)
	s.well()
	s.holds(map[string]string{"a.txt": "one"})
}

// The computer stopped before its disk had the bytes: the file is empty and looks as old as it was. That is no change of the person's.
func TestAFileEmptiedByAPowerCutDoesNotEmptyTheOneOnTheServer(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "the good one")
	w.write("mine.txt", "to be emptied by hand")
	w.sync()
	w.powerCut("a.txt")
	w.sync()
	if there := w.there()["a.txt"]; there != "the good one" {
		t.Fatalf("on the server: %q", there)
	}
	if here, _ := w.read("a.txt"); here != "the good one" {
		t.Fatalf("here: %q", here)
	}
	if err := os.Truncate(filepath.Join(w.local, "mine.txt"), 0); err != nil { // a new time with it
		t.Fatal(err)
	}
	os.Chtimes(filepath.Join(w.local, "mine.txt"), time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	w.sync()
	if there := w.there()["mine.txt"]; there != "" {
		t.Fatalf("emptied by the person, and still on the server: %q", there)
	}

	// Only backed up, nothing comes from there; the person is told.
	w = newWorld(t)
	w.way(true)
	w.write("a.txt", "the good one")
	w.sync()
	w.powerCut("a.txt")
	for range 2 {
		rep, err := w.e.Sync(w.ctx)
		if err != nil || len(rep.Problems) != 1 || !strings.Contains(rep.Problems[0], "was kept") || w.there()["a.txt"] != "the good one" {
			t.Fatalf("%v %v, on the server %q", rep.Problems, err, w.there()["a.txt"])
		}
	}
	w.write("a.txt", "written again")
	w.sync()
	if w.there()["a.txt"] != "written again" {
		t.Fatal("it does not go any more")
	}

	s := newSafe(t)
	s.write("a.txt", "the good one")
	s.keep()
	s.well()
	s.powerCut("a.txt")
	s.c.NotChangedSince("a.txt")
	if said := s.pass(); !strings.Contains(said, "was kept") {
		t.Fatalf("the vault: %q", said)
	}
	s.holds(map[string]string{"a.txt": "the good one"})
}

// The settings are on the disk before they take the place of those before: else a power cut leaves an empty file, with which nothing starts.
func TestTheSettingsAreNeverAnEmptyFile(t *testing.T) {
	s := newSafe(t)
	s.keep()
	before, err := os.ReadFile(s.c.SettingsFile())
	if err != nil || len(before) == 0 {
		t.Fatal(err)
	}
	desktop.ImagineDisk(t, func(f *os.File) error {
		if strings.Contains(f.Name(), filepath.Base(s.c.SettingsFile())) {
			return syscall.EIO
		}
		return f.Sync()
	})
	if err := s.c.SetLimits(17, 18); err == nil {
		t.Fatal("kept, although the disk does not have it")
	}
	if now, err := os.ReadFile(s.c.SettingsFile()); err != nil || string(now) != string(before) {
		t.Fatalf("%v\n%s", err, now)
	}
}
