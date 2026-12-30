package drive

import (
	"os"

	"golang.org/x/sys/unix"
)

// hasRoom asks the file system for size bytes for f and gives them back. Without writing them this says whether there are so many left of a quota.
// One that cannot be asked is taken at the word of its numbers.
func hasRoom(f *os.File, size int64) error {
	if err := unix.Fallocate(int(f.Fd()), 0, 0, size); isFull(err) {
		return err
	} else if err != nil {
		return nil
	}
	return f.Truncate(0)
}
