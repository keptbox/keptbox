package drive_test

import (
	"context"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// The line is cut at any moment of a move, the moment it is written down among them: the disk and the
// database say the same after it.
func TestACutLineNeverPartsTheDiskFromTheDatabase(t *testing.T) {
	e := setup(t)
	a, err := e.d.Mkdir(e.ctx, e.user.ID, e.root.ID, "A", false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.d.Mkdir(e.ctx, e.user.ID, e.root.ID, "B", false)
	if err != nil {
		t.Fatal(err)
	}
	n := e.upload(a, "f.txt", "x", "fail")
	where := map[string]string{a.ID: "A", b.ID: "B"}
	began := time.Now()
	if n, err = e.d.Update(e.ctx, e.user.ID, n.ID, n.Rev, drive.Change{ParentID: &b.ID}); err != nil {
		t.Fatal(err)
	}
	long := time.Since(began)
	cut := 0
	for i := range 400 {
		to := a.ID
		if *n.ParentID == a.ID {
			to = b.ID
		}
		ctx, stop := context.WithCancel(e.ctx)
		time.AfterFunc(time.Duration(rand.Int63n(int64(long)*3/2+1)), stop)
		if _, err := e.d.Update(ctx, e.user.ID, n.ID, n.Rev, drive.Change{ParentID: &to}); err != nil {
			cut++
		}
		stop()
		if n, err = e.d.Get(e.ctx, e.user.ID, n.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(e.cfg.DataDir, "files", "alice", where[*n.ParentID], "f.txt")); err != nil {
			t.Fatalf("move %d: the database says %s, the disk does not: %v", i, where[*n.ParentID], err)
		}
	}
	if cut == 0 {
		t.Skip("never cut in the middle")
	}
}
