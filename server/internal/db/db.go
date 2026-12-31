// Package db opens the metadata database. SQLite is the default and needs no
// separate service; the pure-Go driver keeps the server a single static binary.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// Open opens (creating if needed) the SQLite database at path with settings
// suited to a server: WAL for concurrent readers where the disk can do it, a busy
// timeout instead of immediate "database is locked" errors, and enforced foreign keys.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	return open(ctx, path, "rwc")
}

// OpenThere is Open for a database that is there: it makes no new one.
func OpenThere(ctx context.Context, path string) (*sql.DB, error) { return open(ctx, path, "rw") }

func open(ctx context.Context, path, mode string) (*sql.DB, error) {
	q := url.Values{"mode": {mode}}
	for _, p := range []string{
		"journal_mode(" + journalFor(filepath.Dir(path)) + ")",
		"busy_timeout(10000)",
		"foreign_keys(1)",
		"synchronous(NORMAL)", // who is told that something is done waits for the disk (Settle), the background does not
		"secure_delete(1)",    // what is deleted is overwritten, not just marked as free space
		// 16 MB of it in memory for each connection, 2 MB otherwise: on a slow disk each page read again is a wait.
		"cache_size(-16384)",
	} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate") // take the write lock at BEGIN, avoiding upgrade deadlocks

	ownOnly(path, mode == "rwc")
	d := sql.OpenDB(connector{ready{sqlite, &settler{path: path}}, "file:" + path + "?" + q.Encode()})
	d.SetConnMaxIdleTime(5 * time.Minute)
	// A screen of pictures is dozens of requests at once. Two connections were kept, and each of the others
	// opened the database anew and read its schema, for one question (ADR 0052).
	d.SetMaxIdleConns(8)

	// After a power cut everything that was not in the database's own file yet is read first, and a hard disk may have to wake up for it. Whoever gave
	// up after a few seconds would begin with that anew at each start.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := d.PingContext(pingCtx); err != nil {
		d.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return d, nil
}

// ownOnly has the database there with nothing for others on the machine: it holds the keys of two-factor sign-in, of links and of
// backups, and SQLite makes its files readable to everybody. The -wal and -shm get the rights of the file itself.
func ownOnly(path string, create bool) {
	if create {
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640); err == nil {
			f.Close()
			return
		}
	}
	if real, err := filepath.EvalSymlinks(path); err == nil { // a link to where it is, and SQLite puts the other two beside it there
		path = real
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} { // made by an earlier version
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o007 != 0 {
			os.Chmod(p, fi.Mode().Perm()&^0o007) // not where the disk knows no rights
		}
	}
}

// ErrReadOnly: the database can be read and not written.
var ErrReadOnly = errors.New("the database cannot be written")

// CheckWritable says ErrReadOnly when nothing can be written into d. Any other trouble, a full disk among them, is not its to say.
func CheckWritable(ctx context.Context, d *sql.DB) error {
	if DialectOf(d) != SQLite {
		return nil
	}
	tx, err := d.BeginTx(ctx, nil)
	if err == nil {
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, `UPDATE server_settings SET value = value WHERE key = 'database_id'`)
	}
	if err != nil && strings.Contains(err.Error(), "readonly database") {
		return fmt.Errorf("%w: %w", ErrReadOnly, err)
	}
	return nil
}

// BackupTo writes a consistent copy of the database to path (which must not
// exist), without stopping writers for long.
func BackupTo(ctx context.Context, d *sql.DB, path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640) // SQLite writes into an empty one, and its own would be everybody's to read
	if err != nil {
		return fmt.Errorf("back up database: %w", err)
	}
	f.Close()
	quoted := strings.ReplaceAll(path, "'", "''")
	if _, err := d.ExecContext(ctx, `VACUUM INTO '`+quoted+`'`); err != nil {
		os.Remove(path)
		return fmt.Errorf("back up database: %w", err)
	}
	return nil
}

// walWorks is a variable so tests can have a disk without it.
var walWorks = probeWAL

var journals sync.Map // folder -> journal mode, asked once per folder

// journalFor tries WAL on the disk itself. WAL needs shared memory, which some file systems refuse,
// and on those SQLite may say yes and fail at the first write. So one real write decides, instead
// of a list of file systems that would be out of date.
func journalFor(dir string) string {
	if mode, ok := journals.Load(dir); ok {
		return mode.(string)
	}
	mode := "TRUNCATE"
	if walWorks(dir) {
		mode = "WAL"
	}
	journals.Store(dir, mode)
	return mode
}

func probeWAL(dir string) bool {
	p := filepath.Join(dir, fmt.Sprintf(".wal-probe-%d", os.Getpid()))
	defer func() {
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			os.Remove(p + suffix)
		}
	}()
	d, err := sql.Open("sqlite", "file:"+p+"?_pragma=journal_mode(WAL)")
	if err != nil {
		return false
	}
	defer d.Close()
	var mode string
	if err := d.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || !strings.EqualFold(mode, "wal") {
		return false
	}
	if _, err := d.Exec(`CREATE TABLE t (n INTEGER); INSERT INTO t VALUES (1)`); err != nil {
		return false
	}
	var n int
	return d.QueryRow(`SELECT n FROM t`).Scan(&n) == nil && n == 1
}

// JournalMode says how the database keeps its journal.
func JournalMode(ctx context.Context, d *sql.DB) (string, error) {
	var mode string
	err := d.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode)
	return strings.ToLower(mode), err
}

// ErrDamaged means the database cannot be trusted, usually after a power cut on a disk or card.
var ErrDamaged = errors.New("database damaged")

// ErrSearchIndexDamaged means only the index for search inside files is damaged (K1718): it holds
// nothing that is not in the files, so it is made again rather than the server refusing to start.
var ErrSearchIndexDamaged = errors.New("search index damaged")

// Check looks for damage. Starting on a damaged database could make it worse. Damage only in the search
// index is ErrSearchIndexDamaged: RebuildSearchIndex mends it.
func Check(ctx context.Context, d *sql.DB) error {
	rows, err := d.QueryContext(ctx, `PRAGMA quick_check(100)`)
	if err != nil {
		if IsDamage(err) {
			return fmt.Errorf("%w: %v", ErrDamaged, err)
		}
		return err
	}
	var problems []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			rows.Close()
			return err
		}
		if line != "ok" {
			problems = append(problems, line)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		if IsDamage(err) {
			return fmt.Errorf("%w: %v", ErrDamaged, err)
		}
		return err
	}
	if len(problems) == 0 {
		return ownTriggers(ctx, d)
	}
	for _, p := range problems {
		if !strings.Contains(p, "content_fts") {
			return fmt.Errorf("%w: %s", ErrDamaged, strings.Join(problems, "; "))
		}
	}
	if err := ownTriggers(ctx, d); err != nil { // before anything is written, and making the index again writes
		return err
	}
	return fmt.Errorf("%w: %s", ErrSearchIndexDamaged, strings.Join(problems, "; "))
}

// ErrTrigger means the database would do something by itself that is not KeptBox's doing.
var ErrTrigger = errors.New("the database has a trigger that is not KeptBox's")

// ownTrigger is the only one KeptBox makes (migrations 0008 and 0041), in both its forms.
var ownTrigger = []string{
	`CREATE TRIGGER content_index_gone AFTER DELETE ON content_index WHEN OLD.doc IS NOT NULL BEGIN DELETE FROM content_fts WHERE rowid = OLD.doc; END`,
	`CREATE TRIGGER content_index_gone AFTER DELETE ON content_index WHEN OLD.doc IS NOT NULL BEGIN DELETE FROM content_fts WHERE rowid = OLD.doc; UPDATE content_fts_due SET due = due + 1; END`,
}

// ownTriggers looks for triggers of others. A database that somebody else made and that was put in place as a backup could hold one that
// makes an administrator of whom it likes at the first write, long after its accounts were looked at.
func ownTriggers(ctx context.Context, d *sql.DB) error {
	rows, err := d.QueryContext(ctx, `SELECT name, tbl_name, sql FROM sqlite_master WHERE type = 'trigger'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name, table, text string
		if err := rows.Scan(&name, &table, &text); err != nil {
			return err
		}
		if !slices.Contains(ownTrigger, strings.Join(strings.Fields(text), " ")) {
			return fmt.Errorf("%w: %q on the table %q. If you made it yourself, remove it (DROP TRIGGER) and start again. If not, do not use this database: somebody else changed it", ErrTrigger, name, table)
		}
	}
	return rows.Err()
}

// RebuildSearchIndex makes the search index again, empty, as migrations 0008 and 0041 made it, and
// forgets which files were read for it, so that every file is read again (K1718). Nothing else changes.
func RebuildSearchIndex(ctx context.Context, d *sql.DB) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DROP TABLE IF EXISTS content_fts`,
		`CREATE VIRTUAL TABLE content_fts USING fts5(body, tokenize = 'unicode61 remove_diacritics 2')`,
		`DELETE FROM content_index`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("rebuild the search index: %w", err)
		}
	}
	return tx.Commit()
}

// IsDamage says whether SQLite refused a file for what is in it.
func IsDamage(err error) bool {
	text := err.Error()
	return strings.Contains(text, "malformed") || strings.Contains(text, "file is not a database")
}

// DailyCopy writes one copy of the database a day into dir and keeps the newest few. The files are
// plain files and survive a damaged database; shares, accounts and versions live only here.
func DailyCopy(ctx context.Context, d *sql.DB, dir string, now time.Time, keep int) error {
	target := filepath.Join(dir, "daily-"+now.UTC().Format("20060102")+".sqlite")
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	tmp := target + ".tmp"
	os.Remove(tmp) // left by a run that was cut off
	if err := BackupTo(ctx, d, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return err
	}
	old, err := filepath.Glob(filepath.Join(dir, "daily-*.sqlite"))
	if err != nil {
		return err
	}
	sort.Strings(old)
	for i := 0; i < len(old)-keep; i++ {
		if old[i] != target { // after days when the clock was ahead, today's looks like the oldest
			os.Remove(old[i])
		}
	}
	return nil
}
