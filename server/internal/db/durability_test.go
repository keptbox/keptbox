package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestADiskWithoutSharedMemoryGetsARollbackJournal(t *testing.T) {
	old := walWorks
	defer func() { walWorks = old }()
	walWorks = func(string) bool { return false }
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if mode, err := JournalMode(ctx, d); err != nil || mode != "truncate" {
		t.Fatalf("%q %v", mode, err)
	}
	if _, err := d.Exec(`CREATE TABLE t (n INTEGER); INSERT INTO t VALUES (1)`); err != nil {
		t.Fatal(err)
	}
}

func TestANormalDiskGetsWALAndNoProbeIsLeftBehind(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if mode, _ := JournalMode(ctx, d); mode != "wal" {
		t.Fatalf("%q", mode)
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".wal-probe*"))
	if len(left) != 0 {
		t.Fatalf("%v", left)
	}
}

func TestDamageIsFound(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "db.sqlite")
	d, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`CREATE TABLE t (n TEXT); CREATE INDEX i ON t (n)`); err != nil {
		t.Fatal(err)
	}
	for i := range 2000 {
		if _, err := d.Exec(`INSERT INTO t VALUES (?)`, fmt.Sprintf("row %d with some length to it", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := Check(ctx, d); err != nil {
		t.Fatalf("a good database: %v", err)
	}
	if _, err := d.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	junk := make([]byte, 4096)
	for i := range junk {
		junk[i] = 0xA5
	}
	if _, err := f.WriteAt(junk, 8192); err != nil { // as a torn write at a power cut would
		t.Fatal(err)
	}
	f.Close()
	d, err = Open(ctx, path)
	if err == nil {
		defer d.Close()
		err = Check(ctx, d)
	}
	if !errors.Is(err, ErrDamaged) && (err == nil || !IsDamage(err)) {
		t.Fatalf("got %v", err)
	}
}

func TestDailyCopiesAreMadeOnceADayAndTheNewestKept(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`CREATE TABLE t (n INTEGER); INSERT INTO t VALUES (7)`); err != nil {
		t.Fatal(err)
	}
	backups := filepath.Join(dir, "backups")
	if err := os.Mkdir(backups, 0o750); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)
	for i := range 10 {
		for range 2 { // the hourly run comes again the same day
			if err := DailyCopy(ctx, d, backups, day.AddDate(0, 0, i), 7); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, _ := filepath.Glob(filepath.Join(backups, "*"))
	if len(got) != 7 {
		t.Fatalf("%d: %v", len(got), got)
	}
	if filepath.Base(got[0]) != "daily-20261104.sqlite" || filepath.Base(got[6]) != "daily-20261110.sqlite" {
		t.Fatalf("%v", got)
	}
	copyDB, err := Open(ctx, got[6])
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var n int
	if err := copyDB.QueryRow(`SELECT n FROM t`).Scan(&n); err != nil || n != 7 {
		t.Fatalf("%d %v", n, err)
	}
}

func TestACopyCutOffLeavesNothingThatLooksLikeACopy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	now := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)
	if err := DailyCopy(ctx, d, filepath.Join(dir, "no-such-folder"), now, 7); err == nil {
		t.Fatal("no error")
	}
	stale := filepath.Join(dir, "daily-20261101.sqlite.tmp")
	if err := os.WriteFile(stale, []byte("half"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := DailyCopy(ctx, d, dir, now, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("left: %v", err)
	}
}
