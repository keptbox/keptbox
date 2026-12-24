//go:build windows

// Package winfs is what the desktop program asks of Windows that Go's own library does not give: renames that never
// write over a file, the room on a disk, and one running program a person. Apart from internal/desktop, whose tests need
// the server, so that its tests run on Windows.
package winfs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// Move renames from to to, unless something has that name: Windows looks and renames in one step, so nothing that
// arrives in between is written over.
func Move(from, to string) error { return move(from, to, 0) }

// Replace renames from to to, in the place of the file there.
func Replace(from, to string) error { return move(from, to, windows.MOVEFILE_REPLACE_EXISTING) }

func move(from, to string, how uint32) error {
	f, err := windows.UTF16PtrFromString(long(from))
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	t, err := windows.UTF16PtrFromString(long(to))
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	// A virus scanner or the search opens each new file for a moment, and Windows moves no open file.
	for wait := 10 * time.Millisecond; ; wait *= 2 {
		err = windows.MoveFileEx(f, t, how|windows.MOVEFILE_WRITE_THROUGH)
		if err == nil {
			return nil
		}
		if wait > time.Second || !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
		}
		time.Sleep(wait)
	}
}

// long is the form of a path that may be longer than 260 characters.
func long(p string) string {
	if len(p) < 240 || strings.HasPrefix(p, `\\?\`) || !filepath.IsAbs(p) {
		return p
	}
	p = filepath.Clean(p)
	if rest, ok := strings.CutPrefix(p, `\\`); ok {
		return `\\?\UNC\` + rest
	}
	return `\\?\` + p
}

// Space is the room left for this person on the disk of a folder, and the disk's size.
func Space(dir string) (free, total int64, err error) {
	p, err := windows.UTF16PtrFromString(long(dir))
	if err != nil {
		return 0, 0, err
	}
	var mine, all, rest uint64
	if err := windows.GetDiskFreeSpaceEx(p, &mine, &all, &rest); err != nil {
		return 0, 0, &os.PathError{Op: "space", Path: dir, Err: err}
	}
	return int64(mine), int64(all), nil
}

// Hide has Explorer leave a file or folder out, as a name that begins with a dot does elsewhere.
func Hide(name string) error {
	p, err := windows.UTF16PtrFromString(long(name))
	if err != nil {
		return err
	}
	a, err := windows.GetFileAttributes(p)
	if err != nil {
		return &os.PathError{Op: "hide", Path: name, Err: err}
	}
	if a&windows.FILE_ATTRIBUTE_HIDDEN != 0 {
		return nil
	}
	return windows.SetFileAttributes(p, a|windows.FILE_ATTRIBUTE_HIDDEN)
}

// OpenWith has Windows open a file or folder with what it opens such with.
func OpenWith(name string) error {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, p, nil, nil, windows.SW_SHOWNORMAL)
}

var allowForeground = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// LetForward lets another program bring its window to the front, which Windows allows only the one the person is using.
func LetForward() { allowForeground.Call(uintptr(^uint32(0))) }

// Say shows a line in a small window with a button, and waits for it.
func Say(title, line string) {
	t, _ := windows.UTF16PtrFromString(title)
	l, _ := windows.UTF16PtrFromString(line)
	windows.MessageBox(0, l, t, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}
