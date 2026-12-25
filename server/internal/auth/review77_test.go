package auth_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// The name typed at a sign-in is a key kept for half an hour: its length must not be the stranger's to choose
// (review of December 2026).
func TestAccountKeyIsShort(t *testing.T) {
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(t.Context(), d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	s := auth.New(d)
	long := s.AccountKey(t.Context(), strings.Repeat("A", 1<<20))
	if len(long) > 100 {
		t.Fatalf("a key of %d bytes", len(long))
	}
	if s.AccountKey(t.Context(), "Nobody ") != s.AccountKey(t.Context(), "nobody") {
		t.Fatal("one name, two keys")
	}
	if s.AccountKey(t.Context(), "nobody") == s.AccountKey(t.Context(), "somebody") {
		t.Fatal("two names, one key")
	}
}

// A password an administrator sets while the old one is being changed stays: else whoever had the old one
// keeps the account (N3).
func TestAResetWinsOverAChangeUnderWay(t *testing.T) {
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(t.Context(), d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	s := auth.New(d)
	u, err := s.Setup(t.Context(), auth.NewUser{Username: "alice", Email: "a@example.com", Password: "the first password"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	reset, err := auth.HashPassword("what the administrator set")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() {
		done <- s.ChangePassword(t.Context(), u.ID, "the first password", "what the thief wanted", "", false)
	}()
	// Checking the old one and hashing the new one take a moment each: this lands between them.
	time.Sleep(15 * time.Millisecond)
	if _, err := d.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, reset, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Error("the change went through")
	}
	if _, _, err := s.Login(t.Context(), "alice", "what the administrator set"); err != nil {
		t.Errorf("the administrator's password: %v", err)
	}
}
