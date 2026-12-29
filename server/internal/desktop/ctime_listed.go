//go:build !windows

package desktop

import "io/fs"

// ctimeAt is of the file at p, with what was just read of it.
func ctimeAt(_ string, fi fs.FileInfo) int64 { return ctime(fi) }

// changeTimes gives them while a tree is walked: here a listing has them.
type changeTimes struct{}

func (*changeTimes) of(_ string, fi fs.FileInfo) int64 { return ctime(fi) }
