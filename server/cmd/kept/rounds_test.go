package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/keptbox/keptbox/server/internal/preview"
)

func TestWhenHousekeepingIsDue(t *testing.T) {
	start := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	// run gives the minutes of the rounds within so many hours, with a save at the minutes given.
	run := func(hours int, saves func(minute int) bool) (at []int) {
		r, saved := newRounds(), start
		r.done(0, saved)
		for m := 1; m <= hours*60; m++ {
			if saves(m) {
				saved = start.Add(time.Duration(m) * time.Minute)
			}
			if now := time.Duration(m) * time.Minute; r.due(now, saved) {
				at = append(at, m)
				saved = saved.Add(time.Second) // a round writes too
				r.done(now, saved)
			}
		}
		return at
	}
	same := func(what string, got []int, want ...int) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: rounds at %v, want %v", what, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: rounds at %v, want %v", what, got, want)
			}
		}
	}
	never := func(int) bool { return false }
	same("nobody there for two days", run(50, never), 24*60, 48*60)
	same("one thing saved in the evening", run(12, func(m int) bool { return m == 100 }), 110)
	same("saved right after a round", run(12, func(m int) bool { return m == 100 || m == 111 }), 110, 130)
	same("saved all the time", run(3, func(int) bool { return true }), 61, 122)

	// Whatever is saved, the round comes within the half hour that disks usually wait before they sleep.
	for gap := 1; gap < 200; gap++ {
		at := run(24, func(m int) bool { return m == 90 || m == 90+gap })
		if last := at[len(at)-1]; last < 90+gap || last > 90+gap+20 {
			t.Fatalf("saved at 90 and %d: rounds at %v", 90+gap, at)
		}
	}

	// A database elsewhere: nothing can be seen of it, and it is every hour as before.
	r, n := newRounds(), 0
	for m := 1; m <= 300; m++ {
		if now := time.Duration(m) * time.Minute; r.due(now, time.Time{}) {
			n++
			r.done(now, time.Time{})
		}
	}
	if n != 5 {
		t.Fatalf("%d rounds in five hours", n)
	}
	// The clock set back is no reason to stop.
	r = newRounds()
	r.done(0, start)
	r.due(time.Minute, start.Add(-1000*time.Hour))
	if !r.due(30*time.Minute, start.Add(-1000*time.Hour)) {
		t.Fatal("no round after the clock was set back")
	}
}

// At rest the server's housekeeping leaves the database alone, and goes on once something is saved.
func TestHousekeepingAtRestWritesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	log := slog.New(slog.DiscardHandler)
	cfg := config.Config{DataDir: t.TempDir(), TrashDays: 30, VersionDays: 30}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	database := dbtest.Open(t, cfg.DBPath())
	if db.DialectOf(database) == db.Postgres {
		t.Skip("a database elsewhere cannot be looked at")
	}
	if _, err := migrate.Run(ctx, database, migrate.Embedded(), filepath.Join(t.TempDir(), "b")); err != nil {
		t.Fatal(err)
	}
	r := &rounds{every: 400 * time.Millisecond, quiet: 50 * time.Millisecond, apart: 100 * time.Millisecond, rest: time.Hour}
	done := make(chan struct{})
	go func() {
		defer close(done)
		maintenance(ctx, log, cfg, database, auth.New(database), drive.New(database, cfg, log), preview.New(filepath.Join(cfg.StateDir(), "thumbs"), 1, log),
			&clock{db: database, drive: drive.New(database, cfg, log), log: log}, sinceBoot(), r, 10*time.Millisecond)
	}()
	defer func() { cancel(); <-done }()
	round := func() (text string) {
		database.QueryRow(`SELECT value FROM server_settings WHERE key = 'last_round'`).Scan(&text)
		return text
	}
	waitUntil(t, func() bool { return round() != "" })
	time.Sleep(500 * time.Millisecond) // the first round ends
	first, saved := round(), lastSaved(cfg)
	time.Sleep(1500 * time.Millisecond) // three of the rounds it had before
	if round() != first || !lastSaved(cfg).Equal(saved) {
		t.Fatalf("written with nothing to do: round %s then %s, saved %v then %v", first, round(), saved, lastSaved(cfg))
	}
	if _, err := database.Exec(`INSERT INTO server_settings (key, value) VALUES ('a test', 'x')`); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return round() != first })
	time.Sleep(500 * time.Millisecond)
	second := round()
	time.Sleep(time.Second)
	if round() != second {
		t.Fatal("its own round had another follow")
	}
}

// With the database on a disk of its own, what is saved there is no reason to look at the disk with the files: it may sleep. That comes once somebody has
// opened or sent a file.
func TestHousekeepingLetsTheDiskWithTheFilesSleep(t *testing.T) {
	for _, fast := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		log := slog.New(slog.DiscardHandler)
		cfg := config.Config{DataDir: t.TempDir(), TrashDays: 30, VersionDays: 30}
		if fast {
			cfg.FastDir = t.TempDir()
			if err := errors.Join(os.Mkdir(cfg.FastState(), 0o750), os.WriteFile(cfg.FastMark(), []byte("x"), 0o640)); err != nil {
				t.Fatal(err)
			}
		}
		if err := cfg.EnsureDirs(); err != nil {
			t.Fatal(err)
		}
		database := dbtest.Open(t, cfg.DBPath())
		if db.DialectOf(database) == db.Postgres {
			t.Skip("a database elsewhere cannot be looked at")
		}
		if _, err := migrate.Run(ctx, database, migrate.Embedded(), filepath.Join(t.TempDir(), "b")); err != nil {
			t.Fatal(err)
		}
		// The content of a version that nobody has any more: a round that looks at the disk takes it away.
		left := filepath.Join(cfg.StateDir(), "versions", "ab", strings.Repeat("ab", 32))
		leave := func() {
			if err := errors.Join(os.MkdirAll(filepath.Dir(left), 0o750), os.WriteFile(left, []byte("old"), 0o640)); err != nil {
				t.Fatal(err)
			}
		}
		there := func() bool { _, err := os.Lstat(left); return err == nil }
		leave()
		d, done := drive.New(database, cfg, log), make(chan struct{})
		go func() {
			defer close(done)
			maintenance(ctx, log, cfg, database, auth.New(database), d, preview.New(cfg.ThumbsDir(), 1, log), &clock{db: database, drive: d, log: log}, sinceBoot(),
				&rounds{every: 400 * time.Millisecond, quiet: 50 * time.Millisecond, apart: 100 * time.Millisecond, rest: time.Hour}, 10*time.Millisecond)
		}()
		round := func() (text string) {
			database.QueryRow(`SELECT value FROM server_settings WHERE key = 'last_round'`).Scan(&text)
			return text
		}
		waitUntil(t, func() bool { return !there() }) // the round at the start looks at everything
		time.Sleep(500 * time.Millisecond)
		leave()
		first := round()
		if _, err := database.Exec(`INSERT INTO server_settings (key, value) VALUES ('a test', 'x')`); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, func() bool { return round() != first })
		time.Sleep(500 * time.Millisecond)
		if there() != fast {
			t.Errorf("fast %v: after something was saved it is there: %v", fast, there())
		}
		leave()
		d.Open(ctx, "nobody", "nothing")
		if fast {
			waitUntil(t, func() bool { return !there() })
		}
		cancel()
		<-done
	}
}
