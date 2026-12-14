//go:build !unix && !windows

package desktop

import "io/fs"

// inode is not read on this system: a rename here is a deletion and an addition (the server's trash keeps
// the old one).
func inode(fs.FileInfo) uint64 { return 0 }

func fileID(string) uint64 { return 0 }
