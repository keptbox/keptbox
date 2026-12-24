package desktop_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// holdFirst holds the first request match accepts until its release is called.
type holdFirst struct {
	next    http.RoundTripper
	mu      sync.Mutex
	matches []func(*http.Request) bool
	held    []chan struct{}
	started []chan struct{}
}

func (h *holdFirst) RoundTrip(req *http.Request) (*http.Response, error) {
	h.mu.Lock()
	for i, m := range h.matches {
		if m != nil && m(req) {
			h.matches[i] = nil
			started, held := h.started[i], h.held[i]
			h.mu.Unlock()
			close(started)
			<-held
			return h.next.RoundTrip(req)
		}
	}
	h.mu.Unlock()
	return h.next.RoundTrip(req)
}

func (h *holdFirst) hold(m func(*http.Request) bool) (started <-chan struct{}, release func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, r := make(chan struct{}), make(chan struct{})
	h.matches, h.held, h.started = append(h.matches, m), append(h.held, r), append(h.started, s)
	var once sync.Once
	return s, func() { once.Do(func() { close(r) }) }
}

// A folder renamed on the server while a file in it is being opened here is left for the next pass: the pass
// never sends the folder, empty on disk for now, to the local trash.
func TestOpenInFolderKeepsItFromTrash(t *testing.T) {
	w, net := demandWorld(t)
	w.write("Trips/a", "photo")
	w.sync()
	if err := w.e.Keep(w.ctx, "", false); err != nil {
		t.Fatal(err)
	}
	trips := findChild(w, w.synced.ID, "Trips")
	name := "Archive"
	if _, err := w.d.Update(w.ctx, w.user.ID, trips.ID, trips.Rev, drive.Change{Name: &name}); err != nil {
		t.Fatal(err)
	}
	h := &holdFirst{next: net}
	w.r = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: h})
	w.e.R = w.r
	listed, releaseList := h.hold(func(r *http.Request) bool {
		return strings.HasSuffix(r.URL.Path, "/changes") || strings.HasSuffix(r.URL.Path, "/children")
	})
	t.Cleanup(releaseList)
	synced := make(chan desktop.Report, 1)
	go func() {
		rep, err := w.e.Sync(w.ctx)
		if err != nil {
			t.Error(err)
		}
		synced <- rep
	}()
	<-listed
	downloading, releaseDownload := h.hold(func(r *http.Request) bool { return strings.HasSuffix(r.URL.Path, "/content") })
	t.Cleanup(releaseDownload)
	fetched := make(chan error, 1)
	go func() { fetched <- w.e.Fetch(w.ctx, "Trips/a") }()
	<-downloading
	releaseList()
	rep := <-synced
	releaseDownload()
	if err := <-fetched; err != nil {
		t.Log("open:", err)
	}
	if rep.TrashedHere != 0 {
		t.Fatalf("the folder went to the local trash while a file in it was opening: %+v", rep)
	}
}
