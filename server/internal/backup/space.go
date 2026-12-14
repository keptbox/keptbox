package backup

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
)

// ErrTargetFull means the disk or the cloud has no room. It ends a run with
// a clear message rather than leaving a half-done copy that looks finished.
var ErrTargetFull = errors.New("the backup target is full")

// freeSpace is statFree; a variable so that tests can fill a disk.
var freeSpace = statFree

func gib(n int64) string { return fmt.Sprintf("%.1f GB", float64(n)/(1<<30)) }

func tooBig(need, free int64) error {
	return fmt.Errorf("%w: it needs %s more, and has %s free. Choose fewer folders, or a larger target", ErrTargetFull, gib(need), gib(free))
}

// ErrTargetBusy means the place asked to slow down. Google does this with many small files. It is
// not a failure of the backup: what was sent stays sent, and it goes on from there.
var ErrTargetBusy = errors.New("the backup place asked to slow down; the backup goes on from where it stopped, by itself")

// limited recognises a provider saying "too fast". Its words have to be looked at before those of
// a full disk: Google's message for it speaks of a quota too.
func limited(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrTargetBusy) {
		return true
	}
	text := strings.ToLower(err.Error())
	for _, sign := range []string{"ratelimitexceeded", "rate_limit_exceeded", "rate limit", "too many requests", "error 429", "http 429"} {
		if strings.Contains(text, sign) {
			return true
		}
	}
	return false
}

// fullError names what went wrong with a target while writing: a disk says it plainly, clouds in
// their own words through rclone.
func fullError(err error) error {
	if err == nil || errors.Is(err, ErrTargetFull) || errors.Is(err, ErrTargetBusy) {
		return err
	}
	if limited(err) {
		return ErrTargetBusy
	}
	text := strings.ToLower(err.Error())
	if errors.Is(err, syscall.ENOSPC) || strings.Contains(text, "quota") || strings.Contains(text, "no space left") {
		return fmt.Errorf("%w: %v", ErrTargetFull, err)
	}
	return err
}
