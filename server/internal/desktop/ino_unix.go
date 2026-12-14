//go:build unix

package desktop

import (
	"io/fs"
	"os"
	"syscall"
)

// inode identifies a file on this computer across renames.
func inode(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino)
	}
	return 0
}

// fileID is the inode of the file at path, or 0.
func fileID(path string) uint64 {
	fi, err := os.Lstat(path)
	if err != nil {
		return 0
	}
	return inode(fi)
}
