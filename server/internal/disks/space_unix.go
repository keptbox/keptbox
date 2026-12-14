//go:build unix

package disks

import "golang.org/x/sys/unix"

func space(path string) (free, total int64, ok bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), int64(st.Blocks) * int64(st.Bsize), true
}

// canWrite asks without writing: this is answered before anyone has signed in.
func canWrite(path string) bool { return unix.Access(path, unix.W_OK) == nil }
