package desktop

import (
	"os"
	"syscall"
)

// bornAt is when what is at p was made on its disk, or notTold.
func bornAt(p string) int64 {
	if fi, err := os.Lstat(p); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Birthtimespec.Sec > 0 {
			return st.Birthtimespec.Nano()
		}
	}
	return notTold
}
