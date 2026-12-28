package api

import (
	"context"
	"testing"
	"time"
)

// set changes a limit or a wait for one test.
func set[T any](t *testing.T, what *T, to T) {
	was := *what
	*what = to
	t.Cleanup(func() { *what = was })
}

func KeepaliveEvery(t *testing.T, d time.Duration)                 { set(t, &keepaliveEvery, d) }
func SlowAnswer(t *testing.T, d time.Duration)                     { set(t, &slowAnswer, d) }
func CodesAMinute(t *testing.T, n int)                             { set(t, &codesAMinute, n) }
func OnDuplicateGroup(t *testing.T, fn func(context.Context, int)) { set(t, &onDuplicateGroup, fn) }
func OnDuplicatePlan(t *testing.T, fn func(context.Context))       { set(t, &onDuplicatePlan, fn) }
func OnSingleClean(t *testing.T, fn func())                        { set(t, &onSingleClean, fn) }
func LockedClock(t *testing.T, now func() time.Time)               { set(t, &lockedNow, now) }
func OnWork(t *testing.T, fn func(context.Context))                { set(t, &onWork, fn) }
func Moment(t *testing.T, d time.Duration)                         { set(t, &moment, d) }
func StillEvery(t *testing.T, d time.Duration)                     { set(t, &stillEvery, d) }

// HurryStrangers is how long a stranger has to say what they want, and to take the answer.
func HurryStrangers(t *testing.T, says, takes time.Duration) {
	set(t, &strangerSays, says)
	set(t, &strangerTakes, takes)
}
