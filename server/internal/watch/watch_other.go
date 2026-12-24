//go:build !linux

package watch

type system struct{}

// Watch is for Linux, where servers run; elsewhere the frequent scan finds what changed.
func Watch(string, func(string) bool) (*Tree, error) { return nil, ErrUnsupported }

func (t *Tree) Close() {}
