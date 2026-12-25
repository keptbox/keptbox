package auth_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// Whoever is signed in is let through while someone else's write is under way: when they were last seen is
// written once it is their turn (ADR 0053). With SQLite a list waited ten seconds for that.
func TestBeingSeenWaitsForNoOne(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	s := auth.New(d)
	u, err := s.Setup(ctx, auth.NewUser{Username: "alice", Email: "alice@example.com", Password: "correct horse battery"}, func(*sql.Tx, auth.User) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := s.CreateSession(ctx, u.ID, auth.Proof{}, auth.SessionMeta{UserAgent: "a browser"})
	if err != nil {
		t.Fatal(err)
	}
	long := time.Now().Add(-25 * time.Hour).UnixMilli()
	if _, err := d.Exec(`UPDATE sessions SET last_seen_at = ?`, long); err != nil {
		t.Fatal(err)
	}

	tx, err := d.Begin() // a long write
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE sessions SET ip = 'x'`); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		began := time.Now()
		if got, err := s.Authenticate(ctx, token); err != nil || got.ID != u.ID {
			t.Fatalf("%+v %v", got, err)
		}
		if took := time.Since(began); took > 3*time.Second {
			t.Fatalf("waited %v", took)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var seen int64
		if err := d.QueryRow(`SELECT last_seen_at FROM sessions`).Scan(&seen); err != nil {
			t.Fatal(err)
		}
		if seen > long {
			break
		}
		if time.Now().After(until) {
			t.Fatal("never noted")
		}
	}
}
