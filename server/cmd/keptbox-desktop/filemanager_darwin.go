package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework FinderSync
#include <stdlib.h>
int keptSidebar(const char *path, int on);
int keptFinderAllowed(void);
void keptFinderAsk(void);
*/
import "C"

import (
	"fmt"
	"time"
	"unsafe"

	"fyne.io/fyne/v2"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// The Finder (ADR 0091): a sign on each file, from the small program inside this one (desktop/macos/finder), and the sidebar.

func inFinder(folder string, on bool) error {
	path := C.CString(folder)
	defer C.free(unsafe.Pointer(path))
	n := C.int(0)
	if on {
		n = 1
	}
	if C.keptSidebar(path, n) == 0 {
		return fmt.Errorf(T("The Finder did not change its sidebar for %s"), folder)
	}
	return nil
}

func sidebar() (desktop.Sidebar, bool) {
	return desktop.Sidebar{
		Put:  func(f string) error { return inFinder(f, true) },
		Take: func(f string) error { return inFinder(f, false) },
	}, true
}

const canMark = true

// allowMarks has the person let the program into the Finder, where macOS wants that, and says so until they have.
func (u *ui) allowMarks(on, ask bool, say func(string)) error {
	if !on || C.keptFinderAllowed() != 0 {
		say("")
		return nil
	}
	say(T("Turn KeptBox on in System Settings, under Login Items & Extensions. Then the Finder marks your files."))
	if ask {
		C.keptFinderAsk()
	}
	go func() {
		for range 300 { // ten minutes: longer than anybody looks for it
			time.Sleep(2 * time.Second)
			if u.over.Load() || !u.c.Settings().InFileManager {
				return
			}
			if C.keptFinderAllowed() != 0 {
				fyne.Do(func() { say("") })
				return
			}
		}
	}()
	return nil
}

func explorerWords(string) (error, bool) { return nil, false }
