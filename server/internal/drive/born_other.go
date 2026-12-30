//go:build !linux

package drive

import "time"

func born(string) (time.Time, bool) { return time.Time{}, false }
