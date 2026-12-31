package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
	"github.com/keptbox/keptbox/server/internal/pgrun"
)

// SQLite or PostgreSQL chosen in the web app (K1730, ADR 0042): at the first setup, before there is
// anything to copy, and later from the admin page, which asks the next start to copy the database over
// and use the copy. When whoever runs the server names the database (--database, KEPT_DATABASE), it is
// theirs to change, and neither is offered.

type databaseChoice struct {
	Kind      string `json:"kind"`      // sqlite, postgres, or managed: KeptBox's own PostgreSQL (ADR 0048)
	Choosable bool   `json:"choosable"` // false when the start names it, or the server cannot start again itself
	// What there is to choose from, when it can be chosen.
	Managed *managedChoice `json:"managed,omitempty"`
	Running []string       `json:"running,omitempty"` // where a PostgreSQL answers: hosts (port 5432), socket folders
}

// managedChoice says whether KeptBox can run a PostgreSQL of its own here: PostgreSQL's programs are on
// this machine (always in the Docker image), and KeptBox does not run as root.
type managedChoice struct {
	Available bool   `json:"available"`
	Version   int    `json:"version,omitempty"`
	Why       string `json:"why,omitempty"`
}

func managedHere() *managedChoice {
	p, err := pgrun.Find(0)
	if err != nil {
		return &managedChoice{Why: err.Error()}
	}
	return &managedChoice{Available: true, Version: p.Major}
}

// databaseChoices is the database in use and, when another can be chosen, what there is.
func (s *server) databaseChoices(ctx context.Context) *databaseChoice {
	out := &databaseChoice{Kind: s.databaseKind(), Choosable: s.databaseChoosable()}
	if out.Choosable {
		out.Managed, out.Running = managedHere(), pgrun.Running(ctx)
	}
	return out
}

func (s *server) databaseKind() string {
	if s.Config.DatabaseManaged {
		return config.Managed
	}
	if db.IsPostgres(s.Config.Database) {
		return "postgres"
	}
	return config.ToSQLite
}

// databaseChoosable: not named by whoever runs the server, and the server can start again by itself.
func (s *server) databaseChoosable() bool { return !s.Config.DatabaseGiven && s.Restart != nil }

var (
	errNoManaged     = errors.New("KeptBox cannot run PostgreSQL here")
	errNotPostgres   = errors.New("give a PostgreSQL address: postgres://user:password@host:5432/name")
	errDatabaseInUse = errors.New("that database has KeptBox's tables already: give an empty one")
)

// tryPostgres opens the database at address, sees that it is empty of KeptBox, and lets it go. Its own
// error says what went wrong (no answer, wrong password, no such database), without the password.
func tryPostgres(ctx context.Context, address string) error {
	if !db.IsPostgres(address) || strings.ContainsAny(address, " \t\r\n") {
		return errNotPostgres
	}
	d, err := db.OpenPostgres(ctx, address)
	if err != nil {
		return err
	}
	defer d.Close()
	if at, err := dbcopy.Version(ctx, d); err == nil && at > 0 {
		return errDatabaseInUse
	}
	return nil
}

// tryManaged makes KeptBox's own PostgreSQL afresh and starts it, and stops it again.
func tryManaged(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	if m := managedHere(); !m.Available {
		return fmt.Errorf("%w: %s", errNoManaged, m.Why)
	}
	pg, err := pgrun.StartFresh(ctx, cfg.FastState(), cfg.AsideDir(), log)
	if err != nil {
		return err
	}
	pg.Stop()
	return nil
}

// databaseError answers a database that could not be used, with what went wrong.
func databaseError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errNotPostgres):
		writeError(w, http.StatusBadRequest, "invalid_input", err.Error())
	case errors.Is(err, errDatabaseInUse):
		writeError(w, http.StatusConflict, "database_not_empty", err.Error())
	case errors.Is(err, errNoManaged):
		writeError(w, http.StatusConflict, "postgres_not_installed", err.Error())
	default:
		writeError(w, http.StatusBadGateway, "database_unreachable", "KeptBox could not use that database: "+err.Error())
	}
}

// setupDatabase is the setup's choice of database, before the administrator's account: SQLite, or a
// PostgreSQL database that is reachable and empty. Nothing is in the database yet, so nothing is copied;
// the server starts again on the one chosen. Like the choice of disk, it is open only before anyone has an
// account, and only on a server that was not told its database.
func (s *server) setupDatabase(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross_origin", "cross-site request refused")
		return
	}
	var in struct {
		Address string `json:"address"`
		Managed bool   `json:"managed"` // KeptBox's own PostgreSQL, in the data folder (ADR 0048)
	}
	if !readJSON(w, r, &in) {
		return
	}
	s.setupMu.Lock() // checked and done with no first account made between (K1791)
	defer s.setupMu.Unlock()
	needs, err := s.Auth.NeedsSetup(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !needs || s.restarting || !s.databaseChoosable() {
		s.fail(w, r, auth.ErrSetupDone)
		return
	}
	// It reaches out to an address it is given, before anyone signs in: a few tries a minute.
	if !s.loginIPs.Allow(s.limitKey(r)) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts; wait a minute and try again")
		return
	}
	address := strings.TrimSpace(in.Address)
	if in.Managed {
		if s.Config.DatabaseManaged {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// Made and started once now, so that what goes wrong is said here and not by a server that
		// does not come back; the start that follows starts it again.
		if err := tryManaged(r.Context(), s.Config, s.Log); err != nil {
			databaseError(w, err)
			return
		}
		address = config.Managed
	} else if address == s.Config.Database && !s.Config.DatabaseManaged {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if address != "" && address != config.Managed {
		if err := tryPostgres(r.Context(), address); err != nil {
			databaseError(w, err)
			return
		}
	}
	// No account yet, so the folder is tied afresh to the database chosen (ADR 0040). It is let go of first: stopped between the two, it is tied
	// again to the one it had. The other way round it would be tied to that one with the new one named, and no start would go through.
	path := filepath.Join(s.Config.StateDir(), "database-id")
	id, err := os.ReadFile(path)
	if err == nil {
		err = os.Remove(path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.fail(w, r, err)
		return
	}
	if err := config.SaveDatabase(s.Config, address); err != nil {
		if id != nil {
			err = errors.Join(err, os.WriteFile(path, id, 0o640))
		}
		s.fail(w, r, err)
		return
	}
	s.Log.Info("the database was chosen at setup; starting again with it", "database", db.Redacted(address))
	s.restarting = true
	w.WriteHeader(http.StatusAccepted)
	s.Restart()
}

type adminDatabase struct {
	Kind string `json:"kind"`
	// What there is to move to, when it is not named at the start: as at the setup.
	Managed *managedChoice `json:"managed,omitempty"`
	Running []string       `json:"running,omitempty"`
	Address string         `json:"address,omitempty"` // PostgreSQL's, without the password
	Given   bool           `json:"given"`             // named where the server is started: changed there
	// The last move, as the start that did it wrote it: when, from, to, rows, error.
	LastMove json.RawMessage `json:"last_move,omitempty"`
}

func (s *server) adminDatabase(w http.ResponseWriter, r *http.Request) {
	choices := s.databaseChoices(r.Context())
	out := adminDatabase{Kind: choices.Kind, Given: !choices.Choosable, Managed: choices.Managed, Running: choices.Running}
	if out.Kind == "postgres" {
		out.Address = db.Redacted(s.Config.Database)
	}
	if raw, err := os.ReadFile(s.Config.DatabaseMoveResult()); err == nil && json.Valid(raw) {
		out.LastMove = raw
	}
	writeJSON(w, http.StatusOK, out)
}

// adminMoveDatabase asks the next start to copy the database to the other kind and use the copy: while
// the server is not serving, nothing writes during the copy. The password again, as for anything that
// changes the whole server; a PostgreSQL database is tried first, so a typing slip is found now and not
// at the start.
func (s *server) adminMoveDatabase(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To       string `json:"to"` // sqlite, postgres or managed
		Address  string `json:"address"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !s.databaseChoosable() {
		writeError(w, http.StatusConflict, "database_given", "the database is set where the server is started (KEPT_DATABASE): change it there")
		return
	}
	if in.To != config.ToSQLite && in.To != "postgres" && in.To != config.Managed {
		writeError(w, http.StatusBadRequest, "invalid_input", "to must be sqlite, postgres or managed")
		return
	}
	if in.To == s.databaseKind() {
		writeError(w, http.StatusBadRequest, "invalid_input", "that is the database in use")
		return
	}
	if !s.passwordAgain(w, r, in.Password) {
		return
	}
	to := config.ToSQLite
	if in.To == config.Managed {
		// Made at the start that does the move; only whether it can be is known now.
		if m := managedHere(); !m.Available {
			databaseError(w, fmt.Errorf("%w: %s", errNoManaged, m.Why))
			return
		}
		to = config.Managed
	}
	if in.To == "postgres" {
		to = strings.TrimSpace(in.Address)
		if err := tryPostgres(r.Context(), to); err != nil {
			databaseError(w, err)
			return
		}
	}
	if err := config.RequestDatabaseMove(s.Config, to); err != nil {
		s.fail(w, r, err)
		return
	}
	os.Remove(s.Config.DatabaseMoveResult()) // the next one is this move's
	s.Log.Info("database move asked for; starting again to copy", "to", in.To, "by", userFrom(r.Context()).Username)
	w.WriteHeader(http.StatusAccepted)
	s.Restart()
}
