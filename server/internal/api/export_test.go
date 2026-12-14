package api

import (
	"testing"
	"time"
)

// set changes a limit or a wait for one test.
func set[T any](t *testing.T, what *T, to T) {
	was := *what
	*what = to
	t.Cleanup(func() { *what = was })
}

func KeepaliveEvery(t *testing.T, d time.Duration) { set(t, &keepaliveEvery, d) }
func SlowAnswer(t *testing.T, d time.Duration)     { set(t, &slowAnswer, d) }
func CodesAMinute(t *testing.T, n int)             { set(t, &codesAMinute, n) }
