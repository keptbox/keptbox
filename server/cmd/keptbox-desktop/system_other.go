//go:build !darwin

package main

import "time"

// What only macOS asks of a program (open_darwin.go).
func inDock(bool)               {}
func systemAsked(_, _ func())   {}
func notInItsPlace(string) bool { return false }
func sayTo(string)              {}

// lastWait: on Linux folders on demand have to be let go first, however long that takes.
func lastWait() <-chan time.Time { return nil }
