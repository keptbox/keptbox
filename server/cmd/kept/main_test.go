package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

func TestBackupCommandWhileTheDatabaseIsOpen(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir()}
	cfg.EnsureDirs()
	live, err := db.Open(ctx, cfg.DBPath()) // as if the server were running
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	migrate.Run(ctx, live, migrate.Embedded(), cfg.BackupDir())
	live.Exec(`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u1', 'alice', 'a@example.com', 'A', 0, 0)`)

	target := filepath.Join(t.TempDir(), "copy.sqlite")
	var out bytes.Buffer
	if err := run([]string{"backup", "-data-dir", cfg.DataDir, "-to", target}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != target {
		t.Fatalf("printed %q", out.String())
	}
	copyDB, err := db.Open(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var name string
	if err := copyDB.QueryRow(`SELECT username FROM users`).Scan(&name); err != nil || name != "alice" {
		t.Fatalf("backup content: %q %v", name, err)
	}
	// Never overwrites.
	if err := run([]string{"backup", "-data-dir", cfg.DataDir, "-to", target}, io.Discard, io.Discard); err == nil {
		t.Fatal("existing file overwritten")
	}
	// A default name under .kept/backups.
	out.Reset()
	if err := run([]string{"backup", "-data-dir", cfg.DataDir}, &out, io.Discard); err != nil || !strings.Contains(out.String(), "/.kept/backups/manual-") {
		t.Fatalf("default: %q %v", out.String(), err)
	}
	if err := run([]string{"backup", "-data-dir", t.TempDir()}, io.Discard, io.Discard); err == nil {
		t.Fatal("missing database should be an error")
	}
}
