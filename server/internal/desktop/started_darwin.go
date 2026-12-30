package desktop

import (
	"time"

	"golang.org/x/sys/unix"
)

// sinceStart is how long ago this computer started, sleep included, or 0 where that is not known.
func sinceStart() time.Duration {
	t, err := unix.SysctlTimeval("kern.boottime")
	if err != nil || t.Sec == 0 {
		return 0
	}
	return time.Since(time.Unix(t.Unix()))
}
