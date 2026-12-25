package auth

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// A computer that is on asks every half minute whether something is new. Each question was a use of its session, written
// down every five minutes: the disk the database is on never slept (ADR 0096). Now it is written once a day, for all at once.
func TestADeviceThatOnlyAsksHasNothingWritten(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	s := New(d)
	now := time.Now().Truncate(time.Second)
	s.now = func() time.Time { return now }
	u, err := s.Setup(ctx, NewUser{Username: "alice", Email: "alice@example.com", Password: "correct horse battery"}, func(*sql.Tx, User) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	began := now
	computer, _, err := s.CreateSession(ctx, u.ID, Proof{}, SessionMeta{UserAgent: "a computer"})
	if err != nil {
		t.Fatal(err)
	}
	phone, _, err := s.CreateSession(ctx, u.ID, Proof{}, SessionMeta{UserAgent: "a phone"})
	if err != nil {
		t.Fatal(err)
	}
	_, secret, err := s.CreateAppPassword(ctx, u.ID, computer, "files")
	if err != nil {
		t.Fatal(err)
	}
	use := func() {
		t.Helper()
		if _, err := s.Authenticate(ctx, computer); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AuthenticateApp(ctx, "alice", secret); err != nil {
			t.Fatal(err)
		}
	}
	use() // an app password's first use is written: it says that it works
	stored := func(agent string) (seen, expires, used int64) {
		t.Helper()
		if err := d.QueryRow(`SELECT last_seen_at, expires_at FROM sessions WHERE user_agent = ?`, agent).Scan(&seen, &expires); err != nil {
			t.Fatal(err)
		}
		var at sql.NullInt64
		if err := d.QueryRow(`SELECT last_used_at FROM app_passwords`).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return seen, expires, at.Int64
	}
	settled := func(what string, is func() bool) {
		t.Helper()
		for until := time.Now().Add(10 * time.Second); !is(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatal(what)
			}
		}
	}
	settled("the first use of an app password", func() bool { _, _, used := stored("a computer"); return used == began.UnixMilli() })

	// Most of a day of questions: nothing is written, and the lists say when it really was.
	for now.Sub(began) < 23*time.Hour {
		now = now.Add(7 * time.Minute)
		use()
	}
	time.Sleep(200 * time.Millisecond) // whatever would be written beside the request
	if seen, _, used := stored("a computer"); seen != began.UnixMilli() || used != began.UnixMilli() {
		t.Fatalf("written for a question: seen %v, used %v", time.UnixMilli(seen), time.UnixMilli(used))
	}
	all, err := s.Devices(ctx, u.ID, computer)
	if err != nil || len(all) != 2 || all[0].UserAgent != "a computer" || all[0].LastSeenAt != now.UnixMilli() || all[1].LastSeenAt != began.UnixMilli() {
		t.Fatalf("%+v %v", all, err)
	}
	apps, err := s.AppPasswords(ctx, u.ID)
	if err != nil || len(apps) != 1 || apps[0].LastUsedAt == nil || *apps[0].LastUsedAt != now.UnixMilli() {
		t.Fatalf("%+v %v", apps, err)
	}

	// The phone was used once meanwhile. After a day the first to ask has all of it written together.
	if _, err := s.Authenticate(ctx, phone); err != nil {
		t.Fatal(err)
	}
	once := now
	now = began.Add(25 * time.Hour)
	if _, err := s.Authenticate(ctx, computer); err != nil {
		t.Fatal(err)
	}
	settled("written after a day, for all", func() bool {
		seen, expires, used := stored("a computer")
		also, _, _ := stored("a phone")
		return seen == now.UnixMilli() && expires == now.Add(SessionTTL).UnixMilli() && used == once.UnixMilli() && also == once.UnixMilli()
	})

	// A stop loses nothing.
	now = now.Add(time.Hour)
	use()
	if err := s.SaveSeen(ctx); err != nil {
		t.Fatal(err)
	}
	if seen, _, used := stored("a computer"); seen != now.UnixMilli() || used != now.UnixMilli() {
		t.Fatalf("lost at a stop: %v %v", time.UnixMilli(seen), time.UnixMilli(used))
	}

	// In use every day, a session does not end; left alone, it does.
	for range 60 {
		now = now.Add(23 * time.Hour)
		use()
		time.Sleep(5 * time.Millisecond)
	}
	settled("the last days are written", func() bool {
		_, expires, _ := stored("a computer")
		return expires > now.Add(SessionTTL-48*time.Hour).UnixMilli()
	})
	if _, err := s.Authenticate(ctx, phone); err != ErrSessionNotFound {
		t.Fatalf("a phone left alone for two months: %v", err)
	}
}
