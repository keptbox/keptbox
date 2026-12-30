// Package migrate upgrades the database schema on startup.
//
// Guarantees, so that "pull the new image and restart" is always safe:
//   - Any older schema upgrades straight to the latest; there are no
//     "you must upgrade to X first" steps.
//   - Before touching an existing database, a full copy is written to the
//     backup directory (SQLite's VACUUM INTO; on PostgreSQL a copy the server writes), so a failed upgrade can be rolled back
//     by restoring that file.
//   - Each migration runs in its own transaction and is recorded only if it
//     succeeds.
//   - A database written by a newer KeptBox is never opened by an older
//     one: the server refuses to start instead of corrupting data.
//
// Migration files live in migrations/ and are named NNNN_description.sql,
// numbered from 0001 without gaps. Released migrations must never be edited;
// add a new one instead.
package migrate

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	dbpkg "github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
)

//go:embed migrations/*.sql postgres/*.sql
var embedded embed.FS

// sqliteSet is the migrations compiled into this binary, as Embedded gives them: Run takes them for
// PostgreSQL's own when the database is PostgreSQL (ADR 0040).
type sqliteSet struct{ fs.FS }

// Embedded returns the migrations compiled into this binary.
func Embedded() fs.FS {
	sub, err := fs.Sub(embedded, "migrations")
	if err != nil {
		panic(err)
	}
	return sqliteSet{sub}
}

// EmbeddedPostgres returns PostgreSQL's migrations: a baseline equal to SQLite's schema at its number,
// then the same numbers as SQLite's, each written for PostgreSQL.
func EmbeddedPostgres() fs.FS {
	sub, err := fs.Sub(embedded, "postgres")
	if err != nil {
		panic(err)
	}
	return sub
}

// KeepBackups is how many pre-migration backups are retained.
const KeepBackups = 10

type Migration struct {
	Version int
	Name    string
	SQL     string
}

type Result struct {
	From, To int    // schema version before and after
	Applied  int    // number of migrations applied
	Backup   string // path of the pre-migration backup, if one was taken
}

// ErrSchemaNewer means the database was written by a newer KeptBox version.
var ErrSchemaNewer = errors.New("database schema is newer than this KeptBox version")

var fileRe = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

// Load reads and validates the migrations in fsys.
func Load(fsys fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	var migs []Migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		m := fileRe.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration %q: name must look like 0001_description.sql", e.Name())
		}
		v, _ := strconv.Atoi(m[1])
		body, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, err
		}
		migs = append(migs, Migration{Version: v, Name: m[2], SQL: string(body)})
	}
	sort.Slice(migs, func(i, j int) bool { return migs[i].Version < migs[j].Version })
	// A set may start at a baseline (PostgreSQL's, ADR 0040): the schema as the other set has it there.
	first := 1
	if len(migs) > 0 && migs[0].Name == "baseline" {
		first = migs[0].Version
	}
	for i, m := range migs {
		if m.Version != first+i {
			return nil, fmt.Errorf("migrations must be numbered %d..n without gaps or duplicates; found %04d at position %d", first, m.Version, i+1)
		}
	}
	return migs, nil
}

// Run brings the database schema up to date.
func Run(ctx context.Context, db *sql.DB, fsys fs.FS, backupDir string) (Result, error) {
	return RunTo(ctx, db, fsys, backupDir, 0)
}

// RunTo brings the schema up to version upTo (0: the latest): to put back a copy of an older version, the
// database is made at that version first (ADR 0040, a rollback on PostgreSQL).
func RunTo(ctx context.Context, db *sql.DB, fsys fs.FS, backupDir string, upTo int) (Result, error) {
	postgres := dbpkg.DialectOf(db) == dbpkg.Postgres
	if _, ok := fsys.(sqliteSet); ok && postgres {
		fsys = EmbeddedPostgres()
	}
	migs, err := Load(fsys)
	if err != nil {
		return Result{}, err
	}
	table := `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT    NOT NULL,
		applied_at INTEGER NOT NULL
	)`
	if postgres {
		table = `CREATE TABLE IF NOT EXISTS schema_migrations (version BIGINT PRIMARY KEY, name TEXT NOT NULL, applied_at BIGINT NOT NULL)`
	}
	if _, err := db.ExecContext(ctx, table); err != nil {
		return Result{}, fmt.Errorf("prepare schema_migrations: %w", err)
	}

	current, err := CurrentVersion(ctx, db)
	if err != nil {
		return Result{}, err
	}
	latest := 0
	if len(migs) > 0 {
		latest = migs[len(migs)-1].Version
	}
	if upTo > 0 {
		if upTo > latest {
			return Result{}, fmt.Errorf("schema v%d is newer than this build knows (v%d)", upTo, latest)
		}
		for len(migs) > 0 && migs[len(migs)-1].Version > upTo {
			migs = migs[:len(migs)-1]
		}
		latest = upTo
	}
	res := Result{From: current, To: current}

	if current > latest {
		return res, fmt.Errorf("%w: database is at schema v%d but this build only knows v%d. "+
			"Run the newer KeptBox version again, or restore a backup from %s", ErrSchemaNewer, current, latest, backupDir)
	}
	if current == latest {
		return res, nil
	}

	if current > 0 && current < migs[0].Version-1 {
		return res, fmt.Errorf("database is at schema v%d, before this build's first migration %04d", current, migs[0].Version)
	}
	if current > 0 {
		path, err := backup(ctx, db, backupDir, current)
		if err != nil {
			return res, fmt.Errorf("back up database before migrating (nothing was changed): %w", err)
		}
		res.Backup = path
		pruneBackups(backupDir, KeepBackups, path)
	}

	for _, m := range migs {
		if m.Version <= current {
			continue
		}
		if err := apply(ctx, db, m); err != nil {
			if res.Backup != "" {
				return res, fmt.Errorf("%w. The database before this upgrade was saved to %s", err, res.Backup)
			}
			return res, err
		}
		res.To = m.Version
		res.Applied++
	}
	return res, nil
}

// CurrentVersion returns the applied schema version, 0 for an empty database.
func CurrentVersion(ctx context.Context, db *sql.DB) (int, error) {
	var v int
	err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v)
	if err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return v, nil
}

func apply(ctx context.Context, db *sql.DB, m Migration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
		return fmt.Errorf("migration %04d_%s: %w", m.Version, m.Name, err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
		m.Version, m.Name, time.Now().UnixMilli()); err != nil {
		return fmt.Errorf("record migration %04d: %w", m.Version, err)
	}
	return tx.Commit()
}

func backup(ctx context.Context, db *sql.DB, dir string, version int) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	// SQLite's own copy of its file; on PostgreSQL a copy written by the server, table by table (ADR 0040).
	name := fmt.Sprintf("db-v%04d-%s%s", version, time.Now().UTC().Format("20060102T150405.000Z"), dbcopy.Ext(db))
	path := filepath.Join(dir, name)
	if err := dbcopy.Save(ctx, db, path); err != nil {
		return "", err
	}
	return path, nil
}

// ownBackup is a name that backup gives. Another file here is somebody's, and stays.
var ownBackup = regexp.MustCompile(`^db-v\d{4,}-\d{8}T\d{6}\.\d{3}Z(\.sqlite|\.keptdump\.gz)$`)

// pruneBackups deletes the oldest pre-migration backups beyond keep.
// Names sort chronologically because they embed a UTC timestamp. The one just made stays whatever its name says: a small
// computer without a clock of its own can start years back, and what is made then looks like the oldest.
func pruneBackups(dir string, keep int, made string) {
	matches, err := filepath.Glob(filepath.Join(dir, "db-v*-*"))
	matches = slices.DeleteFunc(matches, func(p string) bool { return !ownBackup.MatchString(filepath.Base(p)) })
	if err != nil || len(matches) <= keep {
		return
	}
	sort.Slice(matches, func(i, j int) bool {
		return filepath.Base(matches[i])[len("db-v0000-"):] < filepath.Base(matches[j])[len("db-v0000-"):]
	})
	for _, p := range matches[:len(matches)-keep] {
		if p != made {
			os.Remove(p)
		}
	}
}
