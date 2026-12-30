package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
)

// startedAgain is set in the environment of a server that started itself again. One like that had its data a moment ago: where there is none
// now, the disk has gone once more, and it does not begin a new server there.
const startedAgain = "KEPT_STARTED_AGAIN"

// untilTheDiskIsThere runs a server, and again and again one that started itself again and does not find its disk. Ended, it would stay so
// where no service manager looks after it.
func untilTheDiskIsThere(ctx context.Context, every time.Duration, says io.Writer, run func() error) error {
	odd, before := 0, ""
	for {
		err := run()
		if os.Getenv(startedAgain) == "" || err == nil || errors.Is(err, errRestart) {
			return err
		}
		if errors.Is(err, config.ErrDiskMissing) {
			odd = 0
		} else if odd++; odd == 5 { // it may be there again by now, and what failed did so without it; it is not that
			return err
		}
		if err.Error() != before {
			before = err.Error()
			fmt.Fprintln(says, "waiting for the disk:", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(every):
		}
	}
}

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
