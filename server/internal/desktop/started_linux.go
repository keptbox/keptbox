package desktop

import (
	"time"

	"golang.org/x/sys/unix"
)

// sinceStart is how long ago this computer started, sleep included, or 0 where that is not known.
func sinceStart() time.Duration {
	var t unix.Timespec
	if unix.ClockGettime(unix.CLOCK_BOOTTIME, &t) != nil {
		return 0
	}
	return time.Duration(t.Nano())
}
