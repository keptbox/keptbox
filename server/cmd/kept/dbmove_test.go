package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/pgrun"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// moved is movePending for a server that uses no PostgreSQL of its own, before or after.
func moved(ctx context.Context, cfg config.Config) config.Config {
	got, pg := movePending(ctx, cfg, nil, quiet)
	pg.Stop()
	return got
}

// KeptBox's own PostgreSQL (ADR 0048), where PostgreSQL's programs are (tools/check.sh runs this in
// PostgreSQL's container): SQLite into it and back, every row along, and into it again, the folder left
// from before put among the backups, not filled over.
func TestTheMoveIntoKeptBoxsOwnPostgreSQL(t *testing.T) {
	if _, err := pgrun.Find(0); err != nil {
		t.Skip("no PostgreSQL here:", err)
	}
	ctx := context.Background()
	cfg := sqliteServer(t)
	first, _ := openDatabase(ctx, cfg)
	if err := bindFolder(ctx, cfg, first); err != nil {
		t.Fatal(err)
	}
	first.Close()

	if err := config.RequestDatabaseMove(cfg, config.Managed); err != nil {
		t.Fatal(err)
	}
	onPG, pg := movePending(ctx, cfg, nil, quiet)
	if pg == nil || !onPG.DatabaseManaged || onPG.Database != pgrun.Address(cfg.StateDir()) || users(t, onPG) != 1 {
		t.Fatalf("not on KeptBox's PostgreSQL with its rows: %+v", onPG)
	}
	if r := lastMove(t, cfg); r.Error != "" || r.From != "sqlite" || r.To != "managed" {
		t.Fatalf("result: %+v", r)
	}
	if saved, _ := os.ReadFile(cfg.DatabaseFile()); strings.TrimSpace(string(saved)) != config.Managed {
		t.Fatalf("the setting: %q", saved)
	}
	again, err := cfg.WithSavedDatabase()
	if err != nil || !again.DatabaseManaged || again.Database != onPG.Database {
		t.Fatalf("the next start: %+v %v", again, err)
	}
	// In use: not into itself.
	config.RequestDatabaseMove(onPG, config.Managed)
	if got, still := movePending(ctx, onPG, pg, quiet); still != pg || !got.DatabaseManaged {
		t.Fatal("moved into the one in use")
	}
	if r := lastMove(t, cfg); !strings.Contains(r.Error, "in use") {
		t.Fatalf("result: %+v", r)
	}

	// A command with the server stopped starts it, and stops it after.
	pg.Stop()
	up, err := managedUp(ctx, onPG, false)
	if err != nil || users(t, onPG) != 1 {
		t.Fatalf("a command could not reach it: %v", err)
	}
	up()
	if pgrun.Answers(ctx, cfg.StateDir()) {
		t.Fatal("a command left it running")
	}

	pg, err = pgrun.Start(ctx, cfg.StateDir(), quiet)
	if err != nil {
		t.Fatal(err)
	}
	config.RequestDatabaseMove(onPG, config.ToSQLite)
	back, still := movePending(ctx, onPG, pg, quiet)
	still.Stop()
	if back.DatabaseManaged || back.Database != "" || users(t, back) != 1 {
		t.Fatalf("not back on SQLite: %+v", back)
	}

	// Into it again: the folder from before, with its tables, goes among the backups as it is.
	config.RequestDatabaseMove(back, config.Managed)
	onPG, pg = movePending(ctx, back, nil, quiet)
	defer pg.Stop()
	if !onPG.DatabaseManaged || users(t, onPG) != 1 {
		t.Fatalf("not on a new one: %+v %+v", onPG, lastMove(t, cfg))
	}
	if aside, _ := filepath.Glob(filepath.Join(cfg.BackupDir(), "postgres-before-*", "PG_VERSION")); len(aside) != 1 {
		t.Fatalf("the folder from before: %v", aside)
	}
}

func lastMove(t *testing.T, cfg config.Config) MoveResult {
	t.Helper()
	raw, err := os.ReadFile(cfg.DatabaseMoveResult())
	if err != nil {
		t.Fatal(err)
	}
	var r MoveResult
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func users(t *testing.T, cfg config.Config) int {
	t.Helper()
	d, err := openDatabase(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	return count(t, d, "users")
}

// The admin page's move (K1730) happens at the next start: SQLite to PostgreSQL and back, every row
// along, the setting kept for the server's user alone, the old SQLite file among the backups and never
// again where the server would take it for the database.
func TestTheAdminPagesMoveHappensAtTheStart(t *testing.T) {
	ctx := context.Background()
	cfg := sqliteServer(t)
	first, _ := openDatabase(ctx, cfg)
	if err := bindFolder(ctx, cfg, first); err != nil {
		t.Fatal(err)
	}
	first.Close()
	pgURL := dbtest.PostgresURL(t)

	// Nothing asked: nothing done.
	if got := moved(ctx, cfg); got.Database != "" {
		t.Fatal("moved unasked")
	}

	// To PostgreSQL.
	if err := config.RequestDatabaseMove(cfg, pgURL); err != nil {
		t.Fatal(err)
	}
	onPG := moved(ctx, cfg)
	if onPG.Database != pgURL || users(t, onPG) != 1 {
		t.Fatalf("not on PostgreSQL with its rows: %q", onPG.Database)
	}
	if r := lastMove(t, cfg); r.Error != "" || r.From != "sqlite" || r.To != "postgres" || r.Rows < 3 {
		t.Fatalf("result: %+v", r)
	}
	if _, err := os.Stat(cfg.DatabaseMoveFile()); !os.IsNotExist(err) {
		t.Fatal("the request stayed, to be done again at every start")
	}
	if fi, err := os.Stat(cfg.DatabaseFile()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the setting, with a password in it: %v %v", fi, err)
	}
	if _, err := os.Stat(cfg.DBPath()); !os.IsNotExist(err) {
		t.Fatal("the old SQLite file stayed where a start without the setting would take it for the database")
	}
	if set, _ := os.ReadFile(cfg.DatabaseMoveResult()); strings.Contains(string(set), "kept:") {
		t.Fatal("the result tells the password's user and more")
	}
	// The next start reads the setting; the folder is still its database's.
	again, err := cfg.WithSavedDatabase()
	if err != nil || again.Database != pgURL {
		t.Fatalf("%v %q", err, again.Database)
	}
	pg, _ := openDatabase(ctx, again)
	if err := bindFolder(ctx, again, pg); err != nil {
		t.Fatalf("the copy is not the folder's: %v", err)
	}
	pg.Close()
	// Named at the start, the setting is not looked at.
	given := cfg
	given.DatabaseGiven, given.Database = true, "postgres://someone@elsewhere/kept"
	if got, _ := given.WithSavedDatabase(); got.Database != "postgres://someone@elsewhere/kept" {
		t.Fatal("the web app's choice over the start's")
	}

	// Back to SQLite.
	if err := config.RequestDatabaseMove(onPG, config.ToSQLite); err != nil {
		t.Fatal(err)
	}
	back := moved(ctx, onPG)
	if back.Database != "" || users(t, back) != 1 {
		t.Fatalf("not on SQLite with its rows: %q", back.Database)
	}
	if _, err := os.Stat(cfg.DatabaseFile()); !os.IsNotExist(err) {
		t.Fatal("the PostgreSQL setting stayed")
	}
	if r := lastMove(t, cfg); r.Error != "" || r.To != "sqlite" {
		t.Fatalf("result: %+v", r)
	}

	// Into a database that is not empty (the PostgreSQL one has the tables now): refused, SQLite stays.
	if err := config.RequestDatabaseMove(back, pgURL); err != nil {
		t.Fatal(err)
	}
	if got := moved(ctx, back); got.Database != "" || users(t, got) != 1 {
		t.Fatal("moved into a database in use")
	}
	if r := lastMove(t, cfg); !strings.Contains(r.Error, "tables already") {
		t.Fatalf("result: %+v", r)
	}
	if _, err := os.Stat(cfg.DatabaseMoveFile()); !os.IsNotExist(err) {
		t.Fatal("a failed request stays, to fail at every start")
	}

	// Named at the start: the request is not done.
	named := back
	named.DatabaseGiven = true
	config.RequestDatabaseMove(named, pgURL)
	if got := moved(ctx, named); got.Database != "" {
		t.Fatal("moved a database named at the start")
	}
	if r := lastMove(t, cfg); !strings.Contains(r.Error, "KEPT_DATABASE") {
		t.Fatalf("result: %+v", r)
	}

	// A request that is not one: nothing done.
	os.WriteFile(cfg.DatabaseMoveFile(), []byte("/etc/passwd\n"), 0o600)
	if got := moved(ctx, back); got.Database != "" || users(t, got) != 1 {
		t.Fatal("followed a request that is not one")
	}
}

// A copy that fails into SQLite leaves no half file behind, and the database in use stays.
func TestAFailedMoveToSQLiteLeavesNothing(t *testing.T) {
	ctx := context.Background()
	cfg := sqliteServer(t)
	pgURL := dbtest.PostgresURL(t)
	config.RequestDatabaseMove(cfg, pgURL)
	onPG := moved(ctx, cfg)
	if onPG.Database != pgURL {
		t.Fatal("not moved")
	}
	// A file where the copy would be made, not removable as a file: the copy cannot be made.
	if err := os.MkdirAll(onPG.DBPath()+".moving/x", 0o750); err != nil {
		t.Fatal(err)
	}
	config.RequestDatabaseMove(onPG, config.ToSQLite)
	if got := moved(ctx, onPG); got.Database != pgURL {
		t.Fatal("switched without a copy")
	}
	if lastMove(t, cfg).Error == "" {
		t.Fatal("no reason given")
	}
	if _, err := os.Stat(cfg.DBPath()); !os.IsNotExist(err) {
		t.Fatal("a database file appeared")
	}
	if saved, _ := cfg.WithSavedDatabase(); saved.Database != pgURL {
		t.Fatal("the setting changed")
	}
}

// The old database is put aside whole or not at all: without its file, the next start would begin a new one.
func TestADatabaseIsPutAsideWholeOrNotAtAll(t *testing.T) {
	cfg := sqliteServer(t)
	now, err := os.ReadFile(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.DBPath()+"-wal", []byte("changes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cfg.BackupDir(), "old.sqlite-wal", "in the way"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := setAside(cfg, "old.sqlite"); err == nil {
		t.Fatal("it went through")
	}
	if raw, _ := os.ReadFile(cfg.DBPath()); !bytes.Equal(raw, now) {
		t.Error("the database is not in its place")
	}
	if raw, _ := os.ReadFile(cfg.DBPath() + "-wal"); string(raw) != "changes" {
		t.Error("its last changes are not")
	}
}

// Nothing takes the place of a file that is there: it can be the only copy of an older database.
func TestADatabaseIsNotPutOverAnother(t *testing.T) {
	for _, there := range []string{"old.sqlite", "old.sqlite-wal", "old.sqlite-shm"} {
		cfg := sqliteServer(t)
		now, err := os.ReadFile(cfg.DBPath())
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(cfg.BackupDir(), there)
		if err := os.MkdirAll(cfg.BackupDir(), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("an older one"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := setAside(cfg, "old.sqlite"); err == nil {
			t.Errorf("%s: it went through", there)
		}
		if raw, _ := os.ReadFile(p); string(raw) != "an older one" {
			t.Errorf("%s is another one now", there)
		}
		if raw, _ := os.ReadFile(cfg.DBPath()); !bytes.Equal(raw, now) {
			t.Errorf("%s: the database is not in its place", there)
		}
	}
}
