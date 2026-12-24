package desktop_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// crowd holds each file on the line back until enough of them are on it together, and counts.
type crowd struct {
	mu        sync.Mutex
	wait      int // how many to wait for
	on, most  int
	together  chan struct{}
	refuse    string // a name in an address or header that fails
	folders   map[string]int
	refusedAt int
}

func newCrowd(n int) *crowd {
	return &crowd{wait: n, together: make(chan struct{}), folders: map[string]int{}}
}

func (c *crowd) RoundTrip(r *http.Request) (*http.Response, error) {
	up := r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/api/v1/uploads")
	down := r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/content")
	if !up && !down {
		return http.DefaultTransport.RoundTrip(r)
	}
	c.mu.Lock()
	c.on++
	c.most = max(c.most, c.on)
	if c.on == c.wait {
		close(c.together)
		c.wait = -1
	}
	c.mu.Unlock()
	select {
	case <-c.together:
	case <-time.After(3 * time.Second):
	case <-r.Context().Done():
	}
	defer func() { c.mu.Lock(); c.on--; c.mu.Unlock() }()
	return http.DefaultTransport.RoundTrip(r)
}

// Several new files go at once, and never more than the bound.
func TestSeveralFilesAreSentAtOnce(t *testing.T) {
	w := newWorld(t)
	line := newCrowd(desktop.AtOnce)
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: line})
	w.engine()
	for i := range 12 {
		w.write(fmt.Sprintf("d%d/e/f%02d.txt", i%3, i), fmt.Sprintf("file %d", i))
	}
	rep := w.sync()
	w.same()
	if line.most != desktop.AtOnce || rep.Uploaded != 12 {
		t.Fatalf("%d at once, %d sent", line.most, rep.Uploaded)
	}
	if rep = w.sync(); rep.Uploaded+rep.Downloaded+rep.TrashedThere+rep.TrashedHere != 0 {
		t.Fatalf("not settled: %+v", rep)
	}
}

func TestSeveralFilesAreBroughtAtOnce(t *testing.T) {
	w := newWorld(t)
	line := newCrowd(desktop.AtOnce)
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: line})
	w.engine()
	for i := range 12 {
		dir, err := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, fmt.Sprint("d", i%3), true)
		if err != nil {
			t.Fatal(err)
		}
		w.upload(dir, fmt.Sprintf("f%02d.txt", i), fmt.Sprintf("file %d", i))
	}
	rep := w.sync()
	w.same()
	if line.most != desktop.AtOnce || rep.Downloaded != 12 {
		t.Fatalf("%d at once, %d brought", line.most, rep.Downloaded)
	}
	if rep = w.sync(); rep.Uploaded+rep.Downloaded+rep.TrashedThere+rep.TrashedHere != 0 {
		t.Fatalf("not settled: %+v", rep)
	}
}

// The room on the disk is counted for all of them together.
func TestFilesBroughtAtOnceLeaveTheReserveTogether(t *testing.T) {
	w := newWorld(t)
	line := newCrowd(99) // each stays on the line 3 seconds
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: line})
	w.engine()
	for i := range 4 {
		w.upload(w.synced, fmt.Sprintf("f%d.txt", i), strings.Repeat("x", 1000))
	}
	w.e.SetSpace(1_000_000_000+2500, 10_000_000_000) // room for two of them
	rep, err := w.e.Sync(w.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Downloaded != 2 || len(rep.Problems) != 2 {
		t.Fatalf("%d brought, %v", rep.Downloaded, rep.Problems)
	}
}

// A pass stopped with files on the line waits for them to let go: nothing is written after it returned.
func TestAStoppedPassLeavesNothingRunning(t *testing.T) {
	w := newWorld(t)
	line := newCrowd(99) // never enough: they stay on the line
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: line})
	w.engine()
	for i := range 8 {
		w.upload(w.synced, fmt.Sprintf("f%d.txt", i), "there")
	}
	ctx, stop := context.WithCancel(w.ctx)
	time.AfterFunc(700*time.Millisecond, stop)
	if _, err := w.e.Sync(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	line.mu.Lock()
	on := line.on
	line.mu.Unlock()
	left, _ := filepath.Glob(filepath.Join(w.local, desktop.Kept, "tmp", "*"))
	if on != 0 || len(left) != 0 {
		t.Fatalf("%d still on the line, left %v", on, left)
	}
	w.r = desktop.NewRemote(w.url, w.r.Token(), nil)
	w.engine()
	w.sync()
	w.same()
}

// The state cannot be written: the pass ends now, not when the files on the line are here.
func TestAPassThatCannotSaveEndsAtOnce(t *testing.T) {
	w := newWorld(t)
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: newCrowd(99)}) // each 3 seconds on the line
	w.engine()
	for i := range 3 {
		w.upload(w.synced, fmt.Sprintf("f%d.txt", i), "there")
	}
	w.write("z/z/z.txt", "later")
	w.e.SetSaveEvery(0)
	began := time.Now()
	w.e.Progress = func(done, total int) {
		if done == 3 {
			os.RemoveAll(filepath.Dir(w.e.F.State))
		}
	}
	if _, err := w.e.Sync(w.ctx); err == nil || time.Since(began) > 2*time.Second {
		t.Fatalf("%v after %v", err, time.Since(began))
	}
}

// What fails is said, once, and the others go on.
func TestOneOfSeveralFailing(t *testing.T) {
	w := newWorld(t)
	for i := range 8 {
		w.write(fmt.Sprintf("f%d.txt", i), "here")
	}
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	os.Chmod(filepath.Join(w.local, "f3.txt"), 0)
	rep, err := w.e.Sync(w.ctx)
	if err != nil || rep.Uploaded != 7 || len(rep.Problems) != 1 || !strings.Contains(rep.Problems[0], "f3.txt") {
		t.Fatalf("%v %+v", err, rep)
	}
}
