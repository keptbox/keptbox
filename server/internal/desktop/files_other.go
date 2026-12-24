//go:build !windows

package desktop

import "os"

// replaceFile puts from in the place of to, in one step.
func replaceFile(from, to string) error { return os.Rename(from, to) }

func hideOwn(string) {} // the dot in front of its name does
