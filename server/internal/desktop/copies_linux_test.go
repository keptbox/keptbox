package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hanwen/go-fuse/v2/fuse"
)

// A copy cleaned up by a pass while the Remove question was open is not a failure: the others go, the state
// is saved, and the list is empty.
func TestRemoveCopiesAfterOneWasCleaned(t *testing.T) {
	e := viewEngine(t)
	e.F.RemoteID = "a"
	c, err := Open(filepath.Join(t.TempDir(), "settings"))
	if err != nil {
		t.Fatal(err)
	}
	c.s.Folders = []Pair{{Local: e.F.Local, RemoteID: "a", OnDemand: true}}
	c.engines["a"] = e
	v := e.View()
	for _, p := range []string{"first", "second"} {
		if err := os.WriteFile(e.abs(p), []byte("only"), 0600); err != nil {
			t.Fatal(err)
		}
		if code := v.Unlink(nil, &fuse.InHeader{NodeId: 1}, p); code != fuse.OK {
			t.Fatal(code)
		}
	}
	shown := c.SafetyCopies(e.F.Local)
	if len(shown.Paths()) != 2 {
		t.Fatal(shown.Paths())
	}
	e.mu.Lock()
	gone := shown.Paths()[0]
	if err := e.removeCopy(gone, shown.files[gone]); err != nil { // as cleanCopies does
		t.Fatal(err)
	}
	e.mu.Unlock()
	if err := c.RemoveCopies(shown); err != nil {
		t.Fatal(err)
	}
	if left := c.SafetyCopies(e.F.Local); left != nil {
		t.Fatal(left.Paths())
	}
}

// Copies taken out of .keptbox/trash by hand while KeptBox was closed leave no origin behind: a pass would
// ask the server's trash about them every time.
func TestStaleOriginsDropped(t *testing.T) {
	e := viewEngine(t)
	e.origins = map[string]copyOrigin{trashDir + "/2026-01-01T00.00.00/gone": {Node: "n", Hash: "h", Size: 4}}
	e.mu.Lock()
	if err := e.save(); err != nil {
		t.Fatal(err)
	}
	e.mu.Unlock()
	again, err := NewEngine(e.F, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.origins) != 0 {
		t.Fatal(again.origins)
	}
}
