package watch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func begin(t *testing.T, root string, pass func(string) bool) *Tree {
	t.Helper()
	w, err := Watch(root, pass)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	for e := range w.Events() {
		if e.Kind == Walked {
			return w
		}
	}
	t.Fatal("ended before every folder was watched")
	return nil
}

func must(t *testing.T, errs ...error) {
	t.Helper()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// told waits for a change at path.
func told(t *testing.T, w *Tree, path string) {
	t.Helper()
	until(t, w, func(e Event) bool { return e.Kind == Changed && e.Path == path }, "a change at "+path)
}

func until(t *testing.T, w *Tree, is func(Event) bool, what string) {
	t.Helper()
	late := time.After(3 * time.Second)
	for {
		select {
		case e, ok := <-w.Events():
			if !ok {
				t.Fatal("ended before " + what)
			}
			if is(e) {
				return
			}
		case <-late:
			t.Fatal("not told: " + what)
		}
	}
}

// quiet reads what is still on its way, and gives the paths.
func quiet(w *Tree) string {
	var got []string
	for {
		select {
		case e, ok := <-w.Events():
			if !ok {
				return strings.Join(got, "\n")
			}
			got = append(got, e.Path)
		case <-time.After(150 * time.Millisecond):
			return strings.Join(got, "\n")
		}
	}
}

func write(path string) error { return os.WriteFile(path, []byte("x"), 0o640) }

func TestTellsWhatChangesAtAnyDepth(t *testing.T) {
	root := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(root, "a", "b"), 0o750))
	w := begin(t, root, nil)
	if !w.Whole() || w.Folders() != 3 {
		t.Fatalf("whole %v, %d folders", w.Whole(), w.Folders())
	}
	f := filepath.Join(root, "a", "b", "f")
	must(t, write(f))
	told(t, w, f)
	quiet(w)
	now := time.Now().Add(-time.Hour)
	must(t, os.Chtimes(f, now, now))
	told(t, w, f)
	must(t, os.Remove(f))
	told(t, w, f)
}

func TestFoldersMadeLaterAreWatchedToo(t *testing.T) {
	root := t.TempDir()
	w := begin(t, root, nil)
	must(t, os.MkdirAll(filepath.Join(root, "new", "in", "it"), 0o750))
	quiet(w)
	f := filepath.Join(root, "new", "in", "it", "f")
	must(t, write(f))
	told(t, w, f)
	must(t, os.RemoveAll(filepath.Join(root, "new")))
	quiet(w)
	if w.Folders() != 1 || !w.Whole() {
		t.Fatalf("%d folders left, whole %v", w.Folders(), w.Whole())
	}
}

// A renamed folder stays watched, by its new name, and so does everything in it; the name it had may be taken by another.
func TestARenamedFolderStaysWatched(t *testing.T) {
	root := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(root, "old", "sub"), 0o750))
	w := begin(t, root, nil)
	must(t, os.Rename(filepath.Join(root, "old"), filepath.Join(root, "new")), os.MkdirAll(filepath.Join(root, "old", "sub"), 0o750))
	quiet(w)
	for _, p := range []string{"new/f", "new/sub/f", "old/f", "old/sub/f"} {
		p = filepath.Join(root, p)
		must(t, write(p))
		told(t, w, p)
	}
	if !w.Whole() || w.Folders() != 5 {
		t.Fatalf("whole %v, %d folders", w.Whole(), w.Folders())
	}
}

func TestAFolderMovedAwayIsLetGo(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	must(t, os.MkdirAll(filepath.Join(root, "a", "sub"), 0o750))
	w := begin(t, root, nil)
	must(t, os.Rename(filepath.Join(root, "a"), filepath.Join(out, "a")))
	quiet(w)
	must(t, write(filepath.Join(out, "a", "sub", "f")), write(filepath.Join(root, "here")))
	if got := quiet(w); strings.Contains(got, "sub") {
		t.Fatalf("still told of it: %s", got)
	}
	if w.Folders() != 1 {
		t.Fatalf("%d folders", w.Folders())
	}
	must(t, os.Rename(filepath.Join(out, "a"), filepath.Join(root, "back")))
	quiet(w)
	f := filepath.Join(root, "back", "sub", "g")
	must(t, write(f))
	told(t, w, f)
}

func TestWhatIsPassedOverIsNotToldOf(t *testing.T) {
	root := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(root, ".own", "x"), 0o750), os.Mkdir(filepath.Join(root, "a"), 0o750))
	w := begin(t, root, func(p string) bool { return filepath.Base(p) == ".own" })
	must(t, write(filepath.Join(root, ".own", "x", "f")), os.Chmod(filepath.Join(root, ".own"), 0o700))
	if got := quiet(w); got != "" {
		t.Fatalf("told of %s", got)
	}
	// What comes out of it is.
	must(t, os.Rename(filepath.Join(root, ".own", "x", "f"), filepath.Join(root, "a", "f")))
	told(t, w, filepath.Join(root, "a", "f"))
	must(t, os.Rename(filepath.Join(root, ".own", "x"), filepath.Join(root, "x")))
	quiet(w)
	must(t, write(filepath.Join(root, "x", "g")))
	told(t, w, filepath.Join(root, "x", "g"))
}

func TestAFileBeingWrittenIsOneChange(t *testing.T) {
	root := t.TempDir()
	must(t, write(filepath.Join(root, "f")))
	w := begin(t, root, nil)
	f, err := os.OpenFile(filepath.Join(root, "f"), os.O_WRONLY, 0)
	must(t, err)
	for range 50 {
		f.WriteString("more")
	}
	if got := quiet(w); got != "" {
		t.Fatalf("told while it was being written: %s", got)
	}
	f.Close()
	if got := quiet(w); got != filepath.Join(root, "f") {
		t.Fatalf("got %q", got)
	}
}

func TestTheFolderItselfGoingIsTold(t *testing.T) {
	for name, act := range map[string]func(string) error{"deleted": os.Remove, "renamed": func(p string) error { return os.Rename(p, p+"-away") }} {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "disk")
			must(t, os.Mkdir(root, 0o750))
			w := begin(t, root, nil)
			must(t, act(root))
			until(t, w, func(e Event) bool { return e.Kind == Gone }, "that it is gone")
			if w.Whole() {
				t.Fatal("whole, without the folder")
			}
		})
	}
}

// A folder only the system may read (lost+found) is in no scan either, so it does not call for one.
func TestAFolderThatMayNotBeRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may read everything")
	}
	root := t.TempDir()
	shut := filepath.Join(root, "lost+found")
	must(t, os.MkdirAll(filepath.Join(shut, "in"), 0o750), os.Chmod(shut, 0))
	t.Cleanup(func() { os.Chmod(shut, 0o750) })
	w := begin(t, root, nil)
	if !w.Whole() || w.Folders() != 1 {
		t.Fatalf("whole %v, %d folders", w.Whole(), w.Folders())
	}
	must(t, os.Chmod(shut, 0o750))
	quiet(w)
	f := filepath.Join(shut, "in", "f")
	must(t, write(f))
	told(t, w, f)
}

func TestFoldersThatChangePlacesAreNotTrusted(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	must(t, os.Mkdir(a, 0o750), os.Mkdir(b, 0o750))
	w := begin(t, root, nil)
	if err := unix.Renameat2(unix.AT_FDCWD, a, unix.AT_FDCWD, b, unix.RENAME_EXCHANGE); err != nil {
		t.Skip(err)
	}
	quiet(w)
	if w.Whole() {
		t.Fatal("still says that it sees everything")
	}
}

func TestCloseEndsTheEvents(t *testing.T) {
	w := begin(t, t.TempDir(), nil)
	w.Close()
	w.Close()
	select {
	case _, ok := <-w.Events():
		if ok {
			t.Fatal("an event after the end")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("does not end")
	}
	if _, err := Watch(filepath.Join(t.TempDir(), "none"), nil); err == nil {
		t.Fatal("watches a folder that is not there")
	}
}

// Many folders made, renamed and removed at once, then: nothing is missed, and nothing is kept.
func TestABusyTree(t *testing.T) {
	root := t.TempDir()
	w := begin(t, root, nil)
	go func() {
		for i := range 300 {
			p := filepath.Join(root, "d"+string(rune('a'+i%7)))
			os.MkdirAll(filepath.Join(p, "x", "y"), 0o750)
			os.Rename(p, p+"-moved")
			os.RemoveAll(p + "-moved")
		}
		os.MkdirAll(filepath.Join(root, "last", "x"), 0o750)
	}()
	until(t, w, func(e Event) bool { return e.Path == filepath.Join(root, "last") }, "the last folder")
	quiet(w)
	f := filepath.Join(root, "last", "x", "f")
	must(t, write(f))
	told(t, w, f)
	if w.Whole() && w.Folders() != 3 {
		t.Fatalf("%d folders", w.Folders())
	}
}

func TestTheKernelsLimit(t *testing.T) {
	n := 0
	addWatch = func(fd int, path string, mask uint32) (int, error) {
		if n++; n > 2 {
			return -1, unix.ENOSPC
		}
		return unix.InotifyAddWatch(fd, path, mask)
	}
	t.Cleanup(func() { addWatch = unix.InotifyAddWatch })
	root := t.TempDir()
	must(t, os.Mkdir(filepath.Join(root, "a"), 0o750), os.Mkdir(filepath.Join(root, "b"), 0o750), os.Mkdir(filepath.Join(root, "c"), 0o750))
	w := begin(t, root, nil)
	if w.Whole() || n != 3 {
		t.Fatalf("whole %v after %d tries", w.Whole(), n)
	}
}

// A new folder is told of when everything in it is watched: whoever looks after that misses nothing.
func TestANewFolderIsToldOfOnceItIsWatched(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	must(t, os.MkdirAll(filepath.Join(out, "new", "deep"), 0o750))
	go_ := make(chan struct{})
	addWatch = func(fd int, path string, mask uint32) (int, error) {
		if filepath.Base(path) == "deep" {
			<-go_
		}
		return unix.InotifyAddWatch(fd, path, mask)
	}
	w := begin(t, root, nil)
	t.Cleanup(func() { w.Close(); addWatch = unix.InotifyAddWatch })
	must(t, os.Rename(filepath.Join(out, "new"), filepath.Join(root, "new")))
	if got := quiet(w); got != "" {
		close(go_)
		t.Fatalf("told before it is watched: %s", got)
	}
	close(go_)
	told(t, w, filepath.Join(root, "new"))
	f := filepath.Join(root, "new", "deep", "f")
	must(t, write(f))
	told(t, w, f)
}
