//go:build windows

package winfs

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A Watcher hears what changes in a folder and in all that is in it, by one handle on the folder itself. One on each
// folder inside, as elsewhere, would keep the person from renaming any that holds another: Windows calls it in use.
type Watcher struct {
	// Changed has the path of what was made, written, renamed (both names) or deleted; the folder watched itself when more
	// changed than could be kept. Closed when the watch ends, also by the folder going away; Close is still to be called.
	Changed <-chan string

	folder, changed, stop windows.Handle
	once                  sync.Once
	stopped               chan struct{}
	ended                 chan struct{}
}

// Watch begins to watch root.
func Watch(root string) (*Watcher, error) {
	p, err := windows.UTF16PtrFromString(long(root))
	if err != nil {
		return nil, err
	}
	w := &Watcher{stopped: make(chan struct{}), ended: make(chan struct{})}
	w.folder, err = windows.CreateFile(p, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, &os.PathError{Op: "watch", Path: root, Err: err}
	}
	for _, e := range []*windows.Handle{&w.changed, &w.stop} {
		if *e, err = windows.CreateEvent(nil, 1, 0, nil); err != nil {
			w.letGo()
			return nil, err
		}
	}
	out := make(chan string, 256)
	w.Changed = out
	began := make(chan error)
	go w.listen(root, out, began)
	if err := <-began; err != nil {
		w.Close()
		return nil, &os.PathError{Op: "watch", Path: root, Err: err}
	}
	return w, nil
}

const watched = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME | windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE

func (w *Watcher) listen(root string, out chan<- string, began chan<- error) {
	defer close(w.ended)
	defer close(out)
	// Windows writes into these while nothing here runs: they stay where they are until it says it is done.
	buf := make([]uint32, 16<<10) // 64 KiB: the most a network drive takes
	var over windows.Overlapped
	over.HEvent = w.changed
	defer runtime.KeepAlive(&over)
	defer runtime.KeepAlive(buf)
	for first := true; ; first = false {
		windows.ResetEvent(w.changed)
		err := windows.ReadDirectoryChanges(w.folder, (*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)*4), true, watched, nil, &over, 0)
		if first {
			began <- err
		}
		if err != nil {
			return
		}
		got, err := windows.WaitForMultipleObjects([]windows.Handle{w.stop, w.changed}, false, windows.INFINITE)
		var n uint32
		if err != nil || got == windows.WAIT_OBJECT_0 {
			windows.CancelIoEx(w.folder, &over)
			windows.GetOverlappedResult(w.folder, &over, &n, true)
			return
		}
		if err := windows.GetOverlappedResult(w.folder, &over, &n, false); err != nil && err != windows.ERROR_NOTIFY_ENUM_DIR {
			return
		}
		if n == 0 { // more than fits: which, nobody knows
			if !w.tell(out, root) {
				return
			}
			continue
		}
		for at := uint32(0); ; {
			info := (*windows.FileNotifyInformation)(unsafe.Pointer(&buf[at/4]))
			name := windows.UTF16ToString(unsafe.Slice(&info.FileName, info.FileNameLength/2))
			if !w.tell(out, filepath.Join(root, name)) {
				return
			}
			if info.NextEntryOffset == 0 {
				break
			}
			at += info.NextEntryOffset
		}
	}
}

func (w *Watcher) tell(out chan<- string, p string) bool {
	select {
	case out <- p:
		return true
	case <-w.stopped:
		return false
	}
}

// Close ends the watch, and waits until the folder is let go.
func (w *Watcher) Close() {
	w.once.Do(func() {
		close(w.stopped)
		windows.SetEvent(w.stop)
		<-w.ended
		w.letGo() // here and not where it ends: the handles are used above
	})
}

func (w *Watcher) letGo() {
	for _, h := range []windows.Handle{w.folder, w.changed, w.stop} {
		if h != 0 {
			windows.CloseHandle(h)
		}
	}
}
