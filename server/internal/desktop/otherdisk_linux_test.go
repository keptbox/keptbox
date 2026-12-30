package desktop_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/hanwen/go-fuse/v2/fuse"
)

// Two disks inside the folder (mounted there, or subvolumes of btrfs) number their files alike, each from the start. They were one to the folder
// that shows files on demand: what was written to a file of the first went into the one of the disk looked at last. In a small world of its own (a user
// namespace), where a disk can be mounted without being root.
func TestTwoDisksInsideTheFolderAreTwo(t *testing.T) {
	if os.Getenv("KEPT_TEST_TWO_DISKS") == "" {
		cmd := exec.Command(os.Args[0], "-test.run", "^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "KEPT_TEST_TWO_DISKS=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS,
			UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}}, GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}}}
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), "--- SKIP") || errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOSPC) {
			t.Skipf("no disk can be mounted here: %v", err)
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	w, _ := demandWorld(t)
	letter := func(disk string) string { return filepath.Join(w.local, disk, "letter.txt") }
	for _, disk := range []string{"one", "two"} {
		dir := filepath.Join(w.local, disk)
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mount("small", dir, "tmpfs", 0, "size=64k"); err != nil {
			t.Skipf("mount: %v", err)
		}
		defer syscall.Unmount(dir, syscall.MNT_DETACH)
		if err := os.WriteFile(letter(disk), []byte(disk), 0600); err != nil {
			t.Fatal(err)
		}
	}
	w.write("sub/own.txt", "own")
	view, top := w.e.View(), fuse.InHeader{NodeId: 1}
	var one, two, in1, in2, sub, own fuse.EntryOut
	// What is on the folder's own disk has the number it has there, however deep.
	view.Lookup(nil, &top, "sub", &sub)
	view.Lookup(nil, &fuse.InHeader{NodeId: sub.NodeId}, "own.txt", &own)
	if fi, err := os.Stat(filepath.Join(w.local, "sub", "own.txt")); err != nil || own.Ino != fi.Sys().(*syscall.Stat_t).Ino {
		t.Errorf("a file of the folder's own disk has number %d: %v, %v", own.Ino, fi, err)
	}
	for name, out := range map[string]*fuse.EntryOut{"one": &one, "two": &two} {
		if code := view.Lookup(nil, &top, name, out); code != fuse.OK {
			t.Fatal(name, code)
		}
	}
	if one.NodeId == two.NodeId || one.Ino == two.Ino {
		t.Errorf("the two disks are one: node %d and %d, number %d and %d", one.NodeId, two.NodeId, one.Ino, two.Ino)
	}
	view.Lookup(nil, &fuse.InHeader{NodeId: one.NodeId}, "letter.txt", &in1)
	view.Lookup(nil, &fuse.InHeader{NodeId: two.NodeId}, "letter.txt", &in2)
	if in1.NodeId == in2.NodeId {
		t.Errorf("their letters are one: node %d", in1.NodeId)
	}
	// Asked again, each is what it was.
	var again fuse.EntryOut
	if view.Lookup(nil, &top, "one", &again); again.NodeId != one.NodeId || again.Ino != one.Ino {
		t.Errorf("another number the second time: %+v, %+v", again, one)
	}
	view.Lookup(nil, &top, "two", &again)
	view.Lookup(nil, &fuse.InHeader{NodeId: two.NodeId}, "letter.txt", &again)
	letter1 := fuse.InHeader{NodeId: in1.NodeId}
	var opened fuse.OpenOut
	if code := view.Open(nil, &fuse.OpenIn{InHeader: letter1, Flags: syscall.O_WRONLY | syscall.O_TRUNC}, &opened); code != fuse.OK {
		t.Fatal(code)
	}
	if _, code := view.Write(nil, &fuse.WriteIn{InHeader: letter1, Fh: opened.Fh, Size: 3}, []byte("new")); code != fuse.OK {
		t.Fatal(code)
	}
	view.Release(nil, &fuse.ReleaseIn{InHeader: letter1, Fh: opened.Fh})
	for disk, want := range map[string]string{"one": "new", "two": "two"} {
		if b, err := os.ReadFile(letter(disk)); err != nil || string(b) != want {
			t.Errorf("the letter on disk %s: %q, %v; want %q", disk, b, err, want)
		}
	}
}
