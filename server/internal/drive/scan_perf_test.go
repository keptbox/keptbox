package drive_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Opt-in: KEPT_PERF=1 go test -run ScanPerformance -v ./internal/drive/
func TestScanPerformance(t *testing.T) {
	if os.Getenv("KEPT_PERF") == "" {
		t.Skip("set KEPT_PERF=1 to run")
	}
	e := setup(t)
	const dirs, perDir = 200, 100
	for i := 0; i < dirs; i++ {
		d := e.disk(fmt.Sprintf("folder-%03d", i))
		os.MkdirAll(d, 0o750)
		for j := 0; j < perDir; j++ {
			os.WriteFile(filepath.Join(d, fmt.Sprintf("file-%03d.txt", j)), []byte(fmt.Sprintf("content %d %d", i, j)), 0o640)
		}
	}
	start := time.Now()
	res, err := e.d.ScanUser(e.ctx, e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("first scan: %d items indexed in %v", res.Added, time.Since(start).Round(time.Millisecond))

	start = time.Now()
	n, _ := e.d.HashPending(e.ctx)
	t.Logf("hashing: %d files in %v", n, time.Since(start).Round(time.Millisecond))

	start = time.Now()
	res, _ = e.d.ScanUser(e.ctx, e.user.ID)
	t.Logf("rescan with no changes: %v (changed=%v)", time.Since(start).Round(time.Millisecond), res.Changed())

	start = time.Now()
	list, _ := e.d.List(e.ctx, e.user.ID, e.mustFind("folder-000").ID)
	t.Logf("list a folder of %d: %v", len(list), time.Since(start).Round(time.Microsecond))
}
