package dbcopy

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
)

// A server whose clock was ahead for some days: once it is right again, today's copy is the "oldest", and went the moment
// it was made. The next damage would have found only copies of those days.
func TestTodaysCopyStaysWhateverTheOthersAreCalled(t *testing.T) {
	ctx := t.Context()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "kept.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir := t.TempDir()
	ahead := time.Date(2099, 1, 1, 3, 0, 0, 0, time.UTC)
	for i := range 4 {
		if err := DailyCopy(ctx, d, dir, ahead.AddDate(0, 0, i), 3); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 12, 29, 3, 0, 0, 0, time.UTC)
	for i := range 3 {
		day := now.AddDate(0, 0, i)
		if err := DailyCopy(ctx, d, dir, day, 3); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "daily-"+day.Format("20060102")+Ext(d))); err != nil {
			t.Fatalf("the copy of today: %v", err)
		}
		if all, _ := filepath.Glob(filepath.Join(dir, "daily-*")); len(all) != 4 { // three of then, and today's
			t.Fatalf("%v", all)
		}
	}
}

// A copy that was cut off, by a power cut or a disk that went, is no copy. What it left stood in the way of that day's, on PostgreSQL, and lay there
// for good, as large as the database.
func TestAHalfCopyIsNotInTheWayOfTheNext(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	d := dbtest.Open(t, filepath.Join(t.TempDir(), "kept.db"))
	if _, err := d.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT, applied_at BIGINT)`); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC)
	today := filepath.Join(dir, "daily-20261230"+Ext(d))
	half := []string{today + ".part", today + ".part.tmp", today + ".tmp", filepath.Join(dir, "daily-20261105.sqlite.tmp"), filepath.Join(dir, "daily-20261105.keptdump.gz.part.tmp"),
		filepath.Join(dir, "db-v0067-20261105T030000.000Z.keptdump.gz.tmp"), filepath.Join(dir, "db-before-rollback-20261105T030000.keptdump.gz.tmp")}
	theirs := []string{filepath.Join(dir, "daily-notes.tmp"), filepath.Join(dir, "db-v0067-20261105T030000.000Z.sqlite"), filepath.Join(dir, "my.keptdump.gz.tmp")}
	for _, p := range append(theirs, half...) {
		if err := os.WriteFile(p, []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := DailyCopy(ctx, d, dir, day, 3); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(today); err != nil || fi.Size() < 5 {
		t.Errorf("today's copy: %v", err)
	}
	for _, p := range half {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s is still there", filepath.Base(p))
		}
	}
	for _, p := range theirs {
		if _, err := os.Lstat(p); err != nil {
			t.Error(err)
		}
	}
}

// Cut off, a copy is not there under its own name: before an upgrade it is what the way back goes by.
func TestACopyHasItsNameOnceItIsWhole(t *testing.T) {
	d := dbtest.Open(t, filepath.Join(t.TempDir(), "kept.db"))
	if _, err := d.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT, applied_at BIGINT)`); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "copy"+Ext(d))
	seen := false
	was := beforeName
	t.Cleanup(func() { beforeName = was })
	beforeName = func() {
		_, err := os.Lstat(p)
		seen = err == nil
	}
	if err := Save(t.Context(), d, p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(p); err != nil || seen {
		t.Errorf("there at the end: %v, there before that: %v", err == nil, seen)
	}
	if in, _ := os.ReadDir(filepath.Dir(p)); len(in) != 1 {
		t.Errorf("left beside it: %v", in)
	}
}
