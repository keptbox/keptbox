package desktop_test

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/keptbox/keptbox/server/internal/desktop"
)

// pauseVerify holds the second fresh-read request until resume is closed.
type pauseVerify struct {
	next            http.RoundTripper
	n               atomic.Int32
	started, resume chan struct{}
}

func (p *pauseVerify) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Path, "/files/verify") && p.n.Add(1) == 2 {
		close(p.started)
		<-p.resume
	}
	return p.next.RoundTrip(req)
}

// A file freed early in a long Free shows at once as online: it is never missing from the view meanwhile,
// and its folder is never empty to rmdir.
func TestFreedFileStaysInViewDuringBatch(t *testing.T) {
	w, net := demandWorld(t)
	w.write("A/a", "first")
	w.write("B/b", "second")
	w.sync()
	pause := &pauseVerify{next: net, started: make(chan struct{}), resume: make(chan struct{})}
	var once sync.Once
	release := func() { once.Do(func() { close(pause.resume) }) }
	t.Cleanup(release) // before the server closes: it waits for the held request
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: pause})
	w.e.R = w.r
	view := w.e.View()
	freed := make(chan error, 1)
	go func() { freed <- w.e.Keep(w.ctx, "", false) }()
	<-pause.started
	for _, dir := range []string{"A", "B"} {
		d := lookupFile(t, view, dir)
		var out fuse.EntryOut
		if code := view.Lookup(nil, &fuse.InHeader{NodeId: d.NodeId}, strings.ToLower(dir), &out); code != fuse.OK {
			t.Errorf("%s/%s missing from the view during the batch: %v", dir, strings.ToLower(dir), code)
		}
	}
	// One of the two is freed by now; its folder is empty on disk, not in the view. The other's rmdir waits
	// for its file to be done.
	codes := make(chan fuse.Status, 2)
	for _, dir := range []string{"A", "B"} {
		go func() { codes <- view.Rmdir(nil, &fuse.InHeader{NodeId: 1}, dir) }()
	}
	select {
	case code := <-codes:
		if code != fuse.Status(syscall.ENOTEMPTY) {
			t.Errorf("rmdir of the freed file's folder during the batch: %v", code)
		}
	case <-time.After(5 * time.Second):
		t.Error("rmdir of the freed file's folder waited for the batch")
	}
	release()
	if code := <-codes; code != fuse.Status(syscall.ENOTEMPTY) {
		t.Errorf("rmdir after the batch: %v", code)
	}
	if err := <-freed; err != nil {
		t.Fatal(err)
	}
	if w.e.Mark("A/a") != desktop.MarkOnline || w.e.Mark("B/b") != desktop.MarkOnline {
		t.Error("not freed")
	}
}
