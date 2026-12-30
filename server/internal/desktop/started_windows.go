package desktop

import (
	"time"

	"golang.org/x/sys/windows"
)

// sinceStart is how long ago this computer started, sleep included, or 0 where that is not known.
func sinceStart() time.Duration { return windows.DurationSinceBoot() }
