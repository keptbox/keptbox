package db_test

import (
	"context"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
)

// The queries written for both go to PostgreSQL as it wants them (ADR 0040): ? numbered, a bool as the
// 0 or 1 the schema keeps, a ? in quotes left as text, in a transaction as well.
func TestPostgresTakesTheSharedQueries(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Postgres(t)
	if db.DialectOf(d) != db.Postgres {
		t.Fatal("not seen as PostgreSQL")
	}
	if _, err := d.ExecContext(ctx, `CREATE TABLE t (id TEXT PRIMARY KEY, flag BIGINT NOT NULL CHECK (flag IN (0, 1)), note TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO t (id, flag, note) VALUES (?, ?, 'why?')`, "a", true); err != nil {
		t.Fatal(err)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO t (id, flag) VALUES (?, ?) ON CONFLICT DO NOTHING`, "a", false); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO t (id, flag) VALUES (?, ?)`, "b", false); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var flag bool
	var note string
	if err := d.QueryRowContext(ctx, `SELECT flag = 1, note FROM t WHERE id = ? AND note LIKE '%?'`, "a").Scan(&flag, &note); err != nil {
		t.Fatal(err)
	}
	if !flag || note != "why?" {
		t.Fatalf("flag %v note %q", flag, note)
	}
	var on bool
	if err := d.QueryRowContext(ctx, `SELECT flag FROM t WHERE id = ?`, "b").Scan(&on); err != nil || on {
		t.Fatalf("an integer 0 read as bool: %v %v", on, err)
	}
	stmt, err := d.PrepareContext(ctx, `SELECT count(*) FROM t WHERE flag = ?`)
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	var n int
	if err := stmt.QueryRowContext(ctx, false).Scan(&n); err != nil || n != 1 {
		t.Fatalf("prepared: %d %v", n, err)
	}
}

// A comparison answers 1 or 0 as on SQLite, so the same code scans it into an integer or a bool; from a
// prepared statement too.
func TestPostgresAnswersComparisonsAsSQLiteDoes(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Postgres(t)
	var n int64
	var b bool
	if err := d.QueryRowContext(ctx, `SELECT 'a' = ?, 'a' = ?`, "a", "b").Scan(&n, &b); err != nil || n != 1 || b {
		t.Fatalf("%d %v %v", n, b, err)
	}
	stmt, err := d.PrepareContext(ctx, `SELECT 2 > ?`)
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	if err := stmt.QueryRowContext(ctx, 1).Scan(&n); err != nil || n != 1 {
		t.Fatalf("prepared: %d %v", n, err)
	}
}

// Neither what cannot be reached nor what cannot be read says its password.
func TestAnErrorSaysNoPassword(t *testing.T) {
	for _, address := range []string{
		"postgres://kept@127.0.0.1:1/kept?password=hunter2&connect_timeout=1",
		"postgres://kept:hunter2@127.0.0.1:1/kept?connect_timeout=1",
		"postgres://kept:hunter2@127.0.0.1:port/kept",
		"postgres://kept@127.0.0.1:port/kept?password=hunter2",
		"postgres://kept@127.0.0.1:1/kept?password=hunter2&sslmode=perhaps",
	} {
		_, err := db.OpenPostgres(t.Context(), address)
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestRedactedHidesThePassword(t *testing.T) {
	for in, want := range map[string]string{
		"postgres://kept:secret@db:5432/kept":                     "postgres://kept:***@db:5432/kept",
		"postgres://kept@db/kept":                                 "postgres://kept@db/kept",
		"postgres://db/kept":                                      "postgres://db/kept",
		"postgres://u:p@ss:w@rd@db/kept":                          "postgres://u:***@db/kept",
		"postgres://kept@db/kept?password=secret&sslmode=disable": "postgres://kept@db/kept?password=***&sslmode=disable",
		"postgres://db/kept?sslmode=disable&PASSWORD=secret":      "postgres://db/kept?sslmode=disable&PASSWORD=***",
		"postgres://u:one@db/kept?sslpassword=two&password=a@b":   "postgres://u:***@db/kept?sslpassword=***&password=***",
		"@://": "@://",
		"":     "",
	} {
		if got := db.Redacted(in); got != want {
			t.Errorf("Redacted(%q) = %q, want %q", in, got, want)
		}
	}
}
