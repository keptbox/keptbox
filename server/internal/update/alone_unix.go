//go:build unix

package update

import (
	"errors"
	"os"
	"syscall"
)

// alone keeps a second update of the binary in dir out until unlock. It locks the folder itself, so no file is left behind.
func alone(dir string) (unlock func(), err error) {
	f, err := os.Open(dir)
	if err != nil { // what needs the folder says what is wrong with it
		return func() {}, nil
	}
	switch err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); {
	case errors.Is(err, syscall.EWOULDBLOCK):
		f.Close()
		return nil, ErrBusy
	case err != nil: // a file system without locks: as before
		f.Close()
		return func() {}, nil
	}
	return func() { f.Close() }, nil
}
