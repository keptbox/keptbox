//go:build !linux

package backup

import "os"

// writeOut has the disk under root write down all it was given (settle_linux.go). Here nothing can be asked of a whole disk.
var writeOut = func(root *os.Root) error { return nil }
