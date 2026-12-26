//go:build !unix

package update

// alone: the desktop program, the only one that updates itself here, runs once.
func alone(string) (unlock func(), err error) { return func() {}, nil }
