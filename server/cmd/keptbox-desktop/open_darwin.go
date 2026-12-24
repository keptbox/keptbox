package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>
void keptListen(void);
void keptMenus(void);
void keptChoose(void);
void keptInDock(int on);
void keptSay(const char *title, const char *text);
*/
import "C"

import (
	"os"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"fyne.io/fyne/v2"
)

// endRunning: only the installer for Windows needs it.
var endRunning func() error

// fatal says why the program cannot start, in a small window: one opened from Finder has no console to write to.
func fatal(err error) {
	sayTo(err.Error())
	os.Exit(1)
}

func sayTo(s string) {
	title, text := C.CString("KeptBox"), C.CString(s)
	defer C.free(unsafe.Pointer(title))
	defer C.free(unsafe.Pointer(text))
	C.keptSay(title, text)
}

// openHere opens a file or folder with what macOS opens such with.
func openHere(_ fyne.App, local string) error {
	return exec.Command("/usr/bin/open", local).Run()
}

// inDock: with its window open the program is in the Dock; without it in the menu bar alone.
func inDock(on bool) {
	n := C.int(0)
	if on {
		n = 1
	}
	C.keptInDock(n)
}

var systemAsks struct{ open, quit func() }

// systemAsked has the program show its window when it is opened again, and end when the Mac shuts down or somebody signs out.
func systemAsked(open, quit func()) {
	systemAsks.open, systemAsks.quit = open, quit
	C.keptListen()
	C.keptMenus()
}

// menuWords are the words of the menus GLFW makes.
func menuWords() map[string]string {
	return map[string]string{
		"About KeptBox":      T("About KeptBox"),
		"Services":           T("Services"),
		"Hide KeptBox":       T("Hide KeptBox"),
		"Hide Others":        T("Hide Others"),
		"Show All":           T("Show All"),
		"Quit KeptBox":       T("Quit KeptBox"),
		"Window":             T("Window"),
		"Minimize":           T("Minimize"),
		"Zoom":               T("Zoom"),
		"Bring All to Front": T("Bring All to Front"),
		"Enter Full Screen":  T("Enter Full Screen"),
	}
}

//export keptMenuWord
func keptMenuWord(english *C.char) *C.char {
	if w, ok := menuWords()[C.GoString(english)]; ok {
		return C.CString(w)
	}
	return nil
}

//export keptAsked
func keptAsked(what C.int) {
	if what == 0 {
		systemAsks.open()
	} else {
		systemAsks.quit()
	}
}

var choosing func(folder string)

// chooseLocal lets the person choose a folder of this computer.
func chooseLocal(_ fyne.Window, chosen func(folder string)) {
	if choosing != nil {
		return // its window is open
	}
	choosing = chosen
	C.keptChoose()
}

//export keptChosen
func keptChosen(folder *C.char) {
	f := C.GoString(folder)
	fyne.Do(func() {
		chosen := choosing
		choosing = nil
		if f != "" {
			chosen(f)
		}
	})
}

// lastWait is as long as the end waits for the work going on: a question of the system's that nobody answers holds it for ever, and the
// Mac could not be shut down. What is left half done is found again at the next start, as after a cut.
func lastWait() <-chan time.Time { return time.After(10 * time.Second) }

// notInItsPlace says whether the program runs from the disk image, or from the place macOS gives one that was opened where it was downloaded:
// both are gone the next day, and starting with the computer would start nothing.
func notInItsPlace(program string) bool {
	return strings.HasPrefix(program, "/Volumes/") || strings.Contains(program, "/AppTranslocation/")
}
