//go:build !windows && !darwin

package desktop

import "io/fs"

// hiddenHere: only a dot hides a file on this system.
var hiddenHere = func(fs.DirEntry) bool { return false }
