package drive_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// What is on a disk that is away is not gone, and whoever asks is told so: a program that keeps a copy would delete it, and one that sends a
// large file would begin again.
func TestWhatIsOnADiskThatIsAwayIsNotGone(t *testing.T) {
	e, disk, top := writableDisk(t)
	file := e.upload(top, "a.txt", "whole", "")
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, "large.mkv", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("four")); err != nil {
		t.Fatal(err)
	}
	for _, left := range []bool{true, false} { // an empty folder in its place, as a mount point is, or nothing at all
		if err := os.Rename(disk, disk+"-away"); err != nil {
			t.Fatal(err)
		}
		if left {
			if err := os.Mkdir(disk, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := e.d.Open(e.ctx, e.user.ID, file.ID); !errors.Is(err, drive.ErrDiskAway) || !errors.Is(err, drive.ErrNotFound) {
			t.Errorf("mount point left %v: a file there: %v", left, err)
		}
		if _, err := e.d.GetUpload(e.ctx, e.user.ID, u.ID); !errors.Is(err, drive.ErrDiskAway) {
			t.Errorf("mount point left %v: an upload on its way there: %v", left, err)
		}
		if _, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 4, strings.NewReader(" more ")); !errors.Is(err, drive.ErrDiskAway) {
			t.Errorf("mount point left %v: the rest of an upload: %v", left, err)
		}
		os.Remove(disk)
		if err := os.Rename(disk+"-away", disk); err != nil {
			t.Fatal(err)
		}
		if now, err := e.d.GetUpload(e.ctx, e.user.ID, u.ID); err != nil || now.Received != 4 {
			t.Fatalf("the disk is back: %+v %v", now, err)
		}
	}
	if _, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 4, strings.NewReader(" more ")); err != nil || n == nil || e.read(n.ID) != "four more " {
		t.Errorf("it goes on: %+v %v", n, err)
	}
	if err := os.Remove(disk + "/a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.Open(e.ctx, e.user.ID, file.ID); !errors.Is(err, drive.ErrNotFound) || errors.Is(err, drive.ErrDiskAway) {
		t.Errorf("deleted on a disk that is there: %v", err)
	}
}
