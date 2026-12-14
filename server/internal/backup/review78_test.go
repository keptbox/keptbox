package backup

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

func place(t *testing.T) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(t.Context(), d, migrate.Embedded(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO users (id, username, display_name, email, password_hash, created_at, updated_at) VALUES ('u1', 'ada', 'Ada', 'a@example.com', 'x', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(dir, "copy")
	return &Manager{DB: d, Specs: map[string]string{"disk": to}, Names: []string{"disk"}, Log: slog.New(slog.DiscardHandler)}, to
}

func repos(t *testing.T, dir string) int {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, "*", "config"))
	if err != nil {
		t.Fatal(err)
	}
	return len(found)
}

// A backup turned on and never run leaves nothing at its place when another takes its place, or it is turned
// off. One that has sent something stays, as before.
func TestBackupsNeverRunDoNotPileUp(t *testing.T) {
	ctx := t.Context()
	m, dir := place(t)
	for _, passphrase := range []string{"a long passphrase", "another passphrase", "a third passphrase"} {
		if err := m.Enable(ctx, "u1", "disk", passphrase); err != nil {
			t.Fatal(err)
		}
		if n := repos(t, dir); n != 1 {
			t.Fatalf("%d backups at the place", n)
		}
	}
	if err := m.Disable(ctx, "u1", "disk"); err != nil {
		t.Fatal(err)
	}
	if n := repos(t, dir); n != 0 {
		t.Errorf("turned off, %d stay", n)
	}
	// One cut off after its first object: that is somebody's data.
	if err := m.Enable(ctx, "u1", "disk", "a long passphrase"); err != nil {
		t.Fatal(err)
	}
	found, _ := filepath.Glob(filepath.Join(dir, "*", "config"))
	if err := os.WriteFile(filepath.Join(filepath.Dir(found[0]), "object"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable(ctx, "u1", "disk", "another passphrase"); err != nil {
		t.Fatal(err)
	}
	if n := repos(t, dir); n != 2 {
		t.Errorf("with data in the first: %d at the place", n)
	}
	// And one that ran well, whatever is there now.
	if _, err := m.DB.Exec(`UPDATE backup_jobs SET last_ok_at = 5`); err != nil {
		t.Fatal(err)
	}
	if err := m.Disable(ctx, "u1", "disk"); err != nil {
		t.Fatal(err)
	}
	if n := repos(t, dir); n != 2 {
		t.Errorf("one that ran is gone: %d", n)
	}
}

// Making a backup takes 64 MB, as trying a passphrase does: one at a time, and nobody waits who has left.
func TestMakingABackupWaitsItsTurn(t *testing.T) {
	m, dir := place(t)
	trying <- struct{}{}
	defer func() { <-trying }()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := m.Enable(ctx, "u1", "disk", "a long passphrase"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
	if n := repos(t, dir); n != 0 {
		t.Errorf("%d made", n)
	}
	if err := m.Enable(t.Context(), "u1", "disk", strings.Repeat("x", 2000)); !errors.Is(err, ErrLongPassphrase) {
		t.Errorf("%v", err)
	}
}
