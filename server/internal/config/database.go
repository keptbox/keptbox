package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/keptbox/keptbox/server/internal/pgrun"
)

// The database chosen in the web app (K1730, ADR 0042): at the first setup, or from the admin page. It is
// kept in the data folder, next to what it belongs to, and read at every start. --database and
// KEPT_DATABASE, when given, are whoever runs the server's word and win: then nothing is chosen in the web
// app. The file holds a PostgreSQL address with its password, so only the server's user can read it.

// DatabaseFile holds the PostgreSQL address chosen in the web app; without it, SQLite.
func (c Config) DatabaseFile() string { return filepath.Join(c.StateDir(), "database") }

// DatabaseMoveFile asks the next start to copy the database to another and use that one.
func (c Config) DatabaseMoveFile() string { return filepath.Join(c.StateDir(), "database-move") }

// DatabaseMoveResult says how the last move went, for the admin page.
func (c Config) DatabaseMoveResult() string {
	return filepath.Join(c.StateDir(), "database-move-result.json")
}

// ToSQLite, in a move request, is SQLite in the data folder.
const ToSQLite = "sqlite"

// Managed, kept as the database chosen or in a move request, is a PostgreSQL KeptBox runs itself in the
// data folder (ADR 0048). Its address is worked out at each start, from where the data folder is then.
const Managed = "managed"

var errSavedDatabase = errors.New("the database chosen in the web app is not a postgres:// address")

// valid says whether s may be kept as the database chosen: a PostgreSQL address, or KeptBox's own.
func valid(s string) bool { return isPostgres(s) || s == Managed }

// WithSavedDatabase is c with the database chosen in the web app, when nobody named one at start.
func (c Config) WithSavedDatabase() (Config, error) {
	if c.DatabaseGiven {
		return c, nil
	}
	raw, err := os.ReadFile(c.DatabaseFile())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	saved := strings.TrimSpace(string(raw))
	if saved == "" {
		return c, nil
	}
	if !valid(saved) {
		return c, fmt.Errorf("%w: %s", errSavedDatabase, c.DatabaseFile())
	}
	c.Database = saved
	if saved == Managed {
		c.Database, c.DatabaseManaged = pgrun.Address(c.StateDir()), true
	}
	return c, nil
}

// SaveDatabase keeps address as the database to use from the next start; empty means SQLite, Managed
// KeptBox's own PostgreSQL.
func SaveDatabase(c Config, address string) error {
	if address == "" {
		if err := os.Remove(c.DatabaseFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if !valid(address) {
		return errSavedDatabase
	}
	return writeSecret(c.DatabaseFile(), address)
}

// RequestDatabaseMove asks the next start to copy the database to `to` (ToSQLite, Managed or a
// postgres:// address) and use that one from then on.
func RequestDatabaseMove(c Config, to string) error {
	if to != ToSQLite && !valid(to) {
		return errSavedDatabase
	}
	return writeSecret(c.DatabaseMoveFile(), to)
}

// TakeDatabaseMove reads a move request and removes it, so that a move that fails is not tried at every
// start: the database in use stays. It answers "" when there is none.
func TakeDatabaseMove(c Config) (string, error) {
	raw, err := os.ReadFile(c.DatabaseMoveFile())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if err := os.Remove(c.DatabaseMoveFile()); err != nil {
		return "", err
	}
	to := strings.TrimSpace(string(raw))
	if to != ToSQLite && !valid(to) {
		return "", errSavedDatabase
	}
	return to, nil
}

func isPostgres(s string) bool {
	s = strings.ToLower(s)
	return strings.HasPrefix(s, "postgres://") || strings.HasPrefix(s, "postgresql://")
}

// writeSecret writes text to path for the server's user alone, whole or not at all.
func writeSecret(path, text string) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text + "\n")
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
