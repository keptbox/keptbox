//go:build !unix

package drive

import "io/fs"

// inode is not available on this platform; moves made outside KeptBox
// are then seen as delete + create.
func inode(fs.FileInfo) uint64 { return 0 }

func sameDevice(string, string) bool { return true }
