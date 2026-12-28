package main

import (
	"context"
	"database/sql"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// clockTest is a server's database with a person in it, and a thing in the trash for each date asked for.
type clockTest struct {
	*testing.T
	ctx context.Context
	db  *sql.DB
	new func() *clock
}

func newClockTest(t *testing.T) *clockTest {
	t.Helper()
	ctx, log := context.Background(), slog.New(slog.DiscardHandler)
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	db := dbtest.Open(t, cfg.DBPath())
	if _, err := migrate.Run(ctx, db, migrate.Embedded(), filepath.Join(t.TempDir(), "b")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (id, username, display_name, email, password_hash, created_at, updated_at) VALUES ('u', 'ada', 'Ada', 'a@example.com', 'x', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO nodes (id, owner_id, kind, name, name_key, size, rev, mtime, created_at) VALUES ('root', 'u', 'dir', '', '', 0, 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	return &clockTest{t, ctx, db, func() *clock { return &clock{db: db, drive: drive.New(db, cfg, log), log: log} }}
}

// What goes for its age in the backups, asked at any moment between the rounds.
func TestBetweenTheRoundsTheClockIsBelievedOnlyWhileItRunsOn(t *testing.T) {
	c := newClockTest(t)
	k, at, day := c.new(), time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC), 24*time.Hour
	if k.believed(at, 0) {
		t.Fatal("believed before the first round has looked")
	}
	if !k.settled(c.ctx, at, 0) || !k.believed(at.Add(time.Hour), time.Hour) {
		t.Fatal("a clock that runs as it should is not believed")
	}
	if k.believed(at.Add(60*day), time.Hour) || k.believed(at.Add(-60*day), time.Hour) {
		t.Fatal("believed right after it was set by two months")
	}
	if k.settled(c.ctx, at.Add(60*day), time.Hour) || k.believed(at.Add(60*day+time.Hour), 2*time.Hour) {
		t.Fatal("believed while the rounds still wait")
	}
	if !k.settled(c.ctx, at.Add(61*day+2*time.Hour), 27*time.Hour) || !k.believed(at.Add(61*day+3*time.Hour), 28*time.Hour) {
		t.Fatal("not believed again after it stayed so for a day")
	}
}

func (c *clockTest) trashed(id string, ms int64) {
	c.Helper()
	if _, err := c.db.Exec(`INSERT INTO nodes (id, owner_id, parent_id, kind, name, name_key, size, rev, mtime, created_at, trashed_at) VALUES (?, 'u', 'root', 'dir', ?, ?, 0, 1, 1, 1, ?)`, id, id, id, ms); err != nil {
		c.Fatal(err)
	}
}

func (c *clockTest) at(id string) (ms int64) {
	c.Helper()
	if err := c.db.QueryRow(`SELECT trashed_at FROM nodes WHERE id = ?`, id).Scan(&ms); err != nil {
		c.Fatal(err)
	}
	return ms
}

const day = 24 * time.Hour

// A small server starts two months behind, somebody deletes a file, the network brings the right time: what was
// deleted a minute ago is not two months old (the review before the release, 09 #5).
func TestAClockPutRightEmptiesNoTrash(t *testing.T) {
	e := newClockTest(t)
	ctx, newClock, at := e.ctx, e.new, e.at
	trashed := func(id string, at time.Time) { t.Helper(); e.trashed(id, at.UnixMilli()) }
	real := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	behind := real.Add(-60 * day)

	c := newClock()
	if !c.settled(ctx, behind, 0) {
		t.Fatal("a new server waits")
	}
	trashed("before", behind.Add(-time.Hour)) // by an earlier run: left as it is
	trashed("wrong", behind.Add(20*time.Minute))
	trashed("right", real.Add(-5*time.Minute)) // after the clock was put right, before the round
	if c.settled(ctx, real, time.Hour) {
		t.Error("things go by their age right after the clock was put right")
	}
	if got, want := at("wrong"), real.Add(-40*time.Minute).UnixMilli(); got != want {
		t.Errorf("dated %s, want %s", time.UnixMilli(got).UTC(), time.UnixMilli(want).UTC())
	}
	if at("right") != real.Add(-5*time.Minute).UnixMilli() || at("before") != behind.Add(-time.Hour).UnixMilli() {
		t.Error("a right date was changed")
	}
	if c.settled(ctx, real.Add(10*time.Hour), 11*time.Hour) {
		t.Error("only for an hour")
	}
	if !c.settled(ctx, real.Add(25*time.Hour), 26*time.Hour) {
		t.Error("for longer than a day")
	}
	if got := at("wrong"); got != real.Add(-40*time.Minute).UnixMilli() {
		t.Error("moved twice")
	}

	// Started again soon, all goes on; after a long time off, or with a clock gone wild, it waits a day.
	if !newClock().settled(ctx, real.Add(26*time.Hour), 0) {
		t.Error("waits after a short stop")
	}
	if newClock().settled(ctx, real.Add(400*day), 0) {
		t.Error("goes on a year later")
	}
	if newClock().settled(ctx, real, 0) {
		t.Error("goes on a year before the last round")
	}
}

// A clock set back by mistake, and right again an hour later: three weeks of good dates stay as they are.
func TestAClockSetBackForAWhileChangesNoDates(t *testing.T) {
	e := newClockTest(t)
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	c := e.new()
	c.settled(e.ctx, start, 0)
	for d := range 20 {
		e.trashed(string(rune('a'+d)), start.Add(time.Duration(d)*day+time.Hour).UnixMilli())
	}
	up := 20 * day
	if !c.settled(e.ctx, start.Add(up), up) {
		t.Fatal("waits without a reason")
	}
	c.settled(e.ctx, start.Add(up+time.Hour-35*day), up+time.Hour)
	e.trashed("meanwhile", start.Add(up+90*time.Minute-35*day).UnixMilli())
	c.settled(e.ctx, start.Add(up+2*time.Hour), up+2*time.Hour)
	if !c.settled(e.ctx, start.Add(up+27*time.Hour), up+27*time.Hour) {
		t.Error("waits for longer than a day")
	}
	for d := range 20 {
		if got, want := e.at(string(rune('a'+d))), start.Add(time.Duration(d)*day+time.Hour).UnixMilli(); got != want {
			t.Errorf("day %d is now dated %s", d, time.UnixMilli(got).UTC())
		}
	}
	if got, want := e.at("meanwhile"), start.Add(up+90*time.Minute).UnixMilli(); got != want {
		t.Errorf("dated while it was wrong: %s", time.UnixMilli(got).UTC())
	}
}

// A clock a year ahead, set right: what it dated does not stay for a year. And nothing is dated before 1970,
// where no list would show it and nothing would ever remove it.
func TestAClockThatWasAheadLeavesNoDatesAhead(t *testing.T) {
	e := newClockTest(t)
	now := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	c := e.new()
	c.settled(e.ctx, now.Add(365*day), 0)
	e.trashed("ahead", now.Add(365*day+time.Minute).UnixMilli())
	e.trashed("good", now.Add(-day).UnixMilli())
	c.settled(e.ctx, now.Add(time.Hour), time.Hour)
	if !c.settled(e.ctx, now.Add(26*time.Hour), 26*time.Hour) {
		t.Fatal("waits for longer than a day")
	}
	if got := e.at("ahead"); got != now.Add(26*time.Hour).UnixMilli() {
		t.Errorf("dated %s", time.UnixMilli(got).UTC())
	}
	if got := e.at("good"); got != now.Add(-day).UnixMilli() {
		t.Errorf("a good date is now %s", time.UnixMilli(got).UTC())
	}
	c.settled(e.ctx, time.Unix(0, 0), 27*time.Hour)
	if at := e.at("good"); at <= 0 {
		t.Errorf("dated %d", at)
	}
}

// A board without a clock starts in 1970 while a folder is being deleted for good, which its date of 0 says:
// that is not a date, and the folder does not come back to the trash.
func TestAClockPutRightLeavesWhatIsBeingDeleted(t *testing.T) {
	e := newClockTest(t)
	c := e.new()
	c.settled(e.ctx, time.Unix(0, 0), 0)
	e.trashed("going", 0)
	e.trashed("wrong", 60_000)
	real := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	c.settled(e.ctx, real, time.Hour)
	if got := e.at("going"); got != 0 {
		t.Errorf("what is being deleted is dated %s", time.UnixMilli(got).UTC())
	}
	if got := e.at("wrong"); got != real.Add(-59*time.Minute).UnixMilli() {
		t.Errorf("dated %s", time.UnixMilli(got).UTC())
	}
}

// A backup of long ago was put back, and the server is started again within the day it waits: it still waits, and for no longer.
func TestTheDayIsWaitedForAcrossARestart(t *testing.T) {
	e := newClockTest(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	e.new().settled(e.ctx, now.Add(-40*day), 0)
	c := e.new()
	if c.settled(e.ctx, now, 0) || c.settled(e.ctx, now.Add(10*time.Hour), 10*time.Hour) {
		t.Fatal("does not wait")
	}
	c = e.new()
	if c.settled(e.ctx, now.Add(11*time.Hour), 0) {
		t.Error("a restart ended the wait")
	}
	if c.settled(e.ctx, now.Add(24*time.Hour), 13*time.Hour) {
		t.Error("the wait was shorter")
	}
	if !c.settled(e.ctx, now.Add(26*time.Hour), 15*time.Hour) {
		t.Error("the wait began anew")
	}
	if !e.new().settled(e.ctx, now.Add(27*time.Hour), 0) {
		t.Error("waits again after it was over")
	}
}
