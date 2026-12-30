package api_test

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/keptbox/keptbox/server/internal/pgrun"
)

// A server that can start again by itself, its database named at the start or not.
func databaseServer(t *testing.T, given bool) (*client, config.Config, *atomic.Int32) {
	t.Helper()
	var cfg config.Config
	restarts := &atomic.Int32{}
	srv, _ := newServerDeps(t, func(c *config.Config) {
		c.DatabaseGiven = given
		cfg = *c
	}, func(d *api.Deps) { d.Restart = func() { restarts.Add(1) } })
	jar, _ := cookiejar.New(nil)
	return &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}, cfg, restarts
}

type setupDB struct {
	NeedsSetup bool `json:"needs_setup"`
	Database   *struct {
		Kind      string `json:"kind"`
		Choosable bool   `json:"choosable"`
	} `json:"database"`
}

// The setup's choice of database (K1730): SQLite, or a PostgreSQL database that answers and is empty;
// tried before it is kept, the password never said back, only before the first account, and not where
// the start names the database.
func TestTheDatabaseIsChosenAtSetup(t *testing.T) {
	c, cfg, restarts := databaseServer(t, false)
	var state setupDB
	c.expect(c.do("GET", "/api/v1/setup", ""), http.StatusOK).json(&state)
	if state.Database == nil || state.Database.Kind != "sqlite" || !state.Database.Choosable {
		t.Fatalf("%+v", state.Database)
	}
	// SQLite, the one in use: nothing to do.
	c.expect(c.do("POST", "/api/v1/setup/database", `{"address":""}`), http.StatusNoContent)
	// Not PostgreSQL, or not one address.
	for _, bad := range []string{"mysql://kept@db/kept", "/etc/passwd", "postgres://a@b/c host=evil"} {
		c.expect(c.do("POST", "/api/v1/setup/database", `{"address":"`+bad+`"}`), http.StatusBadRequest)
	}
	// Nobody there: said so, without the password.
	r := c.expect(c.do("POST", "/api/v1/setup/database", `{"address":"postgres://kept:s3cret-pw@127.0.0.1:1/kept?connect_timeout=2"}`), http.StatusBadGateway)
	if strings.Contains(string(r.body), "s3cret-pw") || !strings.Contains(string(r.body), "database_unreachable") {
		t.Fatalf("%s", r.body)
	}
	// From another site: refused.
	c.expect(c.do("POST", "/api/v1/setup/database", `{"address":""}`, "Sec-Fetch-Site", "cross-site"), http.StatusForbidden)
	if restarts.Load() != 0 {
		t.Fatal("restarted")
	}
	if _, err := os.Stat(cfg.DatabaseFile()); !os.IsNotExist(err) {
		t.Fatal("kept a database that was not used")
	}

	pgURL := dbtest.PostgresURL(t)
	// Stopped between the two steps, or one of them fails: the folder is not left tied to the old database with the new one named, for which no
	// start would go through.
	id := filepath.Join(cfg.StateDir(), "database-id")
	os.MkdirAll(filepath.Join(id, "in the way"), 0o750)
	if r := c.do("POST", "/api/v1/setup/database", `{"address":"`+pgURL+`"}`); r.StatusCode < 500 {
		t.Errorf("status %d", r.StatusCode)
	}
	if _, err := os.Stat(cfg.DatabaseFile()); !os.IsNotExist(err) {
		t.Error("named the database, and the folder is tied to the other")
	}
	os.RemoveAll(id)
	os.WriteFile(id, []byte("old\n"), 0o640)
	os.MkdirAll(filepath.Join(cfg.DatabaseFile(), "in the way"), 0o750)
	if r := c.do("POST", "/api/v1/setup/database", `{"address":"`+pgURL+`"}`); r.StatusCode < 500 {
		t.Errorf("status %d", r.StatusCode)
	}
	if b, err := os.ReadFile(id); err != nil || string(b) != "old\n" {
		t.Errorf("the database could not be named, and the folder is not tied to the one in use: %q %v", b, err)
	}
	os.RemoveAll(cfg.DatabaseFile())
	c.expect(c.do("POST", "/api/v1/setup/database", `{"address":"`+pgURL+`"}`), http.StatusAccepted)
	if restarts.Load() != 1 {
		t.Fatal("did not start again")
	}
	if saved, err := cfg.WithSavedDatabase(); err != nil || saved.Database != pgURL {
		t.Fatalf("%v %q", err, saved.Database)
	}
	if _, err := os.Stat(filepath.Join(cfg.StateDir(), "database-id")); !os.IsNotExist(err) {
		t.Fatal("the folder stays tied to the database it had")
	}

	// Sent to start again with that database: no first account here any more, which would be made in the
	// database left behind, nor another choice (K1791, audit A10).
	c.expect(c.do("POST", "/api/v1/setup", `{"username":"alice","email":"alice@example.com","password":"correct horse battery"}`), http.StatusConflict)
	c.expect(c.do("POST", "/api/v1/setup/database", `{"address":""}`), http.StatusConflict)
	if restarts.Load() != 1 {
		t.Fatal("restarted again")
	}
}

// After the first account: closed.
func TestTheDatabaseIsNotChosenAfterTheFirstAccount(t *testing.T) {
	c, _, restarts := databaseServer(t, false)
	c.setup()
	c.expect(c.do("POST", "/api/v1/setup/database", `{"address":""}`), http.StatusConflict)
	c.anon().expect(c.anon().do("POST", "/api/v1/setup/database", `{"address":""}`), http.StatusConflict)
	if restarts.Load() != 0 {
		t.Fatal("restarted after setup")
	}
}

func TestTheDatabaseNamedAtTheStartIsNotChosenAtSetup(t *testing.T) {
	c, cfg, restarts := databaseServer(t, true)
	var state setupDB
	c.expect(c.do("GET", "/api/v1/setup", ""), http.StatusOK).json(&state)
	if state.Database == nil || state.Database.Choosable {
		t.Fatalf("%+v", state.Database)
	}
	c.expect(c.do("POST", "/api/v1/setup/database", `{"address":"postgres://kept@127.0.0.1:1/kept"}`), http.StatusConflict)
	if _, err := os.Stat(cfg.DatabaseFile()); !os.IsNotExist(err) || restarts.Load() != 0 {
		t.Fatal("changed")
	}
}

type adminDB struct {
	Kind     string         `json:"kind"`
	Given    bool           `json:"given"`
	Address  string         `json:"address"`
	LastMove map[string]any `json:"last_move"`
}

// The admin page's move (K1730): an administrator's, with the password again; a PostgreSQL database tried
// first; the copy itself left to the next start, which the request asks for.
func TestAnAdministratorAsksForTheDatabaseToMove(t *testing.T) {
	c, cfg, restarts := databaseServer(t, false)
	c.setup()
	var state adminDB
	c.expect(c.do("GET", "/api/v1/admin/database", ""), http.StatusOK).json(&state)
	if state.Kind != "sqlite" || state.Given || state.LastMove != nil {
		t.Fatalf("%+v", state)
	}
	_, member, _ := c.addUser("member", "")
	member.expect(member.do("GET", "/api/v1/admin/database", ""), http.StatusForbidden)
	pgURL := dbtest.PostgresURL(t)
	member.expect(member.do("POST", "/api/v1/admin/database", `{"to":"postgres","address":"`+pgURL+`","password":"another good password"}`), http.StatusForbidden)
	const good = `"password":"correct horse battery"`
	c.expect(c.do("POST", "/api/v1/admin/database", `{"to":"sqlite",`+good+`}`), http.StatusBadRequest) // the one in use
	c.expect(c.do("POST", "/api/v1/admin/database", `{"to":"oracle",`+good+`}`), http.StatusBadRequest)
	c.expect(c.do("POST", "/api/v1/admin/database", `{"to":"postgres","address":"`+pgURL+`","password":"wrong one"}`), http.StatusForbidden)
	c.expect(c.do("POST", "/api/v1/admin/database", `{"to":"postgres","address":"postgres://kept@127.0.0.1:1/kept?connect_timeout=2",`+good+`}`), http.StatusBadGateway)
	c.expect(c.do("POST", "/api/v1/admin/database", `{"to":"postgres","address":"`+pgURL+`",`+good+`}`, "Sec-Fetch-Site", "cross-site"), http.StatusForbidden)
	// One with KeptBox's tables already, another server's perhaps: refused.
	used := dbtest.PostgresURL(t)
	if d, err := db.OpenPostgres(context.Background(), used); err != nil {
		t.Fatal(err)
	} else {
		migrate.Run(context.Background(), d, migrate.Embedded(), t.TempDir())
		d.Close()
	}
	c.expect(c.do("POST", "/api/v1/admin/database", `{"to":"postgres","address":"`+used+`",`+good+`}`), http.StatusConflict)
	if restarts.Load() != 0 {
		t.Fatal("restarted")
	}
	if _, err := os.Stat(cfg.DatabaseMoveFile()); !os.IsNotExist(err) {
		t.Fatal("a move asked for that should not be")
	}

	c.expect(c.do("POST", "/api/v1/admin/database", `{"to":"postgres","address":"`+pgURL+`",`+good+`}`), http.StatusAccepted)
	if restarts.Load() != 1 {
		t.Fatal("did not start again")
	}
	if to, err := config.TakeDatabaseMove(cfg); err != nil || to != pgURL {
		t.Fatalf("%v %q", err, to)
	}
	if fi, _ := os.Stat(cfg.DatabaseMoveFile()); fi != nil {
		t.Fatal("taken twice")
	}
}

func TestADatabaseNamedAtTheStartIsNotMovedFromTheAdminPage(t *testing.T) {
	c, cfg, restarts := databaseServer(t, true)
	c.setup()
	var state adminDB
	c.expect(c.do("GET", "/api/v1/admin/database", ""), http.StatusOK).json(&state)
	if !state.Given {
		t.Fatalf("%+v", state)
	}
	c.expect(c.do("POST", "/api/v1/admin/database", `{"to":"postgres","address":"postgres://kept@127.0.0.1:1/kept","password":"correct horse battery"}`), http.StatusConflict)
	if _, err := os.Stat(cfg.DatabaseMoveFile()); !os.IsNotExist(err) || restarts.Load() != 0 {
		t.Fatal("asked for")
	}
}

// fakePostgresPrograms is a folder whose postgres, initdb and pg_ctl say they are PostgreSQL 17 and do
// nothing else.
func fakePostgresPrograms(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range []string{"postgres", "initdb", "pg_ctl"} {
		os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\necho 'postgres (PostgreSQL) 17.6'\n"), 0o755)
	}
	return dir
}

type managedSetup struct {
	Database *struct {
		Managed *struct {
			Available bool   `json:"available"`
			Version   int    `json:"version"`
			Why       string `json:"why"`
		} `json:"managed"`
	} `json:"database"`
}

// KeptBox's own PostgreSQL (ADR 0048) is offered where its programs are, and not chosen where they are
// not; one that does not start is said so at the setup, with nothing kept and no start again.
func TestKeptBoxsOwnPostgreSQLIsChosenOnlyWhereItRuns(t *testing.T) {
	c, cfg, restarts := databaseServer(t, false)
	t.Setenv("KEPT_POSTGRES_BIN", t.TempDir()) // nothing there
	var state managedSetup
	c.expect(c.do("GET", "/api/v1/setup", ""), http.StatusOK).json(&state)
	if m := state.Database.Managed; m == nil || m.Available || !strings.Contains(m.Why, "not installed") {
		t.Fatalf("%+v", m)
	}
	c.expect(c.do("POST", "/api/v1/setup/database", `{"managed":true}`), http.StatusConflict)

	t.Setenv("KEPT_POSTGRES_BIN", fakePostgresPrograms(t))
	c.expect(c.do("GET", "/api/v1/setup", ""), http.StatusOK).json(&state)
	if m := state.Database.Managed; m == nil || !m.Available || m.Version != 17 {
		t.Fatalf("%+v", m)
	}
	// Programs that only say they are PostgreSQL: it does not start, and that is said now.
	r := c.expect(c.do("POST", "/api/v1/setup/database", `{"managed":true}`), http.StatusBadGateway)
	if !strings.Contains(string(r.body), "database_unreachable") {
		t.Fatalf("%s", r.body)
	}
	if restarts.Load() != 0 {
		t.Fatal("started again on a database that does not start")
	}
	if _, err := os.Stat(cfg.DatabaseFile()); !os.IsNotExist(err) {
		t.Fatal("kept a database that does not start")
	}
	// From another site: refused before anything is made.
	c.expect(c.do("POST", "/api/v1/setup/database", `{"managed":true}`, "Sec-Fetch-Site", "cross-site"), http.StatusForbidden)
}

// Where PostgreSQL's programs are (tools/check.sh runs this in PostgreSQL's container): chosen at the
// setup, made and tried, kept, and the server starts again on it.
func TestKeptBoxsOwnPostgreSQLChosenAtSetup(t *testing.T) {
	if _, err := pgrun.Find(0); err != nil {
		t.Skip("no PostgreSQL here:", err)
	}
	c, cfg, restarts := databaseServer(t, false)
	c.expect(c.do("POST", "/api/v1/setup/database", `{"managed":true}`), http.StatusAccepted)
	if restarts.Load() != 1 {
		t.Fatal("did not start again")
	}
	saved, err := cfg.WithSavedDatabase()
	if err != nil || !saved.DatabaseManaged || saved.Database != pgrun.Address(cfg.StateDir()) {
		t.Fatalf("%v %+v", err, saved)
	}
	if _, err := os.Stat(filepath.Join(pgrun.Cluster(cfg.StateDir()), "PG_VERSION")); err != nil {
		t.Fatal("not made")
	}
	if pgrun.Answers(context.Background(), cfg.StateDir()) {
		t.Fatal("left running: the start that follows starts it")
	}
}
