package desktop

import "golang.org/x/sys/unix"

// bornAt is when what is at p was made on its disk, or notTold.
func bornAt(p string) int64 {
	var st unix.Statx_t
	if unix.Statx(unix.AT_FDCWD, p, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME, &st) != nil || st.Mask&unix.STATX_BTIME == 0 || st.Btime.Sec <= 0 {
		return notTold
	}
	return st.Btime.Sec*1e9 + int64(st.Btime.Nsec)
}
