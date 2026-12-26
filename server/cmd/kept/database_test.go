package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// A server's data folder on SQLite, with an account and a folder in it.
func sqliteServer(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(context.Background(), cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := migrate.Run(context.Background(), d, migrate.Embedded(), cfg.BackupDir()); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u1', 'ayşe', 'a@example.com', 'Ayşe', 1, 1)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('n0', 'u1', NULL, '', '', 'dir', 1, 1)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('n1', 'u1', 'n0', 'Belgeler', 'belgeler', 'dir', 1, 1)`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return cfg
}

func count(t *testing.T, d *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := d.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// From SQLite to PostgreSQL, and from there to a new SQLite file: every row arrives, the source is not
// changed, and an occupied target or a running server stops it before anything is written.
func TestADatabaseIsCopiedBothWays(t *testing.T) {
	cfg := sqliteServer(t)
	t.Setenv("KEPT_DATA_DIR", "")
	pgURL := dbtest.PostgresURL(t)
	var out bytes.Buffer
	if err := databaseCommand([]string{"copy", "--data-dir", cfg.DataDir, "--to", pgURL}, &out, &out); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if !strings.Contains(out.String(), "Copied") || !strings.Contains(out.String(), "KEPT_DATABASE=") || strings.Contains(out.String(), "kept:kept@") {
		t.Fatalf("said: %s", out.String())
	}
	pg, err := db.OpenPostgres(context.Background(), pgURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	if count(t, pg, "users") != 1 || count(t, pg, "nodes") != 2 {
		t.Fatal("not every row arrived")
	}

	// Into it again: refused, nothing written.
	out.Reset()
	if err := databaseCommand([]string{"copy", "--data-dir", cfg.DataDir, "--to", pgURL}, &out, &out); err == nil || count(t, pg, "users") != 1 {
		t.Fatalf("copied into a database in use: %v", err)
	}

	// From PostgreSQL (the server told so) to a new SQLite file.
	t.Setenv("KEPT_DATABASE", pgURL)
	back := filepath.Join(t.TempDir(), "back.sqlite")
	out.Reset()
	if err := databaseCommand([]string{"copy", "--data-dir", cfg.DataDir, "--to", back}, &out, &out); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	b, err := db.Open(context.Background(), back)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if count(t, b, "nodes") != 2 {
		t.Fatal("not every row came back")
	}
	if err := databaseCommand([]string{"copy", "--data-dir", cfg.DataDir, "--to", back}, &out, &out); err == nil {
		t.Fatal("over an existing file")
	}

	// While the server runs: refused.
	release, err := db.Lock(lockPath(cfg))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := databaseCommand([]string{"copy", "--data-dir", cfg.DataDir, "--to", filepath.Join(t.TempDir(), "x.sqlite")}, &out, &out); err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("while running: %v", err)
	}
}

// kept backup on PostgreSQL writes a copy of its own, which goes back into an empty database.
func TestBackupOnPostgres(t *testing.T) {
	pgURL := dbtest.PostgresURL(t)
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	pg, err := db.OpenPostgres(context.Background(), pgURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	if _, err := migrate.Run(context.Background(), pg, migrate.Embedded(), cfg.BackupDir()); err != nil {
		t.Fatal(err)
	}
	pg.Exec(`INSERT INTO server_settings (key, value) VALUES ('kept', 'yes')`)
	t.Setenv("KEPT_DATABASE", pgURL)
	var out bytes.Buffer
	if err := dbBackup([]string{"--data-dir", cfg.DataDir}, &out, &out); err != nil {
		t.Fatal(err)
	}
	path := strings.TrimSpace(out.String())
	if !strings.HasSuffix(path, ".keptdump.gz") {
		t.Fatalf("wrote %s", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

// Going back to the build before an upgrade on PostgreSQL: the database is put back as its copy, and the
// database of now is kept beside it.
func TestRollbackPutsAPostgresDatabaseBack(t *testing.T) {
	ctx := context.Background()
	pgURL := dbtest.PostgresURL(t)
	cfg := config.Config{DataDir: t.TempDir(), Database: pgURL}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	pg, err := db.OpenPostgres(ctx, pgURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	res, err := migrate.Run(ctx, pg, migrate.Embedded(), cfg.BackupDir())
	if err != nil {
		t.Fatal(err)
	}
	pg.Exec(`INSERT INTO server_settings (key, value) VALUES ('when', 'before')`)
	backup := filepath.Join(cfg.BackupDir(), "db-before.keptdump.gz")
	if err := dbcopy.Save(ctx, pg, backup); err != nil {
		t.Fatal(err)
	}
	pg.Exec(`UPDATE server_settings SET value = 'after' WHERE key = 'when'`)
	pg.Exec(`INSERT INTO server_settings (key, value) VALUES ('later', 'x')`)

	if err := restoreDatabase(ctx, cfg, backup, res.To+1); err == nil {
		t.Fatal("a copy of another schema was taken")
	}
	if err := restoreDatabase(ctx, cfg, backup, res.To); err != nil {
		t.Fatal(err)
	}
	var when string
	pg.QueryRow(`SELECT value FROM server_settings WHERE key = 'when'`).Scan(&when)
	if when != "before" || count(t, pg, "server_settings") != 1 {
		t.Fatalf("not put back: %q, %d settings", when, count(t, pg, "server_settings"))
	}
	kept, _ := filepath.Glob(filepath.Join(cfg.BackupDir(), "db-before-rollback-*.keptdump.gz"))
	if len(kept) != 1 {
		t.Fatalf("the database of now was not kept: %v", kept)
	}
}

func TestTheDataFolderIsKnownWithoutTheSQLiteFile(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	if config.HasData(cfg.DataDir) {
		t.Fatal("an empty folder")
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if !config.HasData(cfg.DataDir) {
		t.Fatal("a server's folder on PostgreSQL, with no db.sqlite, is not seen as one")
	}
}

// The data folder and its database are tied together (ADR 0040): another folder's database, or an empty
// one where there was one, stops the start; --new-data ties them anew.
func TestTheFolderAndItsDatabaseBelongTogether(t *testing.T) {
	ctx := context.Background()
	open := func() (*sql.DB, config.Config) {
		cfg := config.Config{DataDir: t.TempDir()}
		if err := cfg.EnsureDirs(); err != nil {
			t.Fatal(err)
		}
		d, err := db.Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		if _, err := migrate.Run(ctx, d, migrate.Embedded(), cfg.BackupDir()); err != nil {
			t.Fatal(err)
		}
		return d, cfg
	}
	a, folderA := open()
	if err := bindFolder(ctx, folderA, a); err != nil {
		t.Fatal(err)
	}
	if err := bindFolder(ctx, folderA, a); err != nil {
		t.Fatalf("started again: %v", err)
	}
	// Another folder's database.
	b, folderB := open()
	if err := bindFolder(ctx, folderB, b); err != nil {
		t.Fatal(err)
	}
	if err := bindFolder(ctx, folderA, b); !errors.Is(err, ErrOtherDatabase) {
		t.Fatalf("another folder's database: %v", err)
	}
	// A new folder given a database already tied to another, with accounts in it.
	b.Exec(`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u1', 'ayse', 'a@example.com', '', 1, 1)`)
	fresh := config.Config{DataDir: t.TempDir()}
	if err := fresh.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := bindFolder(ctx, fresh, b); !errors.Is(err, ErrOtherDatabase) {
		t.Fatalf("a second folder on the same database: %v", err)
	}
	// An empty database for a folder that had one.
	empty, _ := open()
	if err := bindFolder(ctx, folderA, empty); !errors.Is(err, ErrOtherDatabase) {
		t.Fatalf("an empty database: %v", err)
	}
	// Asked for: tied anew.
	folderA.NewData = true
	if err := bindFolder(ctx, folderA, b); err != nil {
		t.Fatal(err)
	}
	folderA.NewData = false
	if err := bindFolder(ctx, folderA, b); err != nil {
		t.Fatalf("after --new-data: %v", err)
	}
	if err := bindFolder(ctx, folderB, b); !errors.Is(err, ErrOtherDatabase) {
		t.Fatalf("the folder it was taken from: %v", err)
	}
}

// A copy that is cut off leaves no database behind that looks like one, and would be in the way of the next try.
func TestACopyThatIsCutOffLeavesNoDatabase(t *testing.T) {
	cfg := sqliteServer(t)
	t.Setenv("KEPT_DATA_DIR", "")
	t.Setenv("KEPT_DATABASE", "")
	d, err := db.Open(context.Background(), cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	var whole bytes.Buffer
	err = dbcopy.Dump(context.Background(), d, &whole)
	d.Close()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	from, to := filepath.Join(dir, "copy.keptdump.gz"), filepath.Join(dir, "new.sqlite")
	var out bytes.Buffer
	for _, n := range []int{whole.Len() - 4, whole.Len()} {
		if err := os.WriteFile(from, whole.Bytes()[:n], 0o600); err != nil {
			t.Fatal(err)
		}
		err := databaseCommand([]string{"copy", "--data-dir", cfg.DataDir, "--from", from, "--to", to}, &out, &out)
		left, _ := filepath.Glob(to + "*")
		if n == whole.Len() {
			if err != nil || len(left) == 0 {
				t.Errorf("the whole one: %v, %v", err, left)
			}
		} else if err == nil || len(left) > 0 {
			t.Errorf("the one cut off: %v, left %v", err, left)
		}
	}
}
