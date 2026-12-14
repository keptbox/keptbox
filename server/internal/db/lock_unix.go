//go:build unix

package db

import (
	"errors"
	"os"
	"syscall"
)

// Lock holds the data folder for one process: a running server, or a command that
// must not run beside one. The kernel lets go of it when the process ends, however it
// ends. A file system without locks (some network shares) is no reason to refuse.
func Lock(path string) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o640)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return func() {}, nil
	}
	return func() { f.Close() }, nil
}
