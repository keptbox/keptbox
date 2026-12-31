package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
	"github.com/keptbox/keptbox/server/internal/pgrun"
)

// MoveResult is how the last move between SQLite and PostgreSQL went, for the admin page (K1730).
type MoveResult struct {
	At    int64  `json:"at"`
	From  string `json:"from"`
	To    string `json:"to"`
	Rows  int64  `json:"rows"`
	Error string `json:"error,omitempty"`
}

// movePending does a move the admin page asked for (K1730, ADR 0042) at the start, before anything opens
// the database: nothing writes while it is copied. It copies the database in use into the other, checks
// every table's rows, and only then uses the new one; the one it came from is left as it was (SQLite's
// file is put among the backups). A move that fails leaves the server on the database it had, and says
// why on the admin page. It answers the configuration to start with.
func movePending(ctx context.Context, cfg config.Config, pg *pgrun.Server, log *slog.Logger) (config.Config, *pgrun.Server) {
	to, err := config.TakeDatabaseMove(cfg)
	if err != nil {
		log.Error("database move: the request could not be read; nothing was moved", "err", err)
		return cfg, pg
	}
	if to == "" {
		return cfg, pg
	}
	result := MoveResult{At: time.Now().UnixMilli(), From: kindOfConfig(cfg), To: kindOf(to)}
	switch {
	case cfg.DatabaseGiven:
		err = errors.New("the database is set where the server is started (KEPT_DATABASE): change it there")
	case result.From == result.To:
		err = errors.New("that database is the one in use")
	case to == config.Managed:
		// KeptBox's own PostgreSQL, made afresh: one left from an earlier move away from it goes among
		// the backups, as it is, and the copy goes into a new one (ADR 0048).
		log.Info("database move: copying", "from", result.From, "to", "KeptBox's PostgreSQL")
		var made *pgrun.Server
		if made, err = pgrun.StartFresh(ctx, cfg.FastState(), cfg.AsideDir(), log); err == nil {
			var next config.Config
			if next, result.Rows, err = moveDatabase(ctx, cfg, to); err == nil {
				cfg, pg = next, made
			} else {
				made.Stop()
				os.RemoveAll(pgrun.Cluster(cfg.FastState())) // made by this move, and only half filled
			}
		}
	default:
		log.Info("database move: copying", "from", result.From, "to", db.Redacted(to))
		var next config.Config
		next, result.Rows, err = moveDatabase(ctx, cfg, to)
		if err == nil {
			cfg = next
		}
	}
	if err != nil {
		result.Error = err.Error()
		log.Error("database move: not done; the database in use stays", "err", err)
	} else {
		log.Info("database move: done", "to", result.To, "rows", result.Rows)
	}
	if raw, err := json.Marshal(result); err == nil {
		os.WriteFile(cfg.DatabaseMoveResult(), raw, 0o600)
	}
	return cfg, pg
}

func kindOf(database string) string {
	if database == config.Managed {
		return "managed"
	}
	if db.IsPostgres(database) {
		return "postgres"
	}
	return config.ToSQLite
}

// kindOfConfig is the kind of the database a server uses: KeptBox's own PostgreSQL is a kind of its own.
func kindOfConfig(cfg config.Config) string {
	if cfg.DatabaseManaged {
		return "managed"
	}
	return kindOf(cfg.Database)
}

// moveDatabase copies the database in use into `to` and switches to it.
func moveDatabase(ctx context.Context, cfg config.Config, to string) (config.Config, int64, error) {
	if err := haveDatabase(cfg); err != nil {
		return cfg, 0, err
	}
	src, err := openDatabase(ctx, cfg)
	if err != nil {
		return cfg, 0, err
	}
	defer src.Close()
	version, err := dbcopy.Version(ctx, src)
	if err != nil {
		return cfg, 0, err
	}
	target := to
	if to == config.Managed {
		target = pgrun.Address(cfg.FastState())
	}
	if to == config.ToSQLite {
		// Into a file of its own first: the one in its place is moved only once the copy is whole.
		target = cfg.DBPath() + ".moving"
		for _, p := range sqliteFiles(target) {
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				return cfg, 0, err
			}
		}
	}
	dst, err := openEmpty(ctx, target)
	if err != nil {
		return cfg, 0, err
	}
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(dbcopy.Dump(ctx, src, pw)) }()
	counts, err := fill(ctx, cfg, dst, version, pr)
	pr.Close()
	dst.Close()
	src.Close()
	if err != nil {
		if to == config.ToSQLite {
			for _, p := range sqliteFiles(target) {
				os.Remove(p)
			}
		}
		return cfg, 0, err
	}
	var rows int64
	for _, n := range counts {
		rows += n
	}
	stamp := time.Now().Format("20060102-150405")
	next := cfg
	if to == config.ToSQLite {
		// The SQLite file left from before PostgreSQL, if any, goes among the backups; the copy takes its place.
		if err := setAside(cfg, "db-before-sqlite-"+stamp+".sqlite"); err != nil {
			return cfg, 0, err
		}
		if _, err := moveAll(sqliteFiles(target), sqliteFiles(cfg.DBPath())); err != nil {
			return cfg, 0, err
		}
		if err := config.SaveDatabase(cfg, ""); err != nil {
			return cfg, 0, err
		}
		next.Database, next.DatabaseManaged = "", false
		return next, rows, nil
	}
	if err := config.SaveDatabase(cfg, to); err != nil {
		return cfg, 0, err
	}
	next.Database, next.DatabaseManaged = target, to == config.Managed
	// SQLite's file is no longer the database: among the backups, so that losing the setting can never
	// start the server on it, out of date (the folder's tie to its database refuses an empty one).
	if err := setAside(cfg, "db-before-postgres-"+stamp+".sqlite"); err != nil {
		log := slog.Default()
		log.Warn("database move: the old SQLite file stays where it was", "err", err)
	}
	return next, rows, nil
}

// sqliteFiles is a SQLite database's file and the two that may be beside it.
func sqliteFiles(path string) []string { return []string{path, path + "-wal", path + "-shm"} }

// setAside moves the SQLite database that was used, if there is one, among the ones kept on its disk as name.
func setAside(cfg config.Config, name string) error {
	if _, err := os.Stat(cfg.DBPath()); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := os.MkdirAll(cfg.AsideDir(), 0o750); err != nil {
		return err
	}
	if _, err := moveAll(sqliteFiles(cfg.DBPath()), sqliteFiles(filepath.Join(cfg.AsideDir(), name))); err != nil {
		return fmt.Errorf("put the old database aside: %w", err)
	}
	return nil
}

// moveAll gives the files of a database other names, all that are there or none: one without the others is not the same database. Nor do
// they take the place of others, or stand beside one's that are left. back undoes it.
func moveAll(from, to []string) (back func(), err error) {
	for _, p := range to {
		if _, err := os.Lstat(p); err == nil {
			return nil, fmt.Errorf("%s: %w", p, fs.ErrExist)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	moved := 0
	back = func() {
		for i := moved - 1; i >= 0; i-- {
			os.Rename(to[i], from[i]) // one that was not there is not there now
		}
	}
	for i := range from {
		if err := os.Rename(from[i], to[i]); err != nil && !errors.Is(err, os.ErrNotExist) {
			back()
			return nil, err
		}
		moved++
	}
	return back, nil
}
