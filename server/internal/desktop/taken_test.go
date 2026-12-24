package desktop_test

import (
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// Something the server does not show holds the name there: a file on its disk that it does not know yet. The
// server gives ours another name, and it has that name here too, rather than be sent again in every pass.
func TestANameTakenThereUnseenIsNotSentAgainAndAgain(t *testing.T) {
	w := newWorld(t)
	w.write("A/x.txt", "x")
	w.sync()
	unseen := filepath.Join(w.data, "files", "alice", "Laptop", "A", "f.txt")
	if err := os.WriteFile(unseen, []byte("unseen"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.write("A/f.txt", "mine")
	rep, err := w.e.Sync(w.ctx)
	if err != nil || !hasEvent(rep, desktop.Event{What: desktop.Renamed, Path: "A/f.txt", To: "A/f (2).txt"}) {
		t.Fatalf("%v %+v", err, rep)
	}
	for range 3 {
		w.quiet()
	}
	w.expect(w.here(), "A A/f (2).txt A/x.txt")
	w.same()
	if b, _ := os.ReadFile(unseen); string(b) != "unseen" {
		t.Fatal("the unseen file was touched")
	}
}

// Another file of the new name is here: it is not written over.
func TestTheNameTheServerGaveIsTakenHere(t *testing.T) {
	w := newWorld(t)
	os.WriteFile(filepath.Join(w.data, "files", "alice", "Laptop", "f.txt"), []byte("unseen"), 0o600)
	w.write("f.txt", "mine")
	w.write("f (2).txt", "another")
	for range 3 {
		w.e.Sync(w.ctx)
	}
	got := map[string]int{}
	for _, c := range w.here() {
		got[c]++
	}
	if got["mine"] != 1 || got["another"] != 1 || len(w.here()) != 2 {
		t.Fatalf("%v", w.here())
	}
	w.same()
}

// madeMeanwhile lets something happen on the server just before the first upload is begun: after the pass
// listed what is there.
type madeMeanwhile struct {
	once sync.Once
	make func()
}

func (m *madeMeanwhile) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodPost && r.URL.Path == "/api/v1/uploads" {
		m.once.Do(m.make)
	}
	return http.DefaultTransport.RoundTrip(r)
}

// A pass stopped while a file was going: the server finishes it a moment later, after the next pass listed
// what is there. That pass sends the file again, sees that the very same is there, and keeps the one.
func TestAFileTheServerFinishedMeanwhileIsNotThereTwice(t *testing.T) {
	for _, c := range []struct{ what, there, expect string }{
		{"the same bytes", "mine", "A A/f.txt A/x.txt"},
		{"other bytes", "other", "A A/f (2).txt A/f.txt A/x.txt"},
	} {
		t.Run(c.what, func(t *testing.T) {
			w := newWorld(t)
			w.write("A/x.txt", "x")
			w.sync()
			meanwhile := &madeMeanwhile{make: func() { w.upload(w.at("A"), "f.txt", c.there) }}
			r, err := desktop.SignIn(w.ctx, w.url, "alice", "correct horse battery", "", &http.Client{Transport: meanwhile})
			if err != nil {
				t.Fatal(err)
			}
			w.r = r
			w.engine()
			w.write("A/f.txt", "mine")
			if _, err := w.e.Sync(w.ctx); err != nil {
				t.Fatal(err)
			}
			w.sync()
			w.quiet()
			w.expect(w.here(), c.expect)
			w.same()
		})
	}
}
