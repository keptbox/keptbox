//go:build darwin && cgo

// Package macfs is what the desktop program asks of macOS itself (ADR 0087).
package macfs

/*
#cgo LDFLAGS: -framework CoreServices
#include "watch.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/cgo"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// Watcher hears what changes in a folder and in everything under it, by one stream of the system's (FSEvents). A handle on each
// file, the other way macOS has, runs out in a folder of many thousands.
type Watcher struct {
	// Changed is told each path; the folder itself when more changed than could be said. Closed once the folder is gone.
	Changed <-chan string

	root, real string // as it was asked for, and with the links on the way to it followed: the system says the second
	heard      chan string
	stop       chan struct{}
	once       sync.Once
	is         os.FileInfo // the folder itself: another in its place is not it
	handle     cgo.Handle
	stream     *C.macfsStream
}

// Watch begins to watch the folder at root.
func Watch(root string) (*Watcher, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(real)
	if err != nil {
		return nil, err
	} else if !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", root)
	}
	out := make(chan string)
	w := &Watcher{Changed: out, root: root, real: real, heard: make(chan string, 256), stop: make(chan struct{}), is: fi}
	w.handle = cgo.NewHandle(w)
	name := C.CString(real)
	defer C.free(unsafe.Pointer(name))
	if w.stream = C.macfsStart(name, C.uintptr_t(w.handle)); w.stream == nil {
		w.handle.Delete()
		return nil, errors.New("macOS does not tell of changes in " + root)
	}
	go w.tell(out)
	return w, nil
}

// lookEvery is how often the folder is looked for.
const lookEvery = time.Second

// tell passes on what is heard, until the folder is gone (renamed, deleted, its disk taken out: who listens begins again once it is
// there) or nobody listens any more.
func (w *Watcher) tell(out chan<- string) {
	defer close(out)
	say := func(p string) bool {
		select {
		case out <- p:
			return true
		case <-w.stop:
			return false
		}
	}
	look := time.NewTicker(lookEvery)
	defer look.Stop()
	for {
		select {
		case p := <-w.heard:
			if !say(p) {
				return
			}
		case <-look.C:
			if fi, err := os.Stat(w.root); err == nil && os.SameFile(fi, w.is) {
				continue
			}
			for { // what was heard before it went
				select {
				case p := <-w.heard:
					if !say(p) {
						return
					}
				default:
					say(w.root)
					return
				}
			}
		case <-w.stop:
			return
		}
	}
}

// Close ends it.
func (w *Watcher) Close() {
	w.once.Do(func() {
		close(w.stop)
		C.macfsStop(w.stream)
		w.handle.Delete()
	})
}

const tooMuch = C.kFSEventStreamEventFlagMustScanSubDirs | C.kFSEventStreamEventFlagUserDropped | C.kFSEventStreamEventFlagKernelDropped

//export macfsHeard
func macfsHeard(handle C.uintptr_t, n C.size_t, paths **C.char, flags *C.uint32_t) {
	w := cgo.Handle(handle).Value().(*Watcher)
	names, marks := unsafe.Slice(paths, n), unsafe.Slice(flags, n)
	for i := range names {
		p := w.root
		if marks[i]&tooMuch == 0 {
			if rest, in := strings.CutPrefix(C.GoString(names[i]), w.real); in && (rest == "" || rest[0] == '/') {
				p = w.root + rest
			}
		}
		select {
		case w.heard <- p:
		case <-w.stop:
			return
		}
	}
}
