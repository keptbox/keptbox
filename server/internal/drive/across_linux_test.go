package drive_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// The disk a file is moved to fills up on the way. What had come of it was put in the file's place, and the file itself was deleted: the end of it
// was gone for good. In a small world of its own (a user namespace), where a disk of 64 KB can be had without being root.
func TestAMoveToADiskThatFillsUpKeepsTheFile(t *testing.T) {
	if os.Getenv("KEPT_TEST_SMALL_DISK") == "" {
		cmd := exec.Command(os.Args[0], "-test.run", "^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "KEPT_TEST_SMALL_DISK="+t.TempDir())
		cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS,
			UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}}, GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}}}
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), "--- SKIP") || errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOSPC) {
			t.Skipf("no small disk can be made here: %v", err)
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	dst := os.Getenv("KEPT_TEST_SMALL_DISK")
	if err := syscall.Mount("small", dst, "tmpfs", 0, "size=64k"); err != nil {
		t.Skipf("mount: %v", err)
	}
	defer syscall.Unmount(dst, 0)
	src, whole := t.TempDir(), bytes.Repeat([]byte("a film of the holidays "), 10_000)
	if err := os.WriteFile(filepath.Join(src, "film.mp4"), whole, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := drive.MoveAcross(src, "film.mp4", dst, "film.mp4"); !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("it says: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(src, "film.mp4")); err != nil || !bytes.Equal(b, whole) {
		t.Errorf("of the file, %d bytes of %d are left where it was: %v", len(b), len(whole), err)
	}
	if left, _ := os.ReadDir(dst); len(left) != 0 {
		t.Errorf("on the full disk: %v", left)
	}
}

// A file that cannot be read to its end (a bad disk; here one of the system's own, which nobody may read from its beginning) is not moved.
func TestAFileThatCannotBeReadIsNotMoved(t *testing.T) {
	dst := t.TempDir()
	if err := drive.MoveAcross("/proc/self", "mem", dst, "mem"); !errors.Is(err, syscall.EIO) {
		t.Errorf("it says: %v", err)
	}
	if left, _ := os.ReadDir(dst); len(left) != 0 {
		t.Errorf("what could not be read is there: %v", left)
	}
}
