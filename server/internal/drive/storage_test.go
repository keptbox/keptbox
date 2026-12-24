package drive_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func TestWhatTheSystemSaysBecomesSomethingPeopleCanActOn(t *testing.T) {
	for _, c := range []struct {
		err  error
		want error
	}{
		{fmt.Errorf("write: %w", syscall.ENOSPC), drive.ErrDiskFull},
		{errors.New("database or disk is full (13)"), drive.ErrDiskFull},
		{fmt.Errorf("open: %w", syscall.EROFS), drive.ErrStorageReadOnly},
		{errors.New("attempt to write a readonly database (8)"), drive.ErrStorageReadOnly},
		{fmt.Errorf("read: %w", syscall.EIO), drive.ErrStorageOffline},
		{fmt.Errorf("stat: %w", syscall.ENOTCONN), drive.ErrStorageOffline},
		{errors.New("disk I/O error (778)"), drive.ErrStorageOffline},
		{fmt.Errorf("write: %w", syscall.EFBIG), drive.ErrFileTooBigForDisk},
		{fmt.Errorf("rename: %w", syscall.EACCES), drive.ErrDiskPermission},
		{fmt.Errorf("unlink: %w", syscall.EPERM), drive.ErrDiskPermission},
		{errors.New("something else"), nil},
		{fmt.Errorf("open: %w", os.ErrNotExist), nil},
	} {
		if got := drive.StorageError(c.err); !errors.Is(got, c.want) && got != c.want {
			t.Errorf("%v: got %v", c.err, got)
		}
	}
}

func TestADiskThatGoesIsNoticedAndOneThatComesBackToo(t *testing.T) {
	e := setup(t)
	if err := e.d.StorageProblem(); err != nil {
		t.Fatal(err)
	}
	// The data disk goes: its state folder with it (on SQLite the database in it, on PostgreSQL not).
	state := e.cfg.StateDir()
	if err := os.Rename(state, state+".away"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return errors.Is(e.d.StorageProblem(), drive.ErrStorageOffline) })
	if err := os.Rename(state+".away", state); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return e.d.StorageProblem() == nil })
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 40 {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("did not happen")
}

func TestRoomIsSetAsideAndGivenUpWhenTheDiskFills(t *testing.T) {
	e := setup(t)
	reserve := filepath.Join(e.cfg.StateDir(), "reserve")
	free := int64(10 << 30)
	e.d.SetStatfs(func(string) (int64, int64, bool) { return free, 20 << 30, true })
	if err := e.d.EnsureBallast(); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(reserve)
	if err != nil || st.Size() != 64<<20 {
		t.Fatalf("%v %v", st, err)
	}
	if left, _ := filepath.Glob(reserve + ".tmp"); len(left) != 0 {
		t.Fatalf("%v", left)
	}
	free = 1 << 20 // the disk filled up
	waitFor(t, func() bool {
		e.d.StorageProblem()
		_, err := os.Stat(reserve)
		return errors.Is(err, os.ErrNotExist)
	})
	if err := e.d.StorageProblem(); err != nil {
		t.Fatalf("a full disk is not a missing disk: %v", err)
	}
	if err := e.d.EnsureBallast(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reserve); err == nil {
		t.Fatal("took the room back from a full disk")
	}
	free = 10 << 30 // room was made
	if err := e.d.EnsureBallast(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reserve); err != nil {
		t.Fatal("did not set room aside again")
	}
}
