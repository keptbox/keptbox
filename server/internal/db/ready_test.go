package db

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// one opens a database with a table t of n rows, on one connection only: what is kept ready is kept for each.
func one(t *testing.T, n int) (context.Context, *kept) {
	t.Helper()
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "x.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	d.SetMaxOpenConns(1)
	k := &kept{t: t, ctx: ctx, DB: d}
	k.do(`CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT UNIQUE)`)
	for i := range n {
		k.do(`INSERT INTO t (id, name) VALUES (?, ?)`, i, fmt.Sprint("n", i))
	}
	t.Cleanup(func() { d.Close() })
	return ctx, k
}

func TestAStatementIsReadOnce(t *testing.T) {
	_, k := one(t, 100)
	before := k.read()
	for i := range 50 {
		if got := k.name(i); got != fmt.Sprint("n", i) {
			t.Fatalf("%d is %q", i, got)
		}
	}
	if n := k.read() - before; n != 1 {
		t.Fatalf("read %d times", n)
	}
	k.conn(func(c *readyConn) {
		if c.twice != 0 {
			t.Fatalf("still in use %d times", c.twice)
		}
	})
}

// The same question inside its own answers: the one being answered is not touched.
func TestAStatementInUseIsLeftAlone(t *testing.T) {
	ctx, k := one(t, 20)
	tx, err := k.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	const ask = `SELECT id FROM t WHERE id >= ? ORDER BY id`
	outer, err := tx.QueryContext(ctx, ask, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for outer.Next() {
		var id, in int
		if err := outer.Scan(&id); err != nil || id != seen {
			t.Fatal(id, seen, err)
		}
		if err := tx.QueryRowContext(ctx, ask, 15).Scan(&in); err != nil || in != 15 {
			t.Fatal(in, err)
		}
		seen++
	}
	if seen != 20 || outer.Err() != nil {
		t.Fatal(seen, outer.Err())
	}
}

// What failed, was given up in the middle or was asked by someone who went is as good as new the next time.
func TestAStatementIsGoodAfterAFailure(t *testing.T) {
	ctx, k := one(t, 3000)
	const add = `INSERT INTO t (id, name) VALUES (?, ?)`
	if _, err := k.ExecContext(ctx, add, 1, "again"); err == nil {
		t.Fatal("the same id twice")
	}
	k.do(add, 5000, "new")
	const all = `SELECT a.id FROM t a, t b ORDER BY a.id + b.id`
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if rows, err := k.QueryContext(short, all); err == nil {
		for rows.Next() {
		}
		if rows.Err() == nil {
			t.Fatal("not given up")
		}
		rows.Close()
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	rows, err := k.QueryContext(ctx, `SELECT id FROM t ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	rows.Next()
	rows.Close() // most of it not read
	k.do(`DELETE FROM t WHERE id > ?`, 9)
	var n int
	if err := k.QueryRowContext(ctx, `SELECT count(*) FROM t`).Scan(&n); err != nil || n != 10 {
		t.Fatal(n, err)
	}
	// Nothing is left open that would keep the log of the database from being emptied.
	var busy, log, moved int
	if err := k.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &log, &moved); err != nil || busy != 0 || log != 0 {
		t.Fatal(busy, log, moved, err)
	}
}

// A table changed since the statement was read: it is as if it were read now.
func TestAStatementKnowsTheTableAsItIs(t *testing.T) {
	ctx, k := one(t, 3)
	const ask = `SELECT * FROM t WHERE id = ?`
	cols := func() []string {
		rows, err := k.QueryContext(ctx, ask, 1)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		c, err := rows.Columns()
		if err != nil || !rows.Next() {
			t.Fatal(err, rows.Err())
		}
		row := make([]any, len(c))
		for i := range row {
			row[i] = new(any)
		}
		if err := rows.Scan(row...); err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := cols(); len(c) != 2 {
		t.Fatal(c)
	}
	k.do(`ALTER TABLE t ADD COLUMN more TEXT`)
	if c := cols(); len(c) != 3 {
		t.Fatal(c)
	}
	k.do(`DROP TABLE t`)
	if _, err := k.QueryContext(ctx, ask, 1); err == nil {
		t.Fatal("answered without its table")
	}
}

// Only so many are kept, those used last; and one being answered is never thrown away.
func TestOnlySoManyStatementsAreKept(t *testing.T) {
	ctx, k := one(t, 10)
	open, err := k.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Rollback()
	rows, err := open.QueryContext(ctx, `SELECT id FROM t ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	rows.Next()
	for i := range 3 * most {
		var n int
		if err := open.QueryRowContext(ctx, fmt.Sprintf(`SELECT %d`, i)).Scan(&n); err != nil || n != i {
			t.Fatal(n, err)
		}
	}
	left := 1
	for rows.Next() {
		left++
	}
	if left != 10 || rows.Err() != nil {
		t.Fatal(left, rows.Err())
	}
	rows.Close()
	open.Rollback()
	if n := k.held(); n > most {
		t.Fatalf("%d kept", n)
	}
}

// Scripts and settings go to SQLite as they are: only questions and changes are kept.
func TestWhatIsKept(t *testing.T) {
	for q, want := range map[string]bool{
		`SELECT 1`: true,
		"\n\t\twith a as (select 1) select * from a": true,
		`INSERT INTO t VALUES (?)`:                   true,
		`PRAGMA user_version`:                        false,
		`BEGIN IMMEDIATE`:                            false,
		`VACUUM INTO 'x'`:                            false,
		`CREATE TABLE x (a)`:                         false,
		`DROP TABLE x`:                               false,
		`-- a script` + "\nSELECT 1":                 false,
		``:                                           false,
	} {
		if got := worthKeeping(q); got != want {
			t.Errorf("%q: %v", q, got)
		}
	}
}

var _ driver.Rows = (*readyRows)(nil)
