//go:build !linux && !darwin && !windows

package desktop

import "io/fs"

// ctime is not read on this system: size and time tell.
func ctime(fs.FileInfo) int64 { return 0 }
