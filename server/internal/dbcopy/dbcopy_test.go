package dbcopy_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/dbcopy"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

func sqlite(t *testing.T) (*sql.DB, int) {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(context.Background(), filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	res, err := migrate.Run(context.Background(), d, migrate.Embedded(), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	return d, res.To
}

func postgres(t *testing.T) (*sql.DB, int) {
	t.Helper()
	d := dbtest.Postgres(t)
	res, err := migrate.Run(context.Background(), d, migrate.Embedded(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d, res.To
}

// fill puts in rows of every kind of value: text in many scripts, NULLs, bytes, fractions, a folder tree
// written child before parent in time, and numbers from a counter.
func fill(t *testing.T, d *sql.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO users (id, username, email, display_name, password_hash, created_at, updated_at, is_admin) VALUES ('u1', 'ayşe', 'Ayse@Example.com', 'Ayşe Çiçek 🌸', 'h', 1700000000000, 1700000000001, 1)`,
		`INSERT INTO users (id, username, email, display_name, created_at, updated_at) VALUES ('u2', 'bob', 'b@example.com', '', 2, 3)`,
		// The tree, with a folder that is older than its parent.
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('n0', 'u1', NULL, '', '', 'dir', 1, 1)`,
		// "2026" is made first, then "Fotoğraflar", then "2026" is moved into it: the child is the older row.
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('y2', 'u1', 'n0', '2026', '2026', 'dir', 1, 1)`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES ('z1', 'u1', 'n0', 'Fotoğraflar', 'fotoğraflar', 'dir', 1, 1)`,
		`UPDATE nodes SET parent_id = 'z1' WHERE id = 'y2'`,
		`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, size, mime, content_hash, mtime, created_at, trashed_at) VALUES ('a3', 'u1', 'y2', 'yaz "tatili" '' .jpg', 'yaz "tatili" '' .jpg', 'file', 9007199254740993, 'image/jpeg', 'abc', 1795000000000, 1, NULL)`,
		`INSERT INTO people (id, owner_id, name, sum, faces, created_at) VALUES ('p1', 'u1', 'Esra', X'00ff10e2', 3, 5)`,
		`INSERT INTO faces (id, node_id, owner_id, person_id, x, y, w, h, score, embedding) VALUES ('f1', 'a3', 'u1', 'p1', 0.125, 0.3333333333333333, 1e-7, 0.5, 0.99, X'0102')`,
		`INSERT INTO change_log (owner_id, node_id, op, rev, at) VALUES ('u1', 'a3', 'create', 1, 10)`,
		`INSERT INTO change_log (owner_id, node_id, op, rev, at) VALUES ('u1', 'a3', 'update', 2, 11)`,
		`INSERT INTO server_settings (key, value) VALUES ('faces_model', 'arcface')`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// rows is every table's rows, in a form to compare across databases.
func rows(t *testing.T, d *sql.DB) map[string][]string {
	t.Helper()
	tables, err := dbcopy.Tables(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, table := range tables {
		r, err := d.Query(`SELECT * FROM "` + table + `"`)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := r.Columns()
		for r.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			r.Scan(ptrs...)
			parts := make([]string, len(cols))
			for i, v := range vals {
				if b, ok := v.([]byte); ok {
					v = fmt.Sprintf("bytes %x", b)
				}
				parts[i] = fmt.Sprintf("%s=%T:%v", cols[i], v, v)
			}
			out[table] = append(out[table], strings.Join(parts, " "))
		}
		r.Close()
		slicesSort(out[table])
	}
	return out
}

func slicesSort(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func copyInto(t *testing.T, from *sql.DB, version int, to *sql.DB) {
	t.Helper()
	var buf bytes.Buffer
	if err := dbcopy.Dump(context.Background(), from, &buf); err != nil {
		t.Fatal(err)
	}
	if _, err := dbcopy.Load(context.Background(), to, version, &buf); err != nil {
		t.Fatal(err)
	}
}

func TestACopyHoldsEveryRowAsItWas(t *testing.T) {
	a, v := sqlite(t)
	fill(t, a)
	b, _ := sqlite(t)
	copyInto(t, a, v, b)
	if want, got := rows(t, a), rows(t, b); !reflect.DeepEqual(want, got) {
		t.Fatalf("SQLite to SQLite:\nwant %v\n got %v", want, got)
	}
}

// SQLite to PostgreSQL and back: every value comes back as it was, and the copy in PostgreSQL goes on
// numbering where the rows stopped.
func TestFromSQLiteToPostgresAndBack(t *testing.T) {
	a, v := sqlite(t)
	fill(t, a)
	pg, pv := postgres(t)
	if pv != v {
		t.Fatalf("schemas %d and %d", v, pv)
	}
	copyInto(t, a, v, pg)
	if want, got := rows(t, a)["nodes"], rows(t, pg)["nodes"]; !reflect.DeepEqual(want, got) {
		t.Fatalf("nodes on PostgreSQL:\nwant %v\n got %v", want, got)
	}
	var seq int64
	if err := pg.QueryRow(`INSERT INTO change_log (owner_id, node_id, op, rev, at) VALUES ('u1', 'a3', 'update', 3, 12) RETURNING seq`).Scan(&seq); err != nil || seq != 3 {
		t.Fatalf("the next number: %d %v", seq, err)
	}
	if _, err := pg.Exec(`DELETE FROM change_log WHERE seq = 3`); err != nil {
		t.Fatal(err)
	}
	back, _ := sqlite(t)
	copyInto(t, pg, v, back)
	if want, got := rows(t, a), rows(t, back); !reflect.DeepEqual(want, got) {
		t.Fatalf("back on SQLite:\nwant %v\n got %v", want, got)
	}
}

func TestNothingIsLoadedIntoADatabaseInUse(t *testing.T) {
	a, v := sqlite(t)
	fill(t, a)
	var buf bytes.Buffer
	if err := dbcopy.Dump(context.Background(), a, &buf); err != nil {
		t.Fatal(err)
	}
	if _, err := dbcopy.Load(context.Background(), a, v, bytes.NewReader(buf.Bytes())); !errors.Is(err, dbcopy.ErrNotEmpty) {
		t.Fatalf("into itself: %v", err)
	}
	b, _ := sqlite(t)
	if _, err := dbcopy.Load(context.Background(), b, v+1, bytes.NewReader(buf.Bytes())); err == nil {
		t.Fatal("into another schema")
	}
	// Cut off halfway: nothing at all goes in.
	cut := buf.Bytes()[:buf.Len()/2]
	if _, err := dbcopy.Load(context.Background(), b, v, bytes.NewReader(cut)); err == nil {
		t.Fatal("a cut copy was taken")
	}
	var users int
	b.QueryRow(`SELECT count(*) FROM users`).Scan(&users)
	if users != 0 {
		t.Fatal("part of a cut copy stayed")
	}
}

// A copy is a file from somewhere: its names cannot become SQL, its counts must add up.
func TestAForgedCopyIsRefused(t *testing.T) {
	_, v := sqlite(t)
	forge := func(lines ...string) *bytes.Reader {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		fmt.Fprintf(gz, `{"kept_dump":1,"schema":%d,"from":"sqlite"}`+"\n", v)
		for _, l := range lines {
			fmt.Fprintln(gz, l)
		}
		gz.Close()
		return bytes.NewReader(buf.Bytes())
	}
	for name, r := range map[string]*bytes.Reader{
		"a table not in the schema": forge(`{"table":"users\"; DROP TABLE nodes; --","columns":["id"]}`, `["x"]`, `{"end":true,"rows":{}}`),
		"a column not in the table": forge(`{"table":"server_settings","columns":["key","value\") VALUES ('a','b'); DROP TABLE nodes; --"]}`, `["k","v"]`, `{"end":true,"rows":{}}`),
		"counts that do not add up": forge(`{"table":"server_settings","columns":["key","value"]}`, `["k","v"]`, `{"end":true,"rows":{"server_settings":2}}`),
		"a row before its table":    forge(`["k","v"]`, `{"end":true,"rows":{}}`),
		"a row of another width":    forge(`{"table":"server_settings","columns":["key","value"]}`, `["k"]`, `{"end":true,"rows":{}}`),
		"no end":                    forge(`{"table":"server_settings","columns":["key","value"]}`, `["k","v"]`),
		"a value of no kind":        forge(`{"table":"server_settings","columns":["key","value"]}`, `["k",{"x":1}]`, `{"end":true,"rows":{}}`),
	} {
		t.Run(name, func(t *testing.T) {
			d, _ := sqlite(t)
			if _, err := dbcopy.Load(context.Background(), d, v, r); err == nil {
				t.Fatal("taken")
			} else if strings.Contains(err.Error(), "not in the copy") {
				t.Fatalf("refused for something else: %v", err)
			}
			var nodes, settings int
			if err := d.QueryRow(`SELECT count(*) FROM nodes`).Scan(&nodes); err != nil {
				t.Fatalf("the nodes table: %v", err)
			}
			d.QueryRow(`SELECT count(*) FROM server_settings`).Scan(&settings)
			if settings != 0 {
				t.Fatal("part of it stayed")
			}
		})
	}
}

// Numbers of the journal that were given to rows since deleted (an account that is gone) are not given again in the copy: the programs on
// people's computers would take the new entries for ones they know.
func TestNumbersAreNotGivenAgain(t *testing.T) {
	src, version := sqlite(t)
	fill(t, src)
	numbersStay(t, src, version, func() *sql.DB { d, _ := sqlite(t); return d })
}

func TestNumbersAreNotGivenAgainOnPostgres(t *testing.T) {
	on, _ := postgres(t) // skipped without one
	src, version := sqlite(t)
	fill(t, src)
	numbersStay(t, src, version, func() *sql.DB { return on })
	numbersStay(t, on, version, func() *sql.DB { d, _ := sqlite(t); return d })
}

func numbersStay(t *testing.T, src *sql.DB, version int, into func() *sql.DB) {
	t.Helper()
	ctx := context.Background()
	next := func(d *sql.DB, owner string) (n int64) {
		t.Helper()
		if err := d.QueryRow(`INSERT INTO change_log (owner_id, node_id, op, rev, at) VALUES (?, 'a3', 'update', 3, 12) RETURNING seq`, owner).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	var last int64
	for range 20 {
		last = next(src, "u2")
	}
	if _, err := src.Exec(`DELETE FROM change_log WHERE owner_id = 'u2'`); err != nil {
		t.Fatal(err)
	}
	var dump bytes.Buffer
	if err := dbcopy.Dump(ctx, src, &dump); err != nil {
		t.Fatal(err)
	}
	dst := into()
	if _, err := dbcopy.Load(ctx, dst, version, &dump); err != nil {
		t.Fatal(err)
	}
	if n := next(dst, "u1"); n != last+1 {
		t.Errorf("the next number is %d, after %d", n, last)
	}
}

// A copy says how many rows of each table it holds, and has a sum over all of it at the very end. Both are looked at before any of it stays.
func TestADamagedEndIsSeen(t *testing.T) {
	ctx := context.Background()
	d, version := sqlite(t)
	var others []string
	for _, line := range strings.Split(text(t, d), "\n") {
		if strings.HasPrefix(line, `{"table":`) && !strings.HasPrefix(line, `{"table":"server_settings"`) {
			others = append(others, line)
		}
	}
	pack := func(end string) []byte {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		fmt.Fprintf(gz, `{"kept_dump":1,"schema":%d,"from":"sqlite"}`+"\n", version)
		fmt.Fprintln(gz, strings.Join(others, "\n")) // each without a row
		fmt.Fprintln(gz, `{"table":"server_settings","columns":["key","value"]}`)
		fmt.Fprintln(gz, `["k1","v1"]`)
		fmt.Fprintln(gz, end)
		gz.Close()
		return buf.Bytes()
	}
	good := pack(`{"end":true,"rows":{"server_settings":1}}`)
	flipped := bytes.Clone(good)
	flipped[len(flipped)-5] ^= 0xff
	for name, raw := range map[string][]byte{
		"a table that is not counted": pack(`{"end":true,"rows":{}}`),
		"a table that is missing":     pack(`{"end":true,"rows":{"server_settings":1,"users":1}}`),
		"the sum is wrong":            flipped,
		"the sum is cut off":          good[:len(good)-6],
		"more after the end":          pack(`{"end":true,"rows":{"server_settings":1}}` + "\n" + `["k2","v2"]`),
	} {
		if _, err := dbcopy.Load(ctx, d, version, bytes.NewReader(raw)); err == nil {
			t.Errorf("%s: loaded", name)
		}
		var n int
		if d.QueryRow(`SELECT count(*) FROM server_settings WHERE key = 'k1'`).Scan(&n); n != 0 {
			t.Fatalf("%s: some of it stayed", name)
		}
	}
	if _, err := dbcopy.Load(ctx, d, version, bytes.NewReader(good)); err != nil {
		t.Errorf("a whole one: %v", err)
	}
}

// text is what a copy of a database says.
func text(t *testing.T, d *sql.DB) string {
	t.Helper()
	var whole bytes.Buffer
	if err := dbcopy.Dump(context.Background(), d, &whole); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(&whole)
	if err != nil {
		t.Fatal(err)
	}
	all, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return string(all)
}

// A copy names every table, one without rows too. If one is not in it the copy is not whole, however well its numbers add up: what was in that
// table would be gone, and the move said to have gone well.
func TestACopyWithoutOneOfTheTablesIsRefused(t *testing.T) {
	src, version := sqlite(t)
	said := text(t, src)
	load := func(keep func(line string) bool) error {
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		for _, line := range strings.SplitAfter(said, "\n") {
			if keep(line) {
				io.WriteString(w, line)
			}
		}
		w.Close()
		d, _ := sqlite(t)
		_, err := dbcopy.Load(context.Background(), d, version, &buf)
		return err
	}
	if err := load(func(string) bool { return true }); err != nil {
		t.Fatalf("the whole of it: %v", err)
	}
	if !strings.Contains(said, `{"table":"share_links"`) {
		t.Fatal("this test looks for another line")
	}
	if err := load(func(l string) bool { return !strings.HasPrefix(l, `{"table":"share_links"`) }); err == nil || !strings.Contains(err.Error(), "share_links") {
		t.Fatalf("without the links: %v", err)
	}
	if err := load(func(l string) bool { return !strings.HasPrefix(l, `{"table":`) && !strings.HasPrefix(l, "[") }); err == nil {
		t.Fatal("without any table")
	}
}
