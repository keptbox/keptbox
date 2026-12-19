package desktop_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestDiskReserveBeforeAnyDownload(t *testing.T) {
	w, net := demandWorld(t)
	w.upload(w.synced, "a", "1234")
	w.sync()
	for _, tc := range []struct{ free, total int64 }{{1_000_000_003, 10_000_000_000}, {2_000_000_003, 40_000_000_000}} {
		w.e.Space(tc.free, tc.total)
		if err := w.e.Fetch(w.ctx, "a"); err == nil || !strings.Contains(err.Error(), "5%") {
			t.Fatal(err)
		}
	}
	w.e.F.OnDemand = false
	if rep, err := w.e.Sync(w.ctx); err != nil || len(rep.Problems) != 1 || net.gets.Load() != 0 {
		t.Fatal(rep, err)
	}
	w.e.Space(2_000_000_004, 40_000_000_000)
	w.sync()
	w.same()
}

func TestNoHalfFileOrStateWhenDiskFills(t *testing.T) {
	w := newWorld(t)
	w.upload(w.synced, "a", "first")
	w.sync()
	w.upload(w.synced, "a", "second")
	w.e.FillDisk(false)
	if rep, err := w.e.Sync(w.ctx); err != nil || len(rep.Problems) != 1 || w.here()["a"] != "first" {
		t.Fatal(rep, err)
	}
	w.engine()
	before, _ := os.ReadFile(w.e.F.State)
	w.e.FillDisk(true)
	if _, err := w.e.Sync(w.ctx); !errors.Is(err, syscall.ENOSPC) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(w.e.F.State); err != nil || string(b) != string(before) {
		t.Fatal("state changed", err)
	}
	for _, dir := range []string{filepath.Join(w.local, desktop.Kept, "tmp"), filepath.Dir(w.e.F.State)} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range entries {
			if f.Name() != "state.json" {
				t.Fatal(f.Name())
			}
		}
	}
	w.engine()
	w.sync()
	w.same()
}

func clientFor(t *testing.T, w *world) *desktop.Client {
	t.Helper()
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestQuotaAfterSync(t *testing.T) {
	w := newWorld(t)
	c := clientFor(t, w)
	w.write("a", "1234")
	c.Pass(w.ctx)
	if s := c.Status().Storage; s == nil || s.Limit != nil || s.Used != 4 {
		t.Fatal(s)
	}
	if _, err := w.db.Exec("UPDATE users SET quota_bytes=5"); err != nil {
		t.Fatal(err)
	}
	w.write("b", "too large")
	c.Pass(w.ctx)
	if s := c.Status().Storage; s == nil || s.Limit == nil || *s.Limit != 5 || s.Used != 4 || len(c.Status().Report.Problems) != 1 {
		t.Fatal(c.Status())
	}
}
