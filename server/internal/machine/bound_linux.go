package machine

import "golang.org/x/sys/unix"

// Bound keeps a program that was just started to so much memory of its own: it is refused more, and ends by itself, where it would
// have taken the whole computer's. Files it maps, such as its libraries, do not count. It also gets no more than two minutes of work: who
// started it stops it long before, unless that one has ended itself.
func Bound(pid int, bytes int64) error {
	if err := unix.Prlimit(pid, unix.RLIMIT_CPU, &unix.Rlimit{Cur: 120, Max: 120}, nil); err != nil {
		return err
	}
	return unix.Prlimit(pid, unix.RLIMIT_DATA, &unix.Rlimit{Cur: uint64(bytes), Max: uint64(bytes)}, nil)
}
