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
	q := url.Values{}
	for _, p := range []string{
		"journal_mode(" + journalFor(filepath.Dir(path)) + ")",
		"busy_timeout(10000)",
		"foreign_keys(1)",
		"synchronous(NORMAL)",
		"secure_delete(1)", // what is deleted is overwritten, not just marked as free space
		// 16 MB of it in memory for each connection, 2 MB otherwise: on a slow disk each page read again is a wait.
		"cache_size(-16384)",
	} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate") // take the write lock at BEGIN, avoiding upgrade deadlocks

	d, err := sql.Open(readyDriver, "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	d.SetConnMaxIdleTime(5 * time.Minute)
	// A screen of pictures is dozens of requests at once. Two connections were kept, and each of the others
	// opened the database anew and read its schema, for one question (ADR 0052).
	d.SetMaxIdleConns(8)

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := d.PingContext(pingCtx); err != nil {
		d.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return d, nil
}

// BackupTo writes a consistent copy of the database to path (which must not
// exist), without stopping writers for long.
func BackupTo(ctx context.Context, d *sql.DB, path string) error {
	quoted := strings.ReplaceAll(path, "'", "''")
	if _, err := d.ExecContext(ctx, `VACUUM INTO '`+quoted+`'`); err != nil {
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
		return nil
	}
	for _, p := range problems {
		if !strings.Contains(p, "content_fts") {
			return fmt.Errorf("%w: %s", ErrDamaged, strings.Join(problems, "; "))
		}
	}
	return fmt.Errorf("%w: %s", ErrSearchIndexDamaged, strings.Join(problems, "; "))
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
		os.Remove(old[i])
	}
	return nil
}
