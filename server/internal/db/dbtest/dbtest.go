// Package dbtest gives tests a PostgreSQL database of their own (ADR 0040), when KEPT_TEST_POSTGRES
// names a server to make them on (postgres://user:password@host:port/db?sslmode=disable). Without it
// the tests that need one are skipped; the checks start one (tools/check.sh).
package dbtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	"github.com/keptbox/keptbox/server/internal/db"
)

// PostgresURL makes an empty database for this test, dropped when it ends, and answers its address.
func PostgresURL(t testing.TB) string {
	t.Helper()
	admin := os.Getenv("KEPT_TEST_POSTGRES")
	if admin == "" {
		t.Skip("KEPT_TEST_POSTGRES is not set: no PostgreSQL to test on")
	}
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 6)
	rand.Read(raw)
	name := "kept_t_" + hex.EncodeToString(raw)
	ctx := context.Background()
	a, err := db.OpenPostgres(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ExecContext(ctx, `CREATE DATABASE `+name); err != nil {
		a.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		a.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
		a.Close()
	})
	u.Path = "/" + name
	return u.String()
}

// Postgres opens a fresh database for this test.
func Postgres(t testing.TB) *sql.DB {
	t.Helper()
	d, err := db.OpenPostgres(context.Background(), PostgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// Open gives a test its database: SQLite at path, as always, or with KEPT_TEST_DB=postgres a fresh
// PostgreSQL database (ADR 0040), so that the same tests run on both.
func Open(t testing.TB, path string) *sql.DB {
	t.Helper()
	if os.Getenv("KEPT_TEST_DB") == "postgres" {
		return Postgres(t)
	}
	d, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// OnPostgres says whether the tests run on PostgreSQL.
func OnPostgres() bool { return os.Getenv("KEPT_TEST_DB") == "postgres" }
