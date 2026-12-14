//go:build !linux

package main

import "time"

var started = time.Now()

// sinceBoot goes on at the same pace whatever the clock on the wall is set to.
func sinceBoot() time.Duration { return time.Since(started) }
