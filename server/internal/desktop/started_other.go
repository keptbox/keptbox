//go:build !linux && !darwin && !windows

package desktop

import "time"

// sinceStart is not known on this system.
func sinceStart() time.Duration { return 0 }
