package desktop_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// K1806: a quiet server is not listed again each pass; a change there is seen at once; a full listing
// comes every FullListingEvery passes all the same.
func TestAQuietServerIsNotListedAgain(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "a")
	if rep := w.sync(); !rep.Listed {
		t.Fatal("the first pass did not list")
	}
	w.sync() // its own upload is in the journal: listed once more
	if rep := w.sync(); rep.Listed {
		t.Fatal("listed with nothing new there")
	}
	w.upload(w.synced, "b.txt", "from there")
	if rep := w.sync(); !rep.Listed || rep.Downloaded != 1 {
		t.Fatalf("a change there: %+v", rep)
	}
	w.same()
	listed := 0
	for i := 0; i < desktop.FullListingEvery+2; i++ {
		if w.sync().Listed {
			listed++
		}
	}
	if listed == 0 {
		t.Fatal("never listed in full again")
	}
}

// The state as the first alpha kept it (a bare map) is read, and kept in the new form after.
func TestTheFirstAlphasStateIsRead(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "a")
	w.sync()
	b, _ := os.ReadFile(w.e.F.State)
	var st struct {
		Base map[string]desktop.Entry `json:"base"`
	}
	if err := jsonUnmarshal(b, &st); err != nil || len(st.Base) != 1 {
		t.Fatalf("%s %v", b, err)
	}
	old, _ := jsonMarshal(st.Base)
	os.WriteFile(w.e.F.State, old, 0o600)
	w.engine()
	// Known from the old state, a deletion here goes there; unknown, the file would come back.
	os.Remove(filepath.Join(w.local, "a.txt"))
	w.approve()
	if rep := w.sync(); rep.TrashedThere != 1 || rep.Downloaded != 0 {
		t.Fatalf("the old state was not read: %+v", rep)
	}
}

// cutOnce cuts the first upload's body off after some bytes, as a network dropping mid-way does.
type cutOnce struct {
	cut atomic.Bool
}

func (c *cutOnce) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodPatch && c.cut.CompareAndSwap(false, true) {
		r.Body = io.NopCloser(io.MultiReader(io.LimitReader(r.Body, 300_000), errReader{}))
	}
	return http.DefaultTransport.RoundTrip(r)
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("the network went away") }

func TestACutUploadGoesOnFromWhereItGot(t *testing.T) {
	w := newWorld(t)
	cut := &cutOnce{}
	r, err := desktop.SignIn(w.ctx, w.url, "alice", "correct horse battery", "", &http.Client{Transport: cut})
	if err != nil {
		t.Fatal(err)
	}
	content := bytes.Repeat([]byte("0123456789"), 100_000) // a megabyte
	p := filepath.Join(t.TempDir(), "big.bin")
	os.WriteFile(p, content, 0o600)
	f, _ := os.Open(p)
	defer f.Close()
	id, err := r.Upload(w.ctx, w.synced.ID, "big.bin", f, int64(len(content)), time.Now(), nil)
	if err != nil {
		t.Fatalf("not gone on: %v", err)
	}
	if !cut.cut.Load() {
		t.Fatal("the cut never happened")
	}
	got, _, err := w.d.Open(w.ctx, w.user.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(got)
	got.Close()
	if !bytes.Equal(b, content) {
		t.Fatalf("%d bytes, not the file's %d", len(b), len(content))
	}
}

func jsonMarshal(v any) ([]byte, error)   { return json.Marshal(v) }
func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
