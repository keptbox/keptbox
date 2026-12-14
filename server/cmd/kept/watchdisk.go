package main

import (
	"context"
	"time"
)

// watchDisk starts the server again once a disk that went away is back. The database was opened on
// the disk as it was: a file handle does not survive the disk being pulled out, so everything
// would keep failing with the disk right there. Asking also when nobody is using the server
// matters: a disk can come and go at night.
func watchDisk(ctx context.Context, every time.Duration, problem func() error, restart func()) {
	t := time.NewTicker(every)
	defer t.Stop()
	away := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			switch {
			case problem() != nil:
				away = true
			case away:
				restart()
				return
			}
		}
	}
}
