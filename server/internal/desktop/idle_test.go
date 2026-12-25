package desktop_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// A computer that is on with nothing to do is nobody using KeptBox: what a camera puts on a disk at night waits until somebody
// does (ADR 0100), and the disk of the list sleeps. As soon as the computer has something to send it counts.
func TestAComputerWithNothingToDoIsNobodyThere(t *testing.T) {
	w := newWorld(t)
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	w.write("a.txt", "a")
	c.Interval = 50 * time.Millisecond
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	c.Choose(w.local, w.synced.ID, "Laptop")
	eventually(t, "the first file", func() bool { return len(w.there()) == 1 })
	time.Sleep(3 * time.Second) // what follows the first pass
	quiet := w.d.LastUse()
	time.Sleep(2 * time.Second) // some forty questions
	if now := w.d.LastUse(); !now.Equal(quiet) {
		t.Fatalf("a computer that only asks counts as somebody: %v after", now.Sub(quiet))
	}
	w.write("b.txt", "b")
	eventually(t, "the second file", func() bool { return len(w.there()) == 2 })
	if !w.d.LastUse().After(quiet) {
		t.Fatal("a file sent does not count")
	}
}
