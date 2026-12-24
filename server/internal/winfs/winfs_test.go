//go:build windows

package winfs

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func write(t *testing.T, name, what string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(what), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// held keeps a file open the way a virus scanner or an office program does: nobody else may read, write or move it.
func held(t *testing.T, name string) windows.Handle {
	t.Helper()
	p, _ := windows.UTF16PtrFromString(name)
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestMoveNeverWritesOver(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "yeni.txt"), filepath.Join(dir, "Belge ğüş.txt")
	write(t, from, "new")
	write(t, to, "theirs")
	if err := Move(from, to); !errors.Is(err, fs.ErrExist) {
		t.Fatal("a file in the way:", err)
	}
	// Another case of the letters is the same file here.
	if err := Move(from, filepath.Join(dir, "BELGE ğüş.TXT")); !errors.Is(err, fs.ErrExist) {
		t.Fatal("a file in the way by other letters:", err)
	}
	if read(t, from) != "new" || read(t, to) != "theirs" {
		t.Fatal("a refused move changed a file")
	}
	folder := filepath.Join(dir, "folder")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Move(from, folder); !errors.Is(err, fs.ErrExist) {
		t.Fatal("a folder in the way:", err)
	}
	if err := Move(folder, to); !errors.Is(err, fs.ErrExist) {
		t.Fatal("a folder onto a file:", err)
	}
	if err := Move(from, filepath.Join(folder, "in.txt")); err != nil || read(t, filepath.Join(folder, "in.txt")) != "new" {
		t.Fatal("a free name:", err)
	}
	if err := Move(filepath.Join(dir, "none"), filepath.Join(dir, "x")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("nothing to move:", err)
	}
}

// A file only looked at for a moment, as a virus scanner does with every new one, is waited for; one held on is given up.
func TestMoveWaitsForAMoment(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, from, "x")
	h := held(t, from)
	time.AfterFunc(150*time.Millisecond, func() { windows.CloseHandle(h) })
	if err := Move(from, to); err != nil || read(t, to) != "x" {
		t.Fatal(err)
	}
	h = held(t, to)
	defer windows.CloseHandle(h)
	began := time.Now()
	if err := Move(to, from); err == nil || time.Since(began) > 5*time.Second {
		t.Fatal("a file held on:", err, time.Since(began))
	}
	if _, err := os.Lstat(from); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("moved after all:", err)
	}
}

func TestReplace(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "state.new"), filepath.Join(dir, "state")
	write(t, from, "1")
	if err := Replace(from, to); err != nil || read(t, to) != "1" {
		t.Fatal(err)
	}
	write(t, from, "2")
	h := held(t, to)
	time.AfterFunc(150*time.Millisecond, func() { windows.CloseHandle(h) })
	if err := Replace(from, to); err != nil || read(t, to) != "2" {
		t.Fatal(err)
	}
}

// More than the 260 characters old programs stop at.
func TestLongPaths(t *testing.T) {
	dir := t.TempDir()
	for range 8 {
		dir = filepath.Join(dir, strings.Repeat("uzun ", 9)+"ad")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	from, to := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, from, "x")
	if err := Move(from, to); err != nil || read(t, to) != "x" {
		t.Fatal(len(to), err)
	}
	write(t, from, "y")
	if err := Replace(from, to); err != nil || read(t, to) != "y" {
		t.Fatal(err)
	}
	if free, total, err := Space(dir); err != nil || free <= 0 || total < free {
		t.Fatal(free, total, err)
	}
}

func TestSpace(t *testing.T) {
	free, total, err := Space(t.TempDir())
	if err != nil || free <= 0 || total < free {
		t.Fatal(free, total, err)
	}
	if _, _, err := Space(`Q:\none`); err == nil {
		t.Fatal("a disk that is not there has room")
	}
}

func TestHide(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".keptbox")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Hide(dir); err != nil {
		t.Fatal(err)
	}
	p, _ := windows.UTF16PtrFromString(dir)
	if a, err := windows.GetFileAttributes(p); err != nil || a&windows.FILE_ATTRIBUTE_HIDDEN == 0 || a&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		t.Fatal(a, err)
	}
	if err := Hide(filepath.Join(dir, "none")); err == nil {
		t.Fatal("hid what is not there")
	}
}

// One KeptBox a person: the second learns of the first, and asks it to show itself.
func TestOnlyOne(t *testing.T) {
	name := filepath.Join(t.TempDir(), "running")
	first, err := Only(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Only(name); !errors.Is(err, ErrHeld) {
		t.Fatal("a second one:", err)
	}
	if asked, err := first.Wait(10 * time.Millisecond); asked != "" || err != nil {
		t.Fatal("nobody asked:", asked, err)
	}
	for _, what := range []string{Show, Quit, Show} {
		if err := Call(name, what); err != nil {
			t.Fatal(err)
		}
		if asked, err := first.Wait(2 * time.Second); asked != what || err != nil {
			t.Fatal("asked", what, ":", asked, err)
		}
		if asked, _ := first.Wait(10 * time.Millisecond); asked != "" {
			t.Fatal("one call was heard twice")
		}
	}
	first.Close()
	first.Close()
	if err := Call(name, Show); err == nil {
		t.Fatal("called one that has ended")
	}
	again, err := Only(name)
	if err != nil {
		t.Fatal("after the first ended:", err)
	}
	again.Close()
}

// The installer has the running program end before it takes its place.
func TestEnd(t *testing.T) {
	name := filepath.Join(t.TempDir(), "running")
	if err := End(filepath.Join(filepath.Dir(name), "never", "running"), time.Second); err != nil {
		t.Fatal("never started:", err)
	}
	if err := End(name, time.Second); err != nil {
		t.Fatal("not running:", err)
	}
	one, err := Only(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := End(name, 200*time.Millisecond); !errors.Is(err, ErrHeld) {
		t.Fatal("one that does not end:", err)
	}
	go func() {
		for {
			if asked, _ := one.Wait(time.Second); asked == Quit {
				time.Sleep(100 * time.Millisecond)
				one.Close()
				return
			}
		}
	}()
	if err := End(name, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	again, err := Only(name)
	if err != nil {
		t.Fatal("after it ended:", err)
	}
	again.Close()
}

func TestWatch(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "b", "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	w, err := Watch(root)
	if err != nil {
		t.Fatal(err)
	}
	hear := func(want string) {
		t.Helper()
		var heard []string
		for end := time.After(10 * time.Second); ; {
			select {
			case p := <-w.Changed:
				heard = append(heard, p)
				if p == want || p == root && wine() { // "look at all of it": what Wine says of a rename
					return
				}
			case <-end:
				t.Fatalf("not heard: %s\nbut: %q", want, heard)
			}
		}
	}
	write := func(rel ...string) string {
		t.Helper()
		p := filepath.Join(append([]string{root}, rel...)...)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	hear(write("top.txt"))
	if wine() {
		t.Log("Wine tells nothing of folders that were there before the watch: not tried")
	} else {
		hear(write("a", "b", "c", "ağustos.txt"))
	}
	// While it watches, a folder that holds folders can be renamed, and what is in it is heard under the new name.
	if err := os.Rename(filepath.Join(root, "a"), filepath.Join(root, "new")); err != nil {
		t.Fatalf("the watch holds the folder: %v", err)
	}
	hear(filepath.Join(root, "new"))
	if !wine() {
		hear(write("new", "b", "c", "eylül.txt"))
	}
	if err := os.Mkdir(filepath.Join(root, "made"), 0o755); err != nil {
		t.Fatal(err)
	}
	hear(filepath.Join(root, "made"))
	made := write("made", "x.txt")
	hear(made)
	if err := os.Remove(made); err != nil {
		t.Fatal(err)
	}
	hear(made)
	w.Close()
	w.Close()
	for range w.Changed { // ends
	}
	if _, err := Watch(filepath.Join(root, "nothing")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

// Nobody reads, and more happens than Windows keeps: the folder itself is named, as "look at all of it".
func TestWatchTooMuch(t *testing.T) {
	root := t.TempDir()
	w, err := Watch(root)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	name := strings.Repeat("a long name ", 12)
	for i := range 3000 {
		if err := os.WriteFile(filepath.Join(root, name+strconv.Itoa(i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	heard, end := 0, time.After(20*time.Second)
	for {
		select {
		case p := <-w.Changed:
			heard++
			if p == root || strings.HasSuffix(p, name+"2999") {
				return // either all of it was kept, or it is said that not all was
			}
		case <-end:
			t.Fatalf("the last one was neither heard nor said to be missed, after %d", heard)
		}
	}
}

// wine says whether this is Wine and not Windows.
func wine() bool {
	return windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil
}

// Windows writes what changed into memory of the watch while the program does other things. That memory lay on a
// goroutine's stack, which Go moves when it grows: Windows then wrote into what had become something else's, and the
// program fell or read nonsense (seen under Wine, 2026-12-24).
func TestWhatWindowsWritesIntoStaysWhereItIs(t *testing.T) {
	for range 60 {
		root := t.TempDir()
		w, err := Watch(root)
		if err != nil {
			t.Fatal(err)
		}
		heard := make(chan int)
		go func() {
			n := 0
			for p := range w.Changed {
				if p != root && filepath.Dir(p) != root {
					t.Errorf("not a name in the folder: %q", p)
				}
				n++
			}
			heard <- n
		}()
		for i := range 40 {
			if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("a file with a longer name %d", i)), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if i%8 == 0 {
				runtime.GC() // stacks are made smaller, and moved, at this
			}
		}
		w.Close()
		<-heard
	}
}

func TestWhatChangedIsReadAsItCame(t *testing.T) {
	entry := func(next uint32, name string) []byte {
		u, _ := windows.UTF16FromString(name)
		u = u[:len(u)-1]
		b := binary.LittleEndian.AppendUint32(nil, next)
		b = binary.LittleEndian.AppendUint32(b, 1)
		b = binary.LittleEndian.AppendUint32(b, uint32(2*len(u)))
		for _, c := range u {
			b = binary.LittleEndian.AppendUint16(b, c)
		}
		return b
	}
	for _, c := range []struct {
		what  string
		in    []byte
		names string
		whole bool
	}{
		{"as Windows has it, at multiples of four", slices.Concat(entry(16, "a"), []byte{0, 0}, entry(0, "şarkı")), "a|şarkı", true},
		{"as Wine has it, one right after another", slices.Concat(entry(14, "a"), entry(0, "new")), "a|new", true},
		{"nothing", nil, "", false},
		{"a next one past the end", entry(111, "a"), "a", false},
		{"a next one inside this one", entry(3, "a"), "a", false},
		{"a name longer than what came", entry(0, "name")[:14], "", false},
	} {
		names, whole := changedNames(c.in)
		if got := strings.Join(names, "|"); got != c.names || whole != c.whole {
			t.Errorf("%s: %q %v", c.what, got, whole)
		}
	}
}
