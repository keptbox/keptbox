//go:build linux || darwin

package desktop

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"syscall"
)

// Alone holds the settings for this program until release (never nil), or answers ErrRunning when another KeptBox holds them: two would
// sync the same folders at once. The socket (Listen) tells it too, and can ask the other to show its window, but it
// cannot be made everywhere: its path is at most 103 bytes on macOS, and Linux needs a runtime folder. The system lets go of the lock
// when a program ends, however it ended.
func Alone(settings string) (release func(), err error) {
	release = func() {}
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		return release, err
	}
	f, err := os.OpenFile(settings+".lock", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return release, err
	}
	switch err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); {
	case errors.Is(err, syscall.EWOULDBLOCK):
		f.Close()
		return release, ErrRunning
	case err != nil: // a home folder on a network that has no locks: the socket is all there is
		log.Printf("no lock on the settings: %v", err)
	}
	return func() { f.Close() }, nil
}
