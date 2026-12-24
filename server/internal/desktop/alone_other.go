//go:build !linux && !darwin

package desktop

// Alone has nothing to do here: Listen already lets only one program of a person run.
func Alone(string) (release func(), err error) { return func() {}, nil }
