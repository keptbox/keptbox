package migrate_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

func openDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(context.Background(), filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, dir
}

func fakeMigrations(n int) fstest.MapFS {
	fsys := fstest.MapFS{}
	for i := 1; i <= n; i++ {
		fsys[fmt.Sprintf("%04d_step.sql", i)] = &fstest.MapFile{Data: []byte(fmt.Sprintf("CREATE TABLE t%d (id INTEGER);", i))}
	}
	return fsys
}

func TestEmbeddedMigrationsApplyCleanly(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()

	res, err := migrate.Run(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	if res.From != 0 || res.Applied == 0 || res.To != res.Applied {
		t.Fatalf("unexpected result %+v", res)
	}
	if res.Backup != "" {
		t.Fatalf("fresh database must not be backed up, got %q", res.Backup)
	}

	// Running again is a no-op.
	res2, err := migrate.Run(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups"))
	if err != nil || res2.Applied != 0 || res2.To != res.To {
		t.Fatalf("second run: %+v, %v", res2, err)
	}
}

func TestSchemaConstraints(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) error {
		_, err := d.ExecContext(ctx, q, args...)
		return err
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(exec(`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u1', 'a', 'a@example.com', 'A', 0, 0)`))
	must(exec(`INSERT INTO nodes (id, owner_id, parent_id, name, kind, mtime, created_at) VALUES ('root', 'u1', NULL, '', 'dir', 0, 0)`))
	must(exec(`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('n1', 'u1', 'root', 'Report.pdf', 'report.pdf', 'file', 0, 0)`))

	if exec(`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u2', 'b', 'A@EXAMPLE.COM', 'B', 0, 0)`) == nil {
		t.Error("emails must be unique case-insensitively")
	}
	if exec(`INSERT INTO nodes (id, owner_id, parent_id, name, kind, mtime, created_at) VALUES ('root2', 'u1', NULL, '', 'dir', 0, 0)`) == nil {
		t.Error("a user must have only one root")
	}
	if exec(`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('n2', 'u1', 'root', 'report.PDF', 'report.pdf', 'file', 0, 0)`) == nil {
		t.Error("names must be unique per folder case-insensitively")
	}
	if exec(`INSERT INTO nodes (id, owner_id, parent_id, name, kind, mtime, created_at) VALUES ('n3', 'u1', 'missing', 'x', 'file', 0, 0)`) == nil {
		t.Error("foreign keys must be enforced")
	}
	// A trashed node frees its name.
	must(exec(`UPDATE nodes SET trashed_at = 1 WHERE id = 'n1'`))
	must(exec(`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('n4', 'u1', 'root', 'Report.pdf', 'report.pdf', 'file', 0, 0)`))
}

func TestUpgradeTakesBackupAndAppliesPending(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()
	backups := filepath.Join(dir, "backups")

	if _, err := migrate.Run(ctx, d, fakeMigrations(2), backups); err != nil {
		t.Fatal(err)
	}
	res, err := migrate.Run(ctx, d, fakeMigrations(5), backups)
	if err != nil {
		t.Fatal(err)
	}
	if res.From != 2 || res.To != 5 || res.Applied != 3 {
		t.Fatalf("unexpected result %+v", res)
	}
	if res.Backup == "" {
		t.Fatal("upgrade of an existing database must take a backup")
	}
	// The backup is a usable database at the old version.
	b, err := db.Open(ctx, res.Backup)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if v, err := migrate.CurrentVersion(ctx, b); err != nil || v != 2 {
		t.Fatalf("backup version = %d, %v; want 2", v, err)
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()
	if _, err := migrate.Run(ctx, d, fakeMigrations(3), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	_, err := migrate.Run(ctx, d, fakeMigrations(2), filepath.Join(dir, "backups"))
	if !errors.Is(err, migrate.ErrSchemaNewer) {
		t.Fatalf("downgrade: got %v, want ErrSchemaNewer", err)
	}
}

func TestFailedMigrationIsRolledBack(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()
	backups := filepath.Join(dir, "backups")
	fsys := fakeMigrations(1)
	if _, err := migrate.Run(ctx, d, fsys, backups); err != nil {
		t.Fatal(err)
	}
	fsys["0002_broken.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE ok_part (id INTEGER); THIS IS NOT SQL;")}

	res, err := migrate.Run(ctx, d, fsys, backups)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), res.Backup) || res.Backup == "" {
		t.Fatalf("error should point to the backup: %v", err)
	}
	if v, _ := migrate.CurrentVersion(ctx, d); v != 1 {
		t.Fatalf("version after failed migration = %d, want 1", v)
	}
	var n int
	d.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name = 'ok_part'`).Scan(&n)
	if n != 0 {
		t.Fatal("partial migration was not rolled back")
	}
}

func TestLoadRejectsGapsAndBadNames(t *testing.T) {
	cases := map[string]fstest.MapFS{
		"gap":      {"0001_a.sql": {Data: []byte("")}, "0003_c.sql": {Data: []byte("")}},
		"bad name": {"1_a.sql": {Data: []byte("")}},
		"dup":      {"0001_a.sql": {Data: []byte("")}, "0001_b.sql": {Data: []byte("")}},
	}
	for name, fsys := range cases {
		if _, err := migrate.Load(fsys); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestBackupsArePruned(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()
	backups := filepath.Join(dir, "backups")
	for n := 1; n <= migrate.KeepBackups+3; n++ {
		if _, err := migrate.Run(ctx, d, fakeMigrations(n), backups); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(backups)
	if len(entries) != migrate.KeepBackups {
		t.Fatalf("kept %d backups, want %d", len(entries), migrate.KeepBackups)
	}
}

// The copy an upgrade was just made from is the one to go back to: it stays, though those before it are dated later.
func TestTheBackupJustMadeIsNotPruned(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()
	backups := filepath.Join(dir, "backups")
	if _, err := migrate.Run(ctx, d, fakeMigrations(2), backups); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(backups, 0o750); err != nil {
		t.Fatal(err)
	}
	for i := range migrate.KeepBackups + 1 {
		if err := os.WriteFile(filepath.Join(backups, fmt.Sprintf("db-v0002-209901%02dT000000.000Z.sqlite", i+1)), []byte("x"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	res, err := migrate.Run(ctx, d, fakeMigrations(5), backups)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(res.Backup); err != nil {
		t.Fatalf("the backup just made: %v", err)
	}
	if left, _ := os.ReadDir(backups); len(left) != migrate.KeepBackups+1 {
		t.Fatalf("%d files", len(left))
	}
}

// 0027 gives videos already read the day On this day goes by, and leaves photos and the rest alone.
func TestVideosGetTheirDay(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()
	upTo := func(last string) fstest.MapFS {
		fsys := fstest.MapFS{}
		entries, err := fs.ReadDir(migrate.Embedded(), ".")
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() <= last {
				data, _ := fs.ReadFile(migrate.Embedded(), e.Name())
				fsys[e.Name()] = &fstest.MapFile{Data: data}
			}
		}
		return fsys
	}
	if _, err := migrate.Run(ctx, d, upTo("0026_~"), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u1', 'a', 'a@example.com', 'A', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, kind, mtime, created_at) VALUES ('root', 'u1', NULL, '', 'dir', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('v', 'u1', 'root', 'clip.mp4', 'clip.mp4', 'file', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('p', 'u1', 'root', 'a.jpg', 'a.jpg', 'file', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('n', 'u1', 'root', 'b.jpg', 'b.jpg', 'file', 0, 0)`,
		// 2023-12-31 23:30 UTC: the day is the file's, in UTC.
		`INSERT INTO photo_facts (node_id, rev, taken_at, taken_day, duration_ms) VALUES ('v', 1, 1704065400000, NULL, 5000)`,
		`INSERT INTO photo_facts (node_id, rev, taken_at, taken_day) VALUES ('p', 1, 1704065400000, 1231)`,
		`INSERT INTO photo_facts (node_id, rev, taken_at, taken_day) VALUES ('n', 1, NULL, NULL)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	day := func(id string) sql.NullInt64 {
		var v sql.NullInt64
		if err := d.QueryRowContext(ctx, `SELECT taken_day FROM photo_facts WHERE node_id = ?`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := day("v"); !v.Valid || v.Int64 != 1231 {
		t.Fatalf("video: %+v", v)
	}
	if v := day("p"); v.Int64 != 1231 {
		t.Fatalf("photo: %+v", v)
	}
	if v := day("n"); v.Valid {
		t.Fatalf("a file with no date got a day: %+v", v)
	}
}

// PDFs read with no text are read again (0039); those with text, and other files, are left alone.
func TestPDFsAreReadAgain(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()
	upTo := fstest.MapFS{}
	entries, err := fs.ReadDir(migrate.Embedded(), ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < "0039" {
			data, _ := fs.ReadFile(migrate.Embedded(), e.Name())
			upTo[e.Name()] = &fstest.MapFile{Data: data}
		}
	}
	if _, err := migrate.Run(ctx, d, upTo, filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u1', 'a', 'a@example.com', 'A', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, kind, mtime, created_at) VALUES ('root', 'u1', NULL, '', 'dir', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('empty', 'u1', 'root', 'Lease.PDF', 'lease.pdf', 'file', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('read', 'u1', 'root', 'b.pdf', 'b.pdf', 'file', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('photo', 'u1', 'root', 'c.jpg', 'c.jpg', 'file', 0, 0)`,
		`INSERT INTO content_fts (rowid, body) VALUES (7, 'the words of b')`,
		`INSERT INTO content_index (node_id, rev, doc) VALUES ('empty', 1, NULL), ('read', 1, 7), ('photo', 1, NULL)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	var left []string
	rows, err := d.QueryContext(ctx, `SELECT node_id FROM content_index ORDER BY node_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		rows.Scan(&id)
		left = append(left, id)
	}
	if strings.Join(left, ",") != "photo,read" {
		t.Fatalf("left: %v", left)
	}
}

// How long songs play came with 0057: those read before are read once more, nothing else is, and what was known stays.
func TestSongsAreReadAgainForTheirLength(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()
	if _, err := migrate.RunTo(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups"), 56); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u1', 'a', 'a@example.com', 'A', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, kind, mtime, created_at) VALUES ('root', 'u1', NULL, '', 'dir', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at, rev, facts_rev) VALUES ('song', 'u1', 'root', 'a.mp3', 'a.mp3', 'file', 0, 0, 4, 4)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at, rev, facts_rev) VALUES ('photo', 'u1', 'root', 'c.jpg', 'c.jpg', 'file', 0, 0, 4, 4)`,
		`INSERT INTO songs (node_id, rev, title) VALUES ('song', 4, 'Liman')`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	var waiting, title string
	if err := d.QueryRowContext(ctx, `SELECT group_concat(id) FROM nodes WHERE kind = 'file' AND facts_rev <> rev`).Scan(&waiting); err != nil || waiting != "song" {
		t.Fatalf("waiting: %q, %v", waiting, err)
	}
	if err := d.QueryRowContext(ctx, `SELECT s.title FROM songs s JOIN nodes n ON n.id = s.node_id WHERE s.rev = n.rev AND s.duration_ms = 0`).Scan(&title); err != nil || title != "Liman" {
		t.Fatalf("%q, %v", title, err)
	}
}

// Up to 0.10.3 a song's number was lost when a zero stood behind it: those without one are read once more, no others.
func TestSongsWithoutANumberAreReadAgain(t *testing.T) {
	d, dir := openDB(t)
	ctx := context.Background()
	if _, err := migrate.RunTo(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups"), 61); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u1', 'a', 'a@example.com', 'A', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, kind, mtime, created_at) VALUES ('root', 'u1', NULL, '', 'dir', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at, rev, facts_rev) VALUES ('none', 'u1', 'root', 'a.mp3', 'a.mp3', 'file', 0, 0, 4, 4), ('disc', 'u1', 'root', 'b.mp3', 'b.mp3', 'file', 0, 0, 4, 4), ('both', 'u1', 'root', 'd.mp3', 'd.mp3', 'file', 0, 0, 4, 4), ('photo', 'u1', 'root', 'c.jpg', 'c.jpg', 'file', 0, 0, 4, 4)`,
		`INSERT INTO songs (node_id, rev, title, track, disc) VALUES ('none', 4, 'Liman', 0, 0), ('disc', 4, 'Kum', 3, 0), ('both', 4, 'Su', 3, 1)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	var waiting string
	if err := d.QueryRowContext(ctx, `SELECT group_concat(id) FROM (SELECT id FROM nodes WHERE kind = 'file' AND facts_rev <> rev ORDER BY id)`).Scan(&waiting); err != nil || waiting != "disc,none" {
		t.Fatalf("waiting: %q, %v", waiting, err)
	}
}

// typesByName has files of a server whose system knew no types take the step to 0069, and says what they are then.
func typesByName(t *testing.T, d *sql.DB, all fs.FS, backups string) {
	t.Helper()
	ctx := context.Background()
	if _, err := migrate.RunTo(ctx, d, all, backups, 68); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u1', 'a', 'a@example.com', 'A', 0, 0)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, kind, mtime, created_at) VALUES ('root', 'u1', NULL, '', 'dir', 0, 0), ('dir', 'u1', 'root', 'my.heic', 'dir', 0, 0)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	none, bytes := any(nil), any("application/octet-stream")
	for _, c := range []struct {
		name string
		mime any
	}{{"a.heic", bytes}, {"My. Photo.HEIC", none}, {"b.cr3", none}, {"c.mov", bytes}, {"d.jpg", "image/jpeg"}, {"e.bin", bytes}, {"heic", bytes}, {"f.heic", "text/plain"}, {"g.", none}, {".cr3", bytes}, {"h.heic.txt", none}} {
		if _, err := d.ExecContext(ctx, `INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mime, mtime, created_at) VALUES (?, 'u1', 'root', ?, ?, 'file', ?, 0, 0)`, c.name, c.name, c.name, c.mime); err != nil {
			t.Fatal(c.name, err)
		}
	}
	if _, err := migrate.Run(ctx, d, all, backups); err != nil {
		t.Fatal(err)
	}
	rows, err := d.QueryContext(ctx, `SELECT name, COALESCE(mime, '-'), COALESCE(category, '-') FROM nodes WHERE parent_id = 'root'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var name, mime, category string
		if err := rows.Scan(&name, &mime, &category); err != nil {
			t.Fatal(err)
		}
		got[name] = mime + " " + category
	}
	if want := map[string]string{"a.heic": "image/heif images", "My. Photo.HEIC": "image/heif images", "b.cr3": "image/x-canon-cr3 images", "c.mov": "video/quicktime videos", "d.jpg": "image/jpeg images",
		"e.bin": "application/octet-stream other", "heic": "application/octet-stream other", "f.heic": "text/plain images", "g.": "- other", ".cr3": "image/x-canon-cr3 images", "h.heic.txt": "- documents", "my.heic": "- -"}; !maps.Equal(got, want) {
		t.Fatalf("%v\nnot %v", got, want)
	}
}

func TestFilesWithoutATypeGetTheirOwn(t *testing.T) {
	d, dir := openDB(t)
	typesByName(t, d, migrate.Embedded(), filepath.Join(dir, "backups"))
}

// Files in the folder of the copies that KeptBox did not name are somebody's: they stay, whatever they are called.
func TestOnlyOwnCopiesAreRemoved(t *testing.T) {
	ctx := context.Background()
	d, dir := openDB(t)
	backups := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backups, 0o750); err != nil {
		t.Fatal(err)
	}
	mine := []string{"db-v1-x", "db-v2-", "db-v0001-before the trip.sqlite",
		"db-v0001-20200101T000000.000Z.sqlite.mine", "db-v0001-20200101T000000.000Z-notes.txt", "db-v0001-20200101T000000.000Z before the trip.sqlite"}
	for i := range migrate.KeepBackups + 1 {
		mine = append(mine, fmt.Sprintf("db-v%d-y", i))
	}
	for _, name := range mine {
		if err := os.WriteFile(filepath.Join(backups, name), []byte("x"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	for n := 1; n <= migrate.KeepBackups+3; n++ {
		if _, err := migrate.Run(ctx, d, fakeMigrations(n), backups); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range mine {
		if _, err := os.Stat(filepath.Join(backups, name)); err != nil {
			t.Error(err)
		}
	}
	all, _ := os.ReadDir(backups)
	if n := len(all) - len(mine); n != migrate.KeepBackups {
		t.Errorf("%d copies are kept", n)
	}
}
