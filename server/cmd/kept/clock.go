package main

import (
	"context"
	"database/sql"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// What is in the trash, and the older versions of files, go by their age, and an age is the clock's now less a
// date it gave before. A small server without a clock of its own starts with an old time, or a wild one, and
// is put right once it has the network: then everything would be too old at once. So what goes by age waits a
// day after the clock turned out to be wrong, or after a long time off, which looks the same; and what was
// dated by the wrong clock gets its right date.
type clock struct {
	mu    sync.Mutex // the rounds ask it, and the backups
	db    *sql.DB
	drive *drive.Drive
	log   *slog.Logger

	began, last time.Time     // when this run began, or the clock was last set, and the last round, by the clock on the wall
	lastSteady  time.Duration // the last round by the clock nobody sets
	holdUntil   time.Duration // by that one too
	held        bool
}

const (
	clockWrong = 24 * time.Hour     // off by more than this, the clock was put right
	longOff    = 7 * 24 * time.Hour // off for longer, a wrong clock cannot be told from a long holiday
	clockHold  = 24 * time.Hour
)

// settled reports whether things may be removed for their age now. Asked once in each round, with the time and
// with how long the server has been running, which no one can set.
func (c *clock) settled(ctx context.Context, now time.Time, steady time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now = now.Round(0)
	if c.last.IsZero() {
		c.began = now
		if left, ok := c.number(ctx, "round_hold"); ok && left > 0 { // the day was not over when the server went off
			c.holdUntil, c.held = steady+min(time.Duration(left)*time.Millisecond, clockHold), true
		}
		if at, ok := c.number(ctx, "last_round"); ok {
			if gap := now.Sub(time.UnixMilli(at)); gap > longOff || gap < -clockWrong {
				c.hold(steady, "the server was off, or its clock is wrong", gap)
			}
		}
	} else {
		passed := steady - c.lastSteady
		moved := now.Sub(c.last) - passed
		if moved > clockWrong || moved < -clockWrong {
			// Set forward, it was behind since this run began, or since it was set last, and so are the dates
			// it gave. Set back, nobody knows yet whether it was ahead before or is wrong now: no date is
			// touched until it has stayed so for a day.
			c.hold(steady, "the clock was set", moved)
			if err := c.drive.ClockMoved(ctx, c.began, c.last.Add(passed), moved); err != nil {
				c.log.Warn("maintenance: dates of what the wrong clock dated", "err", err)
			}
			c.began = now
		}
	}
	c.last, c.lastSteady = now, steady
	// The hold first: with only the time of this round written, the next start would know of no reason to wait.
	if c.held {
		c.write(ctx, "round_hold", max((c.holdUntil-steady).Milliseconds(), 1))
	}
	c.write(ctx, "last_round", now.UnixMilli())
	if steady < c.holdUntil {
		return false
	}
	if c.held {
		if err := c.drive.NoDatesAhead(ctx, now); err != nil {
			c.log.Warn("maintenance: dates of what a clock ahead dated", "err", err)
			return false
		}
		c.held = false
		c.write(ctx, "round_hold", 0)
	}
	return true
}

// believed reports the same between two rounds, and changes nothing. A clock that was set a moment ago makes the nightly backup due at
// once, before the next round has seen it.
func (c *clock) believed(now time.Time, steady time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	moved := now.Round(0).Sub(c.last) - (steady - c.lastSteady)
	return !c.last.IsZero() && !c.held && moved.Abs() <= clockWrong
}

// number and write keep a number for the next start.
func (c *clock) number(ctx context.Context, key string) (n int64, ok bool) {
	var text string
	if err := c.db.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = ?`, key).Scan(&text); err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(text, 10, 64)
	return n, err == nil
}

func (c *clock) write(ctx context.Context, key string, n int64) {
	if _, err := c.db.ExecContext(ctx, `INSERT INTO server_settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		key, strconv.FormatInt(n, 10)); err != nil && ctx.Err() == nil {
		c.log.Warn("maintenance: time of this round", "err", err)
	}
}

func (c *clock) hold(steady time.Duration, why string, by time.Duration) {
	c.holdUntil, c.held = steady+clockHold, true
	c.log.Warn("maintenance: nothing is removed for its age for a day", "why", why, "by", by.Round(time.Hour).String())
}
