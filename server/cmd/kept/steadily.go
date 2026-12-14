package main

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"
)

// panicWait is how long work in the background rests after a fault in it, at first; twice as long after the next.
const panicWait = time.Minute

// steadily does work in the background, and again after a while when a fault in the program stopped it: one
// file that brings it out must not end the server for everyone, nor at each start again.
func steadily(ctx context.Context, log *slog.Logger, wait time.Duration, work func()) {
	for panics(log, work) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, time.Hour)
	}
}

func panics(log *slog.Logger, work func()) (did bool) {
	defer func() {
		if v := recover(); v != nil {
			did = true
			log.Error("a fault in the background; please report it", "panic", v, "stack", string(debug.Stack()))
		}
	}()
	work()
	return false
}
