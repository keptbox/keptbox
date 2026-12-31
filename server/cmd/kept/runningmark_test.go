package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/pgrun"
)

// The note that the server runs was written every minute: a disk with nothing to do could never spin down (the
// owner, 2026-12-24, about an IronWolf at night). It is written on only when the database was, the disk being
// awake then anyway.
func TestARestingServerWritesNothingToSayThatItRuns(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	if err := os.MkdirAll(cfg.StateDir(), 0o750); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mark := filepath.Join(cfg.StateDir(), "running")
	written := func() time.Time {
		t.Helper()
		fi, err := os.Stat(mark)
		if err != nil {
			t.Fatal(err)
		}
		return fi.ModTime()
	}
	note := func(p string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	began := time.Now()
	note(cfg.DBPath(), began.Add(-time.Hour))
	stop := keepRunningMark(cfg, log, 5*time.Millisecond)
	first := written()
	time.Sleep(100 * time.Millisecond)
	if now := written(); !now.Equal(first) {
		t.Fatalf("written again with nothing done: %v, %v", first, now)
	}
	// Something is saved: the note follows, once.
	note(cfg.DBPath()+"-wal", time.Now())
	waitUntil(t, func() bool { return written().After(first) })
	time.Sleep(50 * time.Millisecond) // both files are written in two steps, and a look between them sees two changes
	second := written()
	time.Sleep(100 * time.Millisecond)
	if now := written(); !now.Equal(second) {
		t.Fatal("written on after that")
	}
	// The same with KeptBox's own PostgreSQL.
	wal := filepath.Join(pgrun.Cluster(cfg.StateDir()), "pg_wal")
	if err := os.MkdirAll(wal, 0o750); err != nil {
		t.Fatal(err)
	}
	note(filepath.Join(wal, "000000010000000000000001"), time.Now().Add(time.Second))
	waitUntil(t, func() bool { return written().After(second) })
	stop()
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Fatal("a clean stop leaves the note")
	}

	// One left behind is said at the next start, with when the server last did something.
	note(mark, began.Add(-3*time.Hour))
	keepRunningMark(cfg, log, time.Hour)()
	said, err := os.ReadFile(api.CrashFile(cfg))
	if err != nil || !strings.Contains(string(said), "stopped without closing") || !strings.Contains(string(said), began.Add(-3*time.Hour).Format(time.RFC3339)) {
		t.Fatalf("%s %v", said, err)
	}
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	for range 4000 { // 20 seconds: a busy disk takes some for the room that the first round sets aside
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("did not happen")
}
