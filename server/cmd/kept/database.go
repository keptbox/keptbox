package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/keptbox/keptbox/server/internal/pgrun"
)

// managedUp makes sure KeptBox's own PostgreSQL answers, for a command run beside the server or without
// it (ADR 0048): with the server running, its PostgreSQL does; without, the command starts it, holding
// the data folder's lock as the server would (locked: the command holds it already), and stops it when done.
func managedUp(ctx context.Context, cfg config.Config, locked bool) (stop func(), err error) {
	if !cfg.DatabaseManaged || pgrun.Answers(ctx, cfg.StateDir()) {
		return func() {}, nil
	}
	release := func() {}
	if !locked {
		if release, err = db.Lock(lockPath(cfg)); err != nil {
			return nil, fmt.Errorf("KeptBox's PostgreSQL does not answer, and the server holds the data folder: try again once it has started (%w)", err)
		}
	}
	s, err := pgrun.Start(ctx, cfg.StateDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		release()
		return nil, err
	}
	return func() { s.Stop(); release() }, nil
}

// openDatabase opens the server's metadata: SQLite in the data folder, or the PostgreSQL database the
// setting names (ADR 0040).
func openDatabase(ctx context.Context, cfg config.Config) (*sql.DB, error) {
	if db.IsPostgres(cfg.Database) {
		return db.OpenPostgres(ctx, cfg.Database)
	}
	return db.Open(ctx, cfg.DBPath())
}

// haveDatabase says whether there is a database to work on, for the commands that need one.
func haveDatabase(cfg config.Config) error {
	if db.IsPostgres(cfg.Database) {
		return nil // PostgreSQL says so itself when it is opened
	}
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		return fmt.Errorf("no database at %s: %w", cfg.DBPath(), err)
	}
	return nil
}

// databaseCommand: kept database copy --to <postgres://… | file.sqlite> [--from <file.keptdump.gz>].
// It copies the server's database (or a copy made by kept backup) into an empty one, the server stopped,
// and checks every table's rows afterwards (ADR 0040). The source is not changed. Search inside files is
// each database's own: the files are read for it again on the next start.
func databaseCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "copy" {
		return errors.New("usage: kept database copy --to <postgres://user:password@host/name | file.sqlite> [--from <copy.keptdump.gz>]")
	}
	fs := flag.NewFlagSet("kept database copy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envOr("KEPT_DATA_DIR", "./data"), "data directory (env KEPT_DATA_DIR)")
	to := fs.String("to", "", "the database to copy into: postgres://… (empty), or a SQLite file that does not exist yet")
	from := fs.String("from", "", "a copy made by kept backup on PostgreSQL (.keptdump.gz), instead of the server's database")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *to == "" {
		return errors.New("say where to copy to with --to")
	}
	cfg, err := located(*dataDir)
	if err != nil {
		return err
	}
	ctx := context.Background()
	release, err := db.Lock(lockPath(cfg))
	if errors.Is(err, db.ErrLocked) {
		return errors.New("the server is running: stop it first, nothing was changed")
	}
	if err != nil {
		return err
	}
	defer release()

	// What is copied: a dump file, or the server's database.
	var source io.ReadCloser
	var version int
	if *from != "" {
		f, err := os.Open(*from)
		if err != nil {
			return err
		}
		if version, _, err = dbcopy.Info(f); err != nil {
			f.Close()
			return fmt.Errorf("%s: %w", *from, err)
		}
		f.Seek(0, io.SeekStart)
		source = f
	} else {
		if err := haveDatabase(cfg); err != nil {
			return err
		}
		up, err := managedUp(ctx, cfg, true)
		if err != nil {
			return err
		}
		defer up()
		src, err := openDatabase(ctx, cfg)
		if err != nil {
			return err
		}
		defer src.Close()
		if version, err = dbcopy.Version(ctx, src); err != nil {
			return err
		}
		pr, pw := io.Pipe()
		go func() { pw.CloseWithError(dbcopy.Dump(ctx, src, pw)) }()
		source = pr
	}
	defer source.Close()

	// Where it goes: an empty PostgreSQL database, or a new SQLite file.
	dst, err := openEmpty(ctx, *to)
	if err != nil {
		return err
	}
	defer dst.Close()
	counts, err := fill(ctx, cfg, dst, version, source)
	if err != nil {
		if dst.Close(); !db.IsPostgres(*to) { // made by this, and empty: it would only be in the way of trying again
			for _, p := range sqliteFiles(*to) {
				os.Remove(p)
			}
		}
		return err
	}
	var total int64
	for _, n := range counts {
		total += n
	}
	fmt.Fprintf(stdout, "Copied %d rows of %d tables, each checked.\n", total, len(counts))
	if db.IsPostgres(*to) {
		fmt.Fprintf(stdout, "Start the server with KEPT_DATABASE=%s to use it.\n", db.Redacted(*to))
	} else if strings.HasSuffix(*to, ".sqlite") {
		fmt.Fprintf(stdout, "To use it, put it at %s with the server stopped, and start it without KEPT_DATABASE.\n", cfg.DBPath())
	}
	fmt.Fprintln(stdout, "The files are read again for search inside them on the next start.")
	return nil
}

// openEmpty opens the database a copy goes into: an empty PostgreSQL database, or a SQLite file that does
// not exist yet. Neither is changed when it is not.
func openEmpty(ctx context.Context, to string) (*sql.DB, error) {
	if db.IsPostgres(to) {
		dst, err := db.OpenPostgres(ctx, to)
		if err != nil {
			return nil, err
		}
		if at, err := dbcopy.Version(ctx, dst); err == nil && at > 0 {
			dst.Close()
			return nil, errNotEmpty
		}
		return dst, nil
	}
	path, err := filepath.Abs(to)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err == nil {
		return nil, fmt.Errorf("%s exists: give a new file; nothing was changed", path)
	}
	return db.Open(ctx, path)
}

var errNotEmpty = errors.New("the database to copy into has KeptBox's tables already: give an empty one; nothing was changed")

// fill puts a copy into dst, made ready for it at the copy's version, and counts every table's rows after.
func fill(ctx context.Context, cfg config.Config, dst *sql.DB, version int, source io.Reader) (map[string]int64, error) {
	if _, err := migrate.RunTo(ctx, dst, migrate.Embedded(), cfg.BackupDir(), version); err != nil {
		return nil, err
	}
	counts, err := dbcopy.Load(ctx, dst, version, source)
	if err != nil {
		return nil, fmt.Errorf("the copy did not go in, and nothing of it stayed: %w", err)
	}
	return counts, nil
}

// ErrOtherDatabase: the data folder and the database are not each other's.
var ErrOtherDatabase = errors.New("the data folder and the database do not belong together")

// bindFolder ties the data folder and its database together with an id written in both (ADR 0040): on
// PostgreSQL they live apart, and a server given another folder's database, or an empty one by a typing
// slip, would show the wrong files or ask for a setup over them. A first start writes the id in both; a
// copy made by kept database copy carries it. --new-data starts afresh where they differ.
func bindFolder(ctx context.Context, cfg config.Config, d *sql.DB) error {
	path := filepath.Join(cfg.StateDir(), "database-id")
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	folder := strings.TrimSpace(string(raw))
	var stored string
	if err := d.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'database_id'`).Scan(&stored); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	switch {
	case folder != "" && stored != "" && folder != stored && !cfg.NewData:
		return fmt.Errorf("%w: this data folder (%s) was used with another database. Start with the database it was used with, or with --new-data to tie it to this one", ErrOtherDatabase, cfg.DataDir)
	case folder == "" && stored != "" && !cfg.NewData && hasAccounts(ctx, d):
		// A folder that never had a database, given one that belongs to another folder: two servers would
		// share it.
		return fmt.Errorf("%w: this database is another data folder's. Give this one its own database, or start with --new-data to tie the database to this folder instead", ErrOtherDatabase)
	case folder != "" && stored == "" && !cfg.NewData:
		var users int
		d.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&users)
		if users == 0 {
			return fmt.Errorf("%w: this data folder (%s) was used with a database, and this one is empty. Is the database setting right? Start with --new-data to set up a new server over this folder", ErrOtherDatabase, cfg.DataDir)
		}
	}
	id := stored
	if id == "" || cfg.NewData && folder != stored {
		id = folder
		if id == "" || cfg.NewData && stored != "" {
			id = ids.New()
		}
		if _, err := d.ExecContext(ctx, `INSERT INTO server_settings (key, value) VALUES ('database_id', ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, id); err != nil {
			return err
		}
	}
	if folder != id {
		return os.WriteFile(path, []byte(id+"\n"), 0o640)
	}
	return nil
}

func hasAccounts(ctx context.Context, d *sql.DB) bool {
	var users int
	d.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&users)
	return users > 0
}
