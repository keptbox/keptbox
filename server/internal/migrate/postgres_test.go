package migrate_test

import (
	"context"
	"database/sql"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// PostgreSQL's schema is SQLite's (ADR 0040): the same tables with the same columns, each NOT NULL or
// not alike, the same indexes; search's tables are each database's own.
func TestPostgresSchemaIsSQLites(t *testing.T) {
	ctx := context.Background()
	pg := dbtest.Postgres(t)
	res, err := migrate.Run(ctx, pg, migrate.Embedded(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	lite, err := db.Open(ctx, filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer lite.Close()
	want, err := migrate.Run(ctx, lite, migrate.Embedded(), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	if res.To != want.To {
		t.Fatalf("PostgreSQL is at %d, SQLite at %d: a migration is missing in one of them", res.To, want.To)
	}

	own := func(table string) bool { return strings.HasPrefix(table, "content_fts") || table == "sqlite_sequence" }
	columns := func(rows *sql.Rows, err error) map[string][]string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string][]string{}
		for rows.Next() {
			var table, column string
			var notNull bool
			if err := rows.Scan(&table, &column, &notNull); err != nil {
				t.Fatal(err)
			}
			if own(table) {
				continue
			}
			mark := ""
			if notNull {
				mark = " not null"
			}
			out[table] = append(out[table], column+mark)
		}
		for _, c := range out {
			sort.Strings(c)
		}
		return out
	}
	gotCols := columns(pg.QueryContext(ctx, `SELECT table_name, column_name, is_nullable = 'NO' FROM information_schema.columns WHERE table_schema = 'public'`))
	wantCols := columns(lite.QueryContext(ctx, `SELECT m.name, p.name, p."notnull" OR p.pk > 0 AND p.type = 'INTEGER' AND m.name <> 'schema_migrations'
		FROM sqlite_master m JOIN pragma_table_xinfo(m.name) p WHERE m.type = 'table'`))
	// SQLite's INTEGER PRIMARY KEY may be written without NOT NULL and is one anyway; so is any primary
	// key on PostgreSQL.
	for table, cols := range wantCols {
		for i, c := range cols {
			if !strings.HasSuffix(c, " not null") && contains(gotCols[table], c+" not null") && primaryKey(t, lite, table, c) {
				cols[i] = c + " not null"
			}
		}
		sort.Strings(cols)
	}
	if !reflect.DeepEqual(gotCols, wantCols) {
		for table := range wantCols {
			if !reflect.DeepEqual(gotCols[table], wantCols[table]) {
				t.Errorf("%s:\n postgres %v\n sqlite   %v", table, gotCols[table], wantCols[table])
			}
		}
		for table := range gotCols {
			if _, ok := wantCols[table]; !ok {
				t.Errorf("%s only on PostgreSQL", table)
			}
		}
	}

	names := func(rows *sql.Rows, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var n string
			rows.Scan(&n)
			if !own(n) {
				out = append(out, n)
			}
		}
		sort.Strings(out)
		return out
	}
	gotIdx := names(pg.QueryContext(ctx, `SELECT indexname FROM pg_indexes WHERE schemaname = 'public' AND indexname NOT LIKE '%_pkey' AND indexname NOT LIKE '%_key' AND indexname <> 'users_email'`))
	wantIdx := names(lite.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'index' AND sql IS NOT NULL`))
	if !reflect.DeepEqual(gotIdx, wantIdx) {
		t.Errorf("indexes:\n postgres %v\n sqlite   %v", gotIdx, wantIdx)
	}

	// SQLite's group_concat, under its name (the queries use it).
	var joined string
	if err := pg.QueryRowContext(ctx, `SELECT group_concat(x, ',') FROM (SELECT x FROM (VALUES ('a'), (NULL), ('b')) v(x) ORDER BY x) s`).Scan(&joined); err != nil || joined != "a,b" {
		t.Fatalf("group_concat: %q %v", joined, err)
	}

	// Run again: nothing to do.
	again, err := migrate.Run(ctx, pg, migrate.Embedded(), t.TempDir())
	if err != nil || again.Applied != 0 {
		t.Fatalf("again: %+v %v", again, err)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func primaryKey(t *testing.T, d *sql.DB, table, column string) bool {
	var pk int
	d.QueryRow(`SELECT pk FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&pk)
	return pk > 0
}

// Upgrading a PostgreSQL database writes its copy first, as SQLite's (ADR 0040): a dump that goes back
// into an empty database at the old version. RunTo makes a database at an older version.
func TestAPostgresUpgradeIsBackedUpFirst(t *testing.T) {
	ctx := context.Background()
	baseline, err := fs.ReadFile(migrate.EmbeddedPostgres(), "0036_baseline.sql")
	if err != nil {
		t.Fatal(err)
	}
	set := fstest.MapFS{
		"0036_baseline.sql":      {Data: baseline},
		"0037_something_new.sql": {Data: []byte(`ALTER TABLE server_settings ADD COLUMN note TEXT;`)},
	}
	pg := dbtest.Postgres(t)
	backups := t.TempDir()
	if res, err := migrate.RunTo(ctx, pg, set, backups, 36); err != nil || res.To != 36 {
		t.Fatalf("to 36: %+v %v", res, err)
	}
	if _, err := pg.Exec(`INSERT INTO server_settings (key, value) VALUES ('kept', 'before the upgrade')`); err != nil {
		t.Fatal(err)
	}
	res, err := migrate.Run(ctx, pg, set, backups)
	if err != nil || res.To != 37 || !strings.HasSuffix(res.Backup, ".keptdump.gz") {
		t.Fatalf("upgrade: %+v %v", res, err)
	}
	// The copy goes into an empty database made at 36.
	other := dbtest.Postgres(t)
	if _, err := migrate.RunTo(ctx, other, set, t.TempDir(), 36); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(res.Backup)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := dbcopy.Load(ctx, other, 36, f); err != nil {
		t.Fatal(err)
	}
	var value string
	if err := other.QueryRow(`SELECT value FROM server_settings WHERE key = 'kept'`).Scan(&value); err != nil || value != "before the upgrade" {
		t.Fatalf("from the copy: %q %v", value, err)
	}
	if _, err := migrate.RunTo(ctx, other, set, t.TempDir(), 38); err == nil {
		t.Fatal("a version this build does not know")
	}
}

func TestFilesWithoutATypeGetTheirOwnOnPostgres(t *testing.T) {
	typesByName(t, dbtest.Postgres(t), migrate.Embedded(), t.TempDir())
}
