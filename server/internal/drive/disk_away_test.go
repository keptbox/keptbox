package drive_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// A disk is taken off while people write to it, and its empty mount point is left in its place. Nothing may go there: it would lie on the
// system's disk, out of sight once the disk is back, and with something in it the mount point looks like the disk to whatever comes next.
// Nor is what the disk holds taken for deleted.
func TestNothingIsWrittenWhereADiskWasWhenItGoes(t *testing.T) {
	e, disk, top := writableDisk(t)
	for i := range 3 {
		e.mkdir(top, fmt.Sprint("Folder", i))
	}
	for i := range 200 { // so that a scan of it takes a moment, and the disk goes in the middle of one
		if err := os.MkdirAll(filepath.Join(disk, "Films", "many", fmt.Sprint(i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.scan()
	before := len(e.namesIn(top.ID))
	stop, wrote := make(chan struct{}), atomic.Int64{}
	var going sync.WaitGroup
	each := func(do func(i int) error) {
		going.Go(func() {
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				if do(i) == nil {
					wrote.Add(1)
				}
			}
		})
	}
	each(func(i int) error {
		n, err := e.d.Mkdir(e.ctx, e.user.ID, top.ID, fmt.Sprint("new", i), false)
		if err == nil {
			err = e.d.Trash(e.ctx, e.user.ID, n.ID, n.Rev)
		}
		return err
	})
	each(func(i int) error {
		u, err := e.d.CreateUpload(e.ctx, e.user.ID, top.ID, fmt.Sprint("file", i), 1, "")
		if err == nil {
			_, _, err = e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("x"))
		}
		return err
	})
	each(func(int) error {
		_, err := e.d.ScanUser(e.ctx, e.user.ID)
		if errors.Is(err, drive.ErrDiskAway) {
			t.Error("a disk that went ended the scan of everything else:", err)
		}
		time.Sleep(time.Millisecond)
		return err
	})
	away := disk + "-away"
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end) && !t.Failed(); {
		time.Sleep(4 * time.Millisecond)
		if err := os.Rename(disk, away); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(disk, 0o755); err != nil {
			t.Fatal(err)
		}
		time.Sleep(6 * time.Millisecond)
		// Out of the way first, and looked into then: nobody can put anything into it any more.
		if err := os.Rename(disk, disk+"-mountpoint"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(away, disk); err != nil {
			t.Fatal(err)
		}
		if left, err := os.ReadDir(disk + "-mountpoint"); err != nil || len(left) > 0 {
			t.Errorf("on the mount point: %v %v", left, err)
			more, _ := filepath.Glob(disk + "-mountpoint/.keptbox/*")
			t.Log(more)
		}
		os.RemoveAll(disk + "-mountpoint")
	}
	close(stop)
	going.Wait()
	e.scan()
	kept := 0
	for _, n := range e.namesIn(top.ID) {
		if strings.HasPrefix(n, "Folder") || n == "Films" {
			kept++
		}
	}
	if kept < before-1 || wrote.Load() == 0 {
		t.Errorf("%d of the %d folders are left; %d writes went", kept, before, wrote.Load())
	}
	for i := range 3 {
		if was, now := fmt.Sprint("Folder", i), e.child(top.ID, fmt.Sprint("Folder", i)); now.Rev != 1 {
			t.Errorf("%s was taken for deleted, and is a new one: %+v", was, now)
		}
	}
}
