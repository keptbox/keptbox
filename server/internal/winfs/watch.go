//go:build windows

package winfs

import (
	"encoding/binary"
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
	// Windows writes into these while nothing here runs, until it says it is done. Here and not in listen: Go keeps what
	// a function alone uses on its stack, also 64 KiB, and moves that when the stack grows, with Windows writing on into
	// what was there.
	buf     [16 << 10]uint32 // 64 KiB: the most a network drive takes
	over    windows.Overlapped
	once    sync.Once
	stopped chan struct{}
	ended   chan struct{}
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
	buf, over := w.buf[:], &w.over
	over.HEvent = w.changed
	defer runtime.KeepAlive(w)
	for first := true; ; first = false {
		windows.ResetEvent(w.changed)
		err := windows.ReadDirectoryChanges(w.folder, (*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)*4), true, watched, nil, over, 0)
		if first {
			began <- err
		}
		if err != nil {
			return
		}
		got, err := windows.WaitForMultipleObjects([]windows.Handle{w.stop, w.changed}, false, windows.INFINITE)
		var n uint32
		if err != nil || got == windows.WAIT_OBJECT_0 {
			windows.CancelIoEx(w.folder, over)
			windows.GetOverlappedResult(w.folder, over, &n, true)
			return
		}
		if err := windows.GetOverlappedResult(w.folder, over, &n, false); err != nil && err != windows.ERROR_NOTIFY_ENUM_DIR {
			return
		}
		if n == 0 { // more than fits: which, nobody knows
			if !w.tell(out, root) {
				return
			}
			continue
		}
		names, whole := changedNames(unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(buf)*4)[:min(int(n), len(buf)*4)])
		for _, name := range names {
			if !w.tell(out, filepath.Join(root, name)) {
				return
			}
		}
		if !whole && !w.tell(out, root) {
			return
		}
	}
}

// changedNames reads what Windows wrote: one entry after another, each with how far the next is, what happened, how
// long the name is, and the name. Windows begins each at a multiple of four bytes; Wine does not, so nothing is made of
// that. whole is false when an entry does not fit in what came: then what is in the folder is to be looked at anew.
func changedNames(b []byte) (names []string, whole bool) {
	const head = 12
	for {
		if len(b) < head {
			return names, false
		}
		next, size := binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[8:])
		if uint64(size) > uint64(len(b)-head) {
			return names, false
		}
		name := make([]uint16, size/2)
		for i := range name {
			name[i] = binary.LittleEndian.Uint16(b[head+2*i:])
		}
		names = append(names, windows.UTF16ToString(name))
		if next == 0 {
			return names, true
		}
		if next < head || uint64(next) >= uint64(len(b)) {
			return names, false
		}
		b = b[next:]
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
