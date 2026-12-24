package desktop

import (
	"io/fs"
	"syscall"
)

// ctime is when anything of a file last changed, its content or its times: no program can put it back.
func ctime(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ctimespec.Nano()
	}
	return 0
}
