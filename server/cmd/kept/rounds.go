package main

import "time"

// rounds says when housekeeping is due. It ran every hour, and each round writes to the database: a server nobody used woke its
// disk 24 times a day for nothing (ADR 0100). Now a round follows what was saved, soon enough that the disk is still
// awake from that, and with nothing saved there is one a day.
type rounds struct {
	every time.Duration // while things are saved all the time
	quiet time.Duration // after the last thing saved
	apart time.Duration // between two rounds at least; with quiet, less than what disks wait before they sleep
	rest  time.Duration // with nothing saved

	ran, first, last time.Duration // the last round, and the first and last thing saved since; by the clock nobody sets (sinceBoot)
	saved            time.Time     // when the database was written, as last looked at
	news             bool          // something was saved since the last round
}

func newRounds() *rounds {
	return &rounds{every: time.Hour, quiet: 10 * time.Minute, apart: 20 * time.Minute, rest: 24 * time.Hour}
}

// due reports whether it is time, given when the database was last written: zero where that cannot be seen.
func (r *rounds) due(steady time.Duration, saved time.Time) bool {
	if !saved.Equal(r.saved) { // not "after": the clock can be set back
		if !r.news {
			r.first, r.news = steady, true
		}
		r.saved, r.last = saved, steady
	}
	since := steady - r.ran
	switch {
	case since >= r.rest:
		return true
	case saved.IsZero():
		return since >= r.every
	case !r.news:
		return false
	}
	return steady-r.first >= r.every || since >= r.apart && steady-r.last >= r.quiet
}

// done notes a round. What it saved itself is no reason for another.
func (r *rounds) done(steady time.Duration, saved time.Time) {
	r.ran, r.saved, r.news = steady, saved, false
}
