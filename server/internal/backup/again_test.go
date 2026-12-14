package backup

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// A place chosen again starts afresh: what the last run said is gone, as when the job was REPLACEd
// (ADR 0040 wrote it as ON CONFLICT … DO UPDATE, which both databases take).
func TestAJobMadeAgainStartsAfresh(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO users (id, username, display_name, email, password_hash, created_at, updated_at) VALUES ('u1', 'ada', 'Ada', 'a@example.com', 'x', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	m := &Manager{DB: d, Specs: map[string]string{"disk": filepath.Join(dir, "copy")}, Names: []string{"disk"}}
	if err := m.Enable(ctx, "u1", "disk", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE backup_jobs SET folders = '["a"]', last_run_at = 5, last_ok_at = 5, last_error = 'no', last_files = 3, last_sent = 2, last_skipped = 1`); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable(ctx, "u1", "disk", ""); err != nil {
		t.Fatal(err)
	}
	var n int
	var folders, lastErr *string
	var runAt, files *int64
	if err := d.QueryRow(`SELECT count(*), max(folders), max(last_error), max(last_run_at), max(last_files) FROM backup_jobs`).Scan(&n, &folders, &lastErr, &runAt, &files); err != nil {
		t.Fatal(err)
	}
	if n != 1 || folders != nil || lastErr != nil || runAt != nil || files != nil {
		t.Fatalf("jobs %d, folders %v, error %v, run %v, files %v: not afresh", n, folders, lastErr, runAt, files)
	}
}
