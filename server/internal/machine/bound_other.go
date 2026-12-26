//go:build !linux

package machine

// Bound does nothing where one program cannot put a bound on another: a server runs on Linux.
func Bound(int, int64) error { return nil }
