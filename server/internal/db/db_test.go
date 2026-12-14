package db_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

func migrated(t *testing.T) *sql.DB {
	t.Helper()
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := migrate.Run(context.Background(), d, migrate.Embedded(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	return d
}

// Damage in a table that holds what is not anywhere else stops the start, as before.
func TestDamageElsewhereIsStillDamage(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "db.sqlite")
	d, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for i := range 300 {
		d.Exec(`INSERT INTO server_settings (key, value) VALUES (?, ?)`, fmt.Sprintf("k%04d", i), fmt.Sprintf("a value long enough to fill pages %04d", i))
	}
	var root, size int
	d.QueryRow(`SELECT rootpage FROM sqlite_master WHERE name = 'sqlite_autoindex_server_settings_1'`).Scan(&root)
	d.QueryRow(`PRAGMA page_size`).Scan(&size)
	d.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	d.Close()
	// Garbage in the middle of the index's first page: the table and its index disagree.
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteAt(bytes.Repeat([]byte{0xA5}, 64), int64((root-1)*size+size/2))
	f.Close()
	d, err = db.Open(ctx, path)
	if err != nil {
		if db.IsDamage(err) {
			return // refused at once: damage all the same
		}
		t.Fatal(err)
	}
	defer d.Close()
	got := db.Check(ctx, d)
	if !errors.Is(got, db.ErrDamaged) || errors.Is(got, db.ErrSearchIndexDamaged) {
		t.Fatalf("seen as %v", got)
	}
}

// Damage in the search index alone does not stop the server (K1718): it is told apart from other damage
// and made again, empty, with every file to be read again. Damage elsewhere is still damage.
func TestADamagedSearchIndexIsMadeAgain(t *testing.T) {
	for name, damage := range map[string]string{
		// What the owner's server said: the index and the text it was made from disagree.
		"checksum mismatch": `UPDATE content_fts_content SET c0 = 'something else entirely' WHERE id = 3`,
		"a broken block":    `UPDATE content_fts_data SET block = substr(block, 1, length(block) - 3) || X'010203' WHERE id = (SELECT max(id) FROM content_fts_data)`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			d := migrated(t)
			for i := range 30 {
				if _, err := d.Exec(`INSERT INTO content_fts (body) VALUES (?)`, fmt.Sprintf("the quick brown fox %d jumps", i)); err != nil {
					t.Fatal(err)
				}
			}
			d.Exec(`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u1', 'ada', 'a@example.com', '', 1, 1)`)
			d.Exec(`INSERT INTO nodes (id, owner_id, name, name_key, kind, mtime, created_at) VALUES ('n0', 'u1', '', '', 'dir', 1, 1)`)
			d.Exec(`INSERT INTO content_index (node_id, rev, doc) VALUES ('n0', 1, 1)`)
			if err := db.Check(ctx, d); err != nil {
				t.Fatalf("before: %v", err)
			}
			if _, err := d.Exec(damage); err != nil {
				t.Fatal(err)
			}
			err := db.Check(ctx, d)
			if !errors.Is(err, db.ErrSearchIndexDamaged) || errors.Is(err, db.ErrDamaged) {
				t.Fatalf("seen as %v", err)
			}
			if err := db.RebuildSearchIndex(ctx, d); err != nil {
				t.Fatal(err)
			}
			if err := db.Check(ctx, d); err != nil {
				t.Fatalf("after: %v", err)
			}
			var docs, read, users int
			d.QueryRow(`SELECT count(*) FROM content_fts`).Scan(&docs)
			d.QueryRow(`SELECT count(*) FROM content_index`).Scan(&read)
			d.QueryRow(`SELECT count(*) FROM users`).Scan(&users)
			if docs != 0 || read != 0 || users != 1 {
				t.Fatalf("index %d, read %d, users %d", docs, read, users)
			}
			// It works as before: words go in, and a file that goes takes its words out and has the index
			// written anew (Drive.ForgetWords).
			for _, q := range []string{`UPDATE content_fts_due SET due = 0`, `INSERT INTO content_fts (rowid, body) VALUES (41, 'again')`,
				`INSERT INTO content_index (node_id, rev, doc) SELECT id, 1, 41 FROM nodes LIMIT 1`, `DELETE FROM content_index`} {
				if _, err := d.Exec(q); err != nil {
					t.Fatal(q, err)
				}
			}
			var found, due int
			d.QueryRow(`SELECT count(*) FROM content_fts WHERE content_fts MATCH 'again'`).Scan(&found)
			d.QueryRow(`SELECT due FROM content_fts_due`).Scan(&due)
			if found != 0 || due != 1 {
				t.Fatalf("a deleted text: found %d times, %d to forget", found, due)
			}
		})
	}
}
