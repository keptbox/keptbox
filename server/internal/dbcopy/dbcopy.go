// Package dbcopy writes a database's rows into a file of KeptBox's own and reads them into another
// database (ADR 0040): the backup of a PostgreSQL database before an upgrade and for `kept backup`, made
// with nothing but the server, and the way from SQLite to PostgreSQL and back.
//
// The file is gzip of JSON lines: a header with the schema's version, then for each table its name and
// columns and a line per row, then an end line with how many rows there were. Values keep their type:
// integers as numbers, text as strings, bytes as {"b": base64}, floats as {"f": number}, NULL as null.
// Search inside files is each database's own and is not copied: the files are read for it again.
package dbcopy

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/db"
)

const format = 1

// header is the file's first line.
type header struct {
	Format int    `json:"kept_dump"`
	Schema int    `json:"schema"`
	From   string `json:"from"`
	MadeAt int64  `json:"made_at"`
}

type tableLine struct {
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
}

type endLine struct {
	End  bool             `json:"end"`
	Rows map[string]int64 `json:"rows"`
	// Last is the highest number each table with numbers of its own ever gave, also to rows that are gone: none is given twice.
	Last map[string]int64 `json:"last,omitempty"`
}

// skipped are a database's own: its search index (rebuilt from the files), its bookkeeping.
func skipped(table string) bool {
	return strings.HasPrefix(table, "content_fts") || table == "content_index" || table == "sqlite_sequence" ||
		table == "schema_migrations" || strings.HasPrefix(table, "sqlite_")
}

// own are the tables KeptBox ever had, at whichever schema. Nothing else in a database is KeptBox's: a schema of PostgreSQL may be shared with another
// program, whose tables are neither copied nor dropped.
var own = strings.Fields(`album_items album_members albums app_passwords attached_disks backup_jobs backup_places backup_settings change_log content_sums
	deletions devices disk_access disks face_hints face_scans faces favorites jobs locked_items node_versions nodes passkeys people phones photo_albums
	photo_facts server_settings sessions share_link_items share_links shared_folders shares songs totp totp_recovery type_exclusions type_inclusions
	upload_sessions users vault vault_items`)

// ref is a column pointing at another table's (or its own) column.
type ref struct{ table, column, target, targetColumn string }

// Tables answers the tables to copy, each after those it points at.
func Tables(ctx context.Context, d *sql.DB) ([]string, error) {
	names, refs, err := schema(ctx, d)
	if err != nil {
		return nil, err
	}
	var order []string
	done, on := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(t string) error {
		if done[t] {
			return nil
		}
		if on[t] {
			return fmt.Errorf("tables point at each other in a circle at %s", t)
		}
		on[t] = true
		for _, r := range refs {
			if r.table == t && r.target != t && slices.Contains(names, r.target) {
				if err := visit(r.target); err != nil {
					return err
				}
			}
		}
		on[t], done[t] = false, true
		order = append(order, t)
		return nil
	}
	for _, t := range names {
		if err := visit(t); err != nil {
			return nil, err
		}
	}
	return order, nil
}

func schema(ctx context.Context, d *sql.DB) (names []string, refs []ref, err error) {
	var q, fk string
	if db.DialectOf(d) == db.Postgres {
		q = `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' ORDER BY table_name`
		fk = `SELECT kcu.table_name, kcu.column_name, ccu.table_name, ccu.column_name
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage kcu ON kcu.constraint_name = tc.constraint_name AND kcu.table_schema = tc.table_schema
			JOIN information_schema.constraint_column_usage ccu ON ccu.constraint_name = tc.constraint_name AND ccu.table_schema = tc.table_schema
			WHERE tc.constraint_type = 'FOREIGN KEY' AND tc.table_schema = current_schema()`
	} else {
		q = `SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`
		fk = `SELECT m.name, f."from", f."table", coalesce(f."to", 'rowid') FROM sqlite_master m JOIN pragma_foreign_key_list(m.name) f WHERE m.type = 'table'`
	}
	rows, err := d.QueryContext(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if slices.Contains(own, n) {
			names = append(names, n)
		}
	}
	rows.Close()
	rows, err = d.QueryContext(ctx, fk)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r ref
		if err := rows.Scan(&r.table, &r.column, &r.target, &r.targetColumn); err != nil {
			return nil, nil, err
		}
		refs = append(refs, r)
	}
	return names, refs, rows.Err()
}

// Version is the schema version a database is at.
func Version(ctx context.Context, d *sql.DB) (int, error) {
	var v int
	err := d.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v)
	return v, err
}

// Dump writes every row of src's tables to w, as they are at one moment.
func Dump(ctx context.Context, src *sql.DB, w io.Writer) error {
	schemaVersion, err := Version(ctx, src)
	if err != nil {
		return err
	}
	tables, err := Tables(ctx, src)
	if err != nil {
		return err
	}
	_, refs, err := schema(ctx, src)
	if err != nil {
		return err
	}
	opts := &sql.TxOptions{ReadOnly: true}
	if db.DialectOf(src) == db.Postgres {
		opts.Isolation = sql.LevelRepeatableRead // one moment for every table
	}
	tx, err := src.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	gz := gzip.NewWriter(w)
	out := bufio.NewWriterSize(gz, 1<<16)
	enc := json.NewEncoder(out)
	if err := enc.Encode(header{format, schemaVersion, db.DialectOf(src).String(), time.Now().UnixMilli()}); err != nil {
		return err
	}
	counts := map[string]int64{}
	for _, t := range tables {
		cols, err := columns(ctx, tx, db.DialectOf(src), t)
		if err != nil {
			return err
		}
		q := `SELECT ` + strings.Join(cols, ", ") + ` FROM ` + quote(t)
		// A table pointing at itself (a folder's parent): parents first, so each row finds its own.
		for _, r := range refs {
			if r.table == t && r.target == t {
				q = fmt.Sprintf(`WITH RECURSIVE up(k, depth) AS (
					SELECT %[2]s, 0 FROM %[1]s WHERE %[3]s IS NULL
					UNION ALL SELECT x.%[2]s, up.depth + 1 FROM %[1]s x JOIN up ON x.%[3]s = up.k)
					SELECT %[4]s FROM %[1]s JOIN up ON up.k = %[1]s.%[2]s ORDER BY up.depth`, quote(t), quote(r.targetColumn), quote(r.column), strings.Join(cols, ", "))
			}
		}
		n, err := dumpTable(ctx, tx, t, q, enc)
		if err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
		var all int64
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM `+quote(t)).Scan(&all); err != nil {
			return err
		}
		if n != all {
			return fmt.Errorf("%s: %d rows written of %d: a row that points at itself out of order", t, n, all)
		}
		counts[t] = n
	}
	last, err := lastGiven(ctx, tx, db.DialectOf(src))
	if err != nil {
		return err
	}
	if err := enc.Encode(endLine{End: true, Rows: counts, Last: last}); err != nil {
		return err
	}
	if err := out.Flush(); err != nil {
		return err
	}
	return gz.Close()
}

// columns are a table's, with its name before each, without those the database works out itself (generated):
// they cannot be written, and come again with the rest.
func columns(ctx context.Context, tx *sql.Tx, dialect db.Dialect, table string) ([]string, error) {
	q := `SELECT name FROM pragma_table_xinfo(?) WHERE hidden = 0 ORDER BY cid`
	if dialect == db.Postgres {
		q = `SELECT column_name FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND is_generated = 'NEVER' ORDER BY ordinal_position`
	}
	rows, err := tx.QueryContext(ctx, q, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, quote(table)+"."+quote(c))
	}
	return out, rows.Err()
}

func dumpTable(ctx context.Context, tx *sql.Tx, table, q string, enc *json.Encoder) (int64, error) {
	rows, err := tx.QueryContext(ctx, q)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	if err := enc.Encode(tableLine{table, cols}); err != nil {
		return 0, err
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	var n int64
	line := make([]any, len(cols))
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return n, err
		}
		for i, v := range vals {
			if line[i], err = encode(v); err != nil {
				return n, fmt.Errorf("%s: %w", cols[i], err)
			}
		}
		if err := enc.Encode(line); err != nil {
			return n, err
		}
		n++
	}
	return n, rows.Err()
}

func encode(v any) (any, error) {
	switch x := v.(type) {
	case nil, string:
		return x, nil
	case int64:
		return x, nil
	case bool:
		if x {
			return int64(1), nil
		}
		return int64(0), nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, fmt.Errorf("a number that is not one: %v", x)
		}
		return map[string]float64{"f": x}, nil
	case []byte:
		return map[string]string{"b": base64.StdEncoding.EncodeToString(x)}, nil
	case time.Time:
		return x.UnixMilli(), nil
	}
	return nil, fmt.Errorf("a value of type %T", v)
}

func decode(raw json.RawMessage) (any, error) {
	s := strings.TrimSpace(string(raw))
	switch {
	case s == "null":
		return nil, nil
	case strings.HasPrefix(s, `"`):
		var t string
		err := json.Unmarshal(raw, &t)
		return t, err
	case strings.HasPrefix(s, "{"):
		var o struct {
			F *float64 `json:"f"`
			B *string  `json:"b"`
		}
		if err := json.Unmarshal(raw, &o); err != nil {
			return nil, err
		}
		if o.F != nil {
			return *o.F, nil
		}
		if o.B != nil {
			return base64.StdEncoding.DecodeString(*o.B)
		}
		return nil, errors.New("a value of no known kind")
	default:
		return strconv.ParseInt(s, 10, 64)
	}
}

// ErrNotEmpty: the database to load into has accounts already.
var ErrNotEmpty = errors.New("the database to copy into is not empty")

// Info reads a dump's header.
func Info(r io.Reader) (schemaVersion int, from string, err error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return 0, "", err
	}
	var h header
	if err := json.NewDecoder(gz).Decode(&h); err != nil {
		return 0, "", err
	}
	if h.Format != format {
		return 0, "", fmt.Errorf("not a KeptBox copy this version reads (format %d)", h.Format)
	}
	return h.Schema, h.From, nil
}

// reading is what is done with a dump as it is read.
type reading struct {
	head  func(header) error
	table func(name string, columns []string) error
	row   func(values []any) error
}

// read goes through a whole dump, and holds what it says at its end against what was in it.
func read(r io.Reader, on reading) (rows, last map[string]int64, err error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, nil, err
	}
	dec := json.NewDecoder(bufio.NewReaderSize(gz, 1<<16))
	var h header
	if err := dec.Decode(&h); err != nil {
		return nil, nil, err
	}
	if h.Format != format {
		return nil, nil, fmt.Errorf("not a KeptBox copy this version reads (format %d)", h.Format)
	}
	if err := on.head(h); err != nil {
		return nil, nil, err
	}
	rows = map[string]int64{}
	table, columns := "", 0
	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			if err == io.EOF {
				return nil, nil, errors.New("the copy ends before its end: cut off")
			}
			return nil, nil, err
		}
		if len(raw) > 0 && raw[0] == '[' {
			if table == "" {
				return nil, nil, errors.New("a row before its table")
			}
			var vals []json.RawMessage
			if err := json.Unmarshal(raw, &vals); err != nil {
				return nil, nil, err
			}
			if len(vals) != columns {
				return nil, nil, fmt.Errorf("%s: a row of %d values, %d columns", table, len(vals), columns)
			}
			args := make([]any, len(vals))
			for i, v := range vals {
				if args[i], err = decode(v); err != nil {
					return nil, nil, fmt.Errorf("%s: %w", table, err)
				}
			}
			if err := on.row(args); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", table, err)
			}
			rows[table]++
			continue
		}
		var probe struct {
			Table   *string          `json:"table"`
			Columns []string         `json:"columns"`
			End     bool             `json:"end"`
			Rows    map[string]int64 `json:"rows"`
			Last    map[string]int64 `json:"last"`
		}
		if err := json.Unmarshal(raw, &probe); err != nil {
			return nil, nil, err
		}
		if probe.End {
			for _, all := range []map[string]int64{probe.Rows, rows} {
				for t := range all {
					if rows[t] != probe.Rows[t] {
						return nil, nil, fmt.Errorf("%s: %d rows read of %d", t, rows[t], probe.Rows[t])
					}
				}
			}
			// The sum over all of it stands after the last line, and is only looked at by whoever reads on.
			if err := dec.Decode(&raw); err != io.EOF {
				return nil, nil, fmt.Errorf("the copy is damaged at its end: %w", cmp.Or(err, errors.New("more lines after the last")))
			}
			return rows, probe.Last, nil
		}
		if probe.Table == nil || *probe.Table == "" {
			return nil, nil, errors.New("a line of no known kind")
		}
		table, columns = *probe.Table, len(probe.Columns)
		if err := on.table(table, probe.Columns); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", table, err)
		}
	}
}

func ofSchema(version int) func(header) error {
	return func(h header) error {
		if h.Schema != version {
			return fmt.Errorf("the copy is of schema %d, not %d", h.Schema, version)
		}
		return nil
	}
}

// Check reads a dump to its end and changes nothing: whether it is whole, before what it is to replace goes.
func Check(schemaVersion int, r io.Reader) error {
	_, _, err := read(r, reading{ofSchema(schemaVersion), func(string, []string) error { return nil }, func([]any) error { return nil }})
	return err
}

// Load reads a dump into dst, which must be empty and at the dump's schema version (migrated by the
// caller), in one transaction: all of it or nothing. It answers the rows per table, checked against what
// the dump says it holds.
func Load(ctx context.Context, dst *sql.DB, schemaVersion int, r io.Reader) (map[string]int64, error) {
	var users int
	if err := dst.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil {
		return nil, err
	}
	if users > 0 {
		return nil, ErrNotEmpty
	}
	known, err := Tables(ctx, dst)
	if err != nil {
		return nil, err
	}
	tx, err := dst.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	seen := map[string]bool{}
	var stmt *sql.Stmt
	defer func() {
		if stmt != nil {
			stmt.Close()
		}
	}()
	rows, last, err := read(r, reading{
		head: ofSchema(schemaVersion),
		table: func(table string, columns []string) error {
			if !slices.Contains(known, table) {
				return errors.New("a table this database does not have")
			}
			seen[table] = true
			if stmt != nil {
				stmt.Close()
			}
			names := make([]string, len(columns))
			marks := make([]string, len(columns))
			for i, c := range columns {
				names[i], marks[i] = quote(c), "?"
			}
			var err error
			stmt, err = tx.PrepareContext(ctx, `INSERT INTO `+quote(table)+` (`+strings.Join(names, ", ")+`) VALUES (`+strings.Join(marks, ", ")+`)`)
			return err
		},
		row: func(values []any) error {
			_, err := stmt.ExecContext(ctx, values...)
			return err
		},
	})
	if err != nil {
		return nil, err
	}
	for _, t := range known { // each is named, one without rows too
		if !seen[t] {
			return nil, fmt.Errorf("%s: this table is not in the copy", t)
		}
	}
	if err := sequences(ctx, tx, dst, last); err != nil {
		return nil, err
	}
	return rows, tx.Commit()
}

// sequences sets the counters past the rows copied in, and past those that were deleted before (last), so that the next row gets a
// number no other had. SQLite moves its own on an insert.
func sequences(ctx context.Context, tx *sql.Tx, d *sql.DB, last map[string]int64) error {
	if db.DialectOf(d) != db.Postgres {
		for t, n := range last {
			if _, err := tx.ExecContext(ctx, `UPDATE sqlite_sequence SET seq = max(seq, ?) WHERE name = ?`, n, t); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq) SELECT m.name, ? FROM sqlite_master m
				WHERE m.type = 'table' AND m.name = ? AND m.sql LIKE '%AUTOINCREMENT%' AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = m.name)`, n, t); err != nil {
				return err
			}
		}
		return nil
	}
	ids, err := numbered(ctx, tx)
	if err != nil {
		return err
	}
	for t, c := range ids {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SELECT setval(pg_get_serial_sequence('%[1]s', '%[2]s'),
			greatest(coalesce((SELECT max(%[2]s) FROM %[1]s), 0), %[3]d) + 1, false)`, t, c, last[t])); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
	}
	return nil
}

// numbered are PostgreSQL's tables with a column that numbers their rows.
func numbered(ctx context.Context, tx *sql.Tx) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND is_identity = 'YES'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]string{}
	for rows.Next() {
		var t, c string
		if err := rows.Scan(&t, &c); err != nil {
			return nil, err
		}
		if slices.Contains(own, t) {
			ids[t] = c
		}
	}
	return ids, rows.Err()
}

func lastGiven(ctx context.Context, tx *sql.Tx, dialect db.Dialect) (map[string]int64, error) {
	last := map[string]int64{}
	if dialect == db.Postgres {
		ids, err := numbered(ctx, tx)
		if err != nil {
			return nil, err
		}
		for t, c := range ids {
			var n int64
			if err := tx.QueryRowContext(ctx, `SELECT coalesce(pg_sequence_last_value(pg_get_serial_sequence(?, ?)::regclass), 0)`, t, c).Scan(&n); err != nil {
				return nil, fmt.Errorf("%s: %w", t, err)
			}
			last[t] = n
		}
		return last, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT name, seq FROM sqlite_sequence`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t string
		var n int64
		if err := rows.Scan(&t, &n); err != nil {
			return nil, err
		}
		if !skipped(t) {
			last[t] = n
		}
	}
	return last, rows.Err()
}

// quote makes a table's or column's name safe in a query: they come from the database's own schema, and
// on Load from the file, where a name with a quote would otherwise end it.
func quote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// Ext is how a copy of d is named: a SQLite file, or a dump of KeptBox's own.
func Ext(d *sql.DB) string {
	if db.DialectOf(d) == db.Postgres {
		return ".keptdump.gz"
	}
	return ".sqlite"
}

var beforeName = func() {} // for tests

// halfCopy is a name that only a copy has that was cut off: the daily one, the one before an upgrade, the one before a way back.
var halfCopy = regexp.MustCompile(`^(daily-\d{8}|db-v\d{4,}-\d{8}T\d{6}\.\d{3}Z|db-before-rollback-\d{8}T\d{6})(\.sqlite|\.keptdump\.gz)(\.part|\.tmp|\.part\.tmp)$`)

// Save writes a consistent copy of d to path, which must not exist: SQLite's own copy of its file, or for
// PostgreSQL a dump. Nothing is left at path when it fails.
func Save(ctx context.Context, d *sql.DB, path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	tmp := path + ".tmp"
	var f *os.File
	var err error
	if db.DialectOf(d) != db.Postgres {
		if err := db.BackupTo(ctx, d, tmp); err != nil {
			return err
		}
		f, err = os.OpenFile(tmp, os.O_RDWR, 0) // for it to reach the disk before it has its name
	} else if f, err = os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640); err == nil {
		err = Dump(ctx, d, f)
	}
	if f == nil {
		return err
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	beforeName()
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("back up database: %w", err)
	}
	return nil
}

// DailyCopy writes one copy of the database a day into dir and keeps the newest few. The files are
// plain files and survive a damaged database; shares, accounts and versions live only here.
func DailyCopy(ctx context.Context, d *sql.DB, dir string, now time.Time, keep int) error {
	target := filepath.Join(dir, "daily-"+now.UTC().Format("20060102")+Ext(d))
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	tmp := target + ".part"
	in, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range in {
		if halfCopy.MatchString(e.Name()) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	if err := Save(ctx, d, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return err
	}
	old, err := filepath.Glob(filepath.Join(dir, "daily-*"+Ext(d)))
	if err != nil {
		return err
	}
	sort.Strings(old)
	for i := 0; i < len(old)-keep; i++ {
		if old[i] != target { // of days when the clock was ahead there can be many, and all of them look newer than today's
			os.Remove(old[i])
		}
	}
	return nil
}

// Wipe drops KeptBox's tables, and on PostgreSQL its functions, from d: before a copy from before an
// upgrade is put back into it. Only those KeptBox has: a database shared with something else keeps the
// rest.
func Wipe(ctx context.Context, d *sql.DB) error {
	if db.DialectOf(d) != db.Postgres {
		return errors.New("a SQLite database is put back as its file, not wiped")
	}
	tables, err := Tables(ctx, d)
	if err != nil {
		return err
	}
	tables = append(tables, "content_fts", "content_index", "schema_migrations")
	for _, t := range tables {
		if _, err := d.ExecContext(ctx, `DROP TABLE IF EXISTS `+quote(t)+` CASCADE`); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
	}
	for _, f := range []string{`DROP AGGREGATE IF EXISTS group_concat(TEXT, TEXT)`, `DROP FUNCTION IF EXISTS kept_concat(TEXT, TEXT, TEXT)`, `DROP FUNCTION IF EXISTS content_index_gone()`} {
		if _, err := d.ExecContext(ctx, f); err != nil {
			return err
		}
	}
	return nil
}
