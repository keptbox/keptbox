//go:build windows

package winfs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// ErrHeld is a name another running program holds.
var ErrHeld = errors.New("held by another program")

// What a second program can ask of the first.
const (
	Show = "show" // its window
	Quit = "quit" // to end, so that a new version can take its file's place
)

var calls = []string{Show, Quit}

// One is this program as the only one of its name. A file nobody else can open says so, also to the same person signed
// in twice, and Windows lets go of it whatever way the program ends; events carry what it is asked.
type One struct {
	file   windows.Handle
	events []windows.Handle // one for each of calls
	once   sync.Once
}

// Only takes the name, or ErrHeld.
func Only(name string) (*One, error) {
	p, err := windows.UTF16PtrFromString(long(name))
	if err != nil {
		return nil, err
	}
	file, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return nil, ErrHeld
	}
	if err != nil {
		return nil, err
	}
	o := &One{file: file}
	for _, what := range calls {
		event, err := windows.CreateEvent(nil, 0, 0, eventOf(name, what))
		if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			o.Close()
			return nil, err
		}
		o.events = append(o.events, event)
	}
	return o, nil
}

// Wait waits for a call, at most for d, and answers what was asked, or "".
func (o *One) Wait(d time.Duration) (string, error) {
	got, err := windows.WaitForMultipleObjects(o.events, false, uint32(d.Milliseconds()))
	switch {
	case got == uint32(windows.WAIT_TIMEOUT):
		return "", nil
	case int(got-windows.WAIT_OBJECT_0) < len(calls):
		return calls[got-windows.WAIT_OBJECT_0], nil
	}
	return "", err
}

// Close lets the name go.
func (o *One) Close() error {
	o.once.Do(func() {
		for _, e := range o.events {
			windows.CloseHandle(e)
		}
		windows.CloseHandle(o.file)
	})
	return nil
}

// Call asks the program that holds the name for what.
func Call(name, what string) error {
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, eventOf(name, what))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	return windows.SetEvent(event)
}

// End has the program that holds the name end, and waits until it has, at most for d. None running is as good.
func End(name string, d time.Duration) error {
	for until := time.Now().Add(d); ; time.Sleep(50 * time.Millisecond) {
		one, err := Only(name)
		if err == nil {
			return one.Close()
		}
		if errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil // never started here
		}
		if !errors.Is(err, ErrHeld) || time.Now().After(until) {
			return err
		}
		Call(name, Quit) // each time: it may have been about to begin
	}
}

// eventOf is an event's name: it cannot hold a path.
func eventOf(name, what string) *uint16 {
	sum := sha256.Sum256([]byte(strings.ToLower(name)))
	p, _ := windows.UTF16PtrFromString(`Local\KeptBox-` + what + "-" + hex.EncodeToString(sum[:8]))
	return p
}
