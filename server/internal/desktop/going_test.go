package desktop_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// running is a client of w.local on its own, its uploads over line.
func running(t *testing.T, w *world, line *wire, before ...func(*desktop.Client)) *desktop.Client {
	t.Helper()
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if line != nil {
		c.UseHTTP(&http.Client{Transport: line})
	}
	if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	for _, f := range before {
		f(c)
	}
	ctx, stop := context.WithCancel(w.ctx)
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
	return c
}

// While files go, the client says which, how much of it and of all, how fast; after, nothing of it is left.
func TestItSaysWhatIsGoingAndHowFast(t *testing.T) {
	w := newWorld(t)
	writeBig(w, big(6*mb, 0))
	os.WriteFile(filepath.Join(w.local, "a.txt"), []byte("small"), 0o644)
	c := running(t, w, nil)
	c.SetLimits(2*mb/1000, 0) // about 3 s for it: time to look
	var seen desktop.Status
	eventually(t, "a file on its way", func() bool {
		st := c.Status()
		if len(st.Going) == 1 && st.Going[0].Path == "big.bin" && st.Going[0].Done > mb && st.Speed > 0 {
			seen = st
		}
		return len(seen.Going) == 1
	})
	g := seen.Going[0]
	if !g.Up || g.Local != w.local || g.Size != 6*mb || g.Done > g.Size {
		t.Fatalf("%+v", g)
	}
	if seen.Work.Files != 2 || seen.Work.Bytes != 6*mb+5 || seen.Work.BytesDone < g.Done || seen.Work.BytesDone > seen.Work.Bytes {
		t.Fatalf("%+v", seen.Work)
	}
	if left := seen.TimeLeft(); left <= 0 || left > time.Minute {
		t.Fatalf("%v left", left)
	}
	eventually(t, "all sent", func() bool { return len(w.there()) == 2 })
	eventually(t, "nothing going", func() bool {
		st := c.Status()
		return st.State == desktop.Idle && len(st.Going) == 0 && st.Speed == 0 && st.Work == desktop.Work{}
	})
}

// A limit holds, each way; without one nothing waits.
func TestTheLimitsHold(t *testing.T) {
	w := newWorld(t)
	w.r.Limit(4*mb, 0)
	began := time.Now()
	writeBig(w, big(6*mb, 0))
	w.sync()
	if took := time.Since(began); took < 1200*time.Millisecond || took > 6*time.Second {
		t.Fatalf("6 MB up at 4 MB a second took %v", took)
	}
	w.r.Limit(0, 4*mb)
	w.upload(w.synced, "there.bin", big(6*mb, 3))
	began = time.Now()
	w.sync()
	if took := time.Since(began); took < 1200*time.Millisecond || took > 6*time.Second {
		t.Fatalf("6 MB down at 4 MB a second took %v", took)
	}
	w.same()
	w.r.Limit(0, 0)
	w.upload(w.synced, "again.bin", big(6*mb, 4))
	began = time.Now()
	w.sync()
	if took := time.Since(began); took > 1200*time.Millisecond {
		t.Fatalf("no limit, and it took %v", took)
	}
}

// Pause stops at once, in the middle of a big file too; resumed, that file goes on where it was.
func TestPauseStopsAFileInTheMiddle(t *testing.T) {
	w, line := newWorld(t), &wire{}
	writeBig(w, big(24*mb, 0))
	c := running(t, w, line)
	c.SetLimits(12*mb/1000, 0)
	eventually(t, "half way", func() bool { line.mu.Lock(); defer line.mu.Unlock(); return line.sent > 9*mb })
	c.Pause(true)
	eventually(t, "paused", func() bool { st := c.Status(); return st.State == desktop.Paused && len(st.Going) == 0 })
	time.Sleep(300 * time.Millisecond)
	line.mu.Lock()
	sent := line.sent
	line.mu.Unlock()
	time.Sleep(500 * time.Millisecond)
	line.mu.Lock()
	more := line.sent - sent
	line.mu.Unlock()
	if more != 0 || len(w.there()) != 0 {
		t.Fatalf("%d bytes went while paused", more)
	}
	line.heal()
	c.SetLimits(0, 0)
	c.Pause(false)
	eventually(t, "sent", func() bool { return len(w.there()) == 1 })
	if line.begun != 0 || line.from[0] == 0 {
		t.Fatalf("began again: %d begun, from %v", line.begun, line.from)
	}
	w.same()
}

// Paused for a while, it goes on by itself; and the while is kept when the program starts again.
func TestPausedForAWhile(t *testing.T) {
	w := newWorld(t)
	c := running(t, w, nil)
	eventually(t, "up to date", func() bool { return c.Status().State == desktop.Idle && !c.Status().Last.IsZero() })
	began := time.Now()
	if err := c.PauseFor(5 * time.Second); err != nil { // past the look two seconds after a change: only the end wakes it
		t.Fatal(err)
	}
	if st := c.Status(); st.State != desktop.Paused || c.Settings().PausedUntil == 0 {
		t.Fatalf("%+v", st)
	}
	os.WriteFile(filepath.Join(w.local, "a.txt"), []byte("a"), 0o644)
	time.Sleep(700 * time.Millisecond)
	if len(w.there()) != 0 {
		t.Fatal("sent while paused")
	}
	eventually(t, "goes on", func() bool { return len(w.there()) == 1 })
	if took := time.Since(began); took > 15*time.Second { // at the time, not at the next half minute's look
		t.Fatalf("went on after %v", took)
	}
	if s := c.Settings(); s.Paused || s.PausedUntil != 0 {
		t.Fatalf("%+v", s)
	}
	// Paused without an end, it stays so.
	c.PauseFor(time.Hour)
	c.Pause(true)
	if c.Settings().PausedUntil != 0 {
		t.Fatal("an end is left")
	}
}

func TestAPauseThatEndedWhileOffIsOver(t *testing.T) {
	file := filepath.Join(t.TempDir(), "desktop.json")
	for until, paused := range map[int64]bool{time.Now().Add(-time.Minute).UnixMilli(): false, time.Now().Add(time.Hour).UnixMilli(): true, 0: true} {
		if err := desktop.WriteSettings(file, desktop.Settings{Server: "https://box.example", Token: "t", Paused: true, PausedUntil: until, Folders: []desktop.Pair{{Local: "/nowhere", RemoteID: "n"}}}); err != nil {
			t.Fatal(err)
		}
		c, err := desktop.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Settings().Paused; got != paused {
			t.Errorf("until %d: paused %v", until, got)
		}
	}
}

// What the passes did is there after a start, and gone after signing out.
func TestTheActivityIsKept(t *testing.T) {
	w := newWorld(t)
	file := filepath.Join(t.TempDir(), "desktop.json")
	c, _ := desktop.Open(file)
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	w.write("a.txt", "a")
	c.Pass(w.ctx)
	again, err := desktop.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	got := again.Status().Recent
	if len(got) != 1 || got[0].Path != "a.txt" || got[0].What != desktop.Sent || got[0].Local != w.local || time.Since(got[0].At) > time.Minute {
		t.Fatalf("%+v", got)
	}
	if fi, err := os.Stat(filepath.Join(filepath.Dir(file), "activity.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", fi, err)
	}
	if err := again.SignOut(); err != nil {
		t.Fatal(err)
	}
	if c, _ := desktop.Open(file); len(c.Status().Recent) != 0 {
		t.Fatal("left after signing out")
	}
	// A damaged file costs the list, not the start.
	os.WriteFile(filepath.Join(filepath.Dir(file), "activity.json"), []byte("{oops"), 0o600)
	if c, err := desktop.Open(file); err != nil || len(c.Status().Recent) != 0 {
		t.Fatal(err)
	}
}
