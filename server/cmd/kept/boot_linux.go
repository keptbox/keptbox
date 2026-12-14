package main

import (
	"time"

	"golang.org/x/sys/unix"
)

var started = time.Now()

// sinceBoot goes on at the same pace whatever the clock on the wall is set to, and while the computer sleeps:
// time.Since stands still then, and waking up would look like a clock that was set.
func sinceBoot() time.Duration {
	var t unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &t); err != nil {
		return time.Since(started)
	}
	return time.Duration(t.Nano())
}
