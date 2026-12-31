package drive_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	reserve := filepath.Join(e.cfg.FastState(), "reserve")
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

// Another program that fills the disk goes on while the room is given up, and takes that too. A last piece is kept until somebody who asked for
// something was told that the disk is full, and goes for them alone.
func TestTheLastOfTheRoomIsForAPerson(t *testing.T) {
	e := setup(t)
	reserve, last := filepath.Join(e.cfg.FastState(), "reserve"), filepath.Join(e.cfg.FastState(), "reserve-last")
	there := func(p string) bool { _, err := os.Stat(p); return err == nil }
	free := int64(10 << 30)
	e.d.SetStatfs(func(string) (int64, int64, bool) { return free, 20 << 30, true })
	ensure := func() {
		t.Helper()
		if err := e.d.EnsureBallast(); err != nil {
			t.Fatal(err)
		}
	}
	ensure()
	if st, err := os.Stat(last); err != nil || st.Size() != 16<<20 || !there(reserve) {
		t.Fatalf("%v %v", st, err)
	}
	free = 1 << 20
	for range 3 { // each request looks, and the other program took what was given up
		e.d.StorageProblem()
		e.d.ReleaseBallast(false)
	}
	if there(reserve) || !there(last) {
		t.Fatalf("the first %v, the last %v", there(reserve), there(last))
	}
	free = 60 << 20 // the first piece helped: the last is not needed
	e.d.ReleaseBallast(true)
	if !there(last) {
		t.Fatal("the last piece went although there was room")
	}
	free = 0
	e.d.ReleaseBallast(true)
	if there(last) {
		t.Fatal("somebody was told that the disk is full, and the last piece is still kept")
	}
	ensure()
	if there(last) || there(reserve) {
		t.Fatal("took the room back from a full disk")
	}
	free = 300 << 20 // a small disk, or a little room made: enough for the last piece, not for the first
	ensure()
	if !there(last) || there(reserve) {
		t.Fatalf("the first %v, the last %v", there(reserve), there(last))
	}
}

// The first piece goes first, and only one at a time.
func TestTheRoomIsGivenUpOnePieceAtATime(t *testing.T) {
	e := setup(t)
	free := int64(10 << 30)
	e.d.SetStatfs(func(string) (int64, int64, bool) { return free, 20 << 30, true })
	if err := e.d.EnsureBallast(); err != nil {
		t.Fatal(err)
	}
	free = 0
	for _, want := range []string{"reserve-last", ""} {
		e.d.ReleaseBallast(true)
		left, _ := filepath.Glob(filepath.Join(e.cfg.FastState(), "reserve*"))
		if len(left) > 1 || len(left) == 1 && filepath.Base(left[0]) != want || len(left) == 0 && want != "" {
			t.Fatalf("%v, not %q", left, want)
		}
	}
}

// A server that is started on a full disk opens its database, which needs room: it takes a piece, the first there is.
func TestAStartOnAFullDiskTakesAPiece(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, ".kept")
	if err := os.Mkdir(state, 0o750); err != nil {
		t.Fatal(err)
	}
	put := func(names ...string) {
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(state, n), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	left := func() string {
		in, _ := os.ReadDir(state)
		var names []string
		for _, e := range in {
			names = append(names, e.Name())
		}
		return strings.Join(names, " ")
	}
	free := int64(200 << 20)
	defer drive.ImagineFree(func(string) (int64, int64, bool) { return free, 1 << 40, true })()
	put("reserve", "reserve-last", "db.sqlite")
	for _, step := range []struct {
		free  int64
		given bool
		left  string
	}{{200 << 20, false, "db.sqlite reserve reserve-last"}, {5, true, "db.sqlite reserve-last"}, {5, true, "db.sqlite"}, {5, false, "db.sqlite"}} {
		free = step.free
		if given := drive.RoomToStart(state); given != step.given || left() != step.left {
			t.Fatalf("%d free: %v, left %s", free, given, left())
		}
	}
}

// A NAS lets a shared folder hold only so much, and the numbers of the disk say nothing of it. SQLite calls the end of that a fault of the disk.
func TestAFolderThatHoldsAllItMayIsFullAndNotGone(t *testing.T) {
	e := setup(t)
	e.d.SetStatfs(func(string) (int64, int64, bool) { return 5 << 40, 9 << 40, true })
	if err := e.d.EnsureBallast(); err != nil {
		t.Fatal(err)
	}
	var full bool
	drive.ImagineQuota(t, func() bool { return full })
	io := errors.New("disk I/O error (778)")
	left := func() (names []string) {
		in, _ := filepath.Glob(filepath.Join(e.cfg.FastState(), "r*"))
		for _, p := range in {
			names = append(names, filepath.Base(p))
		}
		return names
	}
	if err := e.d.StorageError(io); !errors.Is(err, drive.ErrStorageOffline) {
		t.Fatalf("a disk with a fault: %v", err)
	}
	if e.d.ReleaseBallast(true); !slices.Equal(left(), []string{"reserve-last"}) {
		t.Fatalf("%q", left())
	}
	if e.d.ReleaseBallast(true); !slices.Equal(left(), []string{"reserve-last"}) {
		t.Fatalf("there is room, and the last of it went: %q", left())
	}
	full = true
	if err := e.d.StorageError(io); !errors.Is(err, drive.ErrDiskFull) {
		t.Fatalf("a folder that holds all it may: %v", err)
	}
	if e.d.ReleaseBallast(false); len(left()) != 1 {
		t.Fatalf("%q", left())
	}
	if e.d.ReleaseBallast(true); len(left()) != 0 {
		t.Fatalf("somebody was told that it is full, and it is still kept: %q", left())
	}
	// What is sent waits until there is much room again, not only a little: it would take what was given up for people.
	if _, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "a.bin", 5, ""); !errors.Is(err, drive.ErrDiskFull) {
		t.Fatalf("an upload into it: %v", err)
	}
	full = false
	if _, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "a.bin", 5, ""); err != nil {
		t.Fatalf("an upload once there is room: %v", err)
	}
	// And a start.
	full = false
	if err := e.d.EnsureBallast(); err != nil || len(left()) != 2 {
		t.Fatalf("%v %q", err, left())
	}
	if drive.RoomToStart(e.cfg.FastState()) || len(left()) != 2 {
		t.Fatalf("%q", left())
	}
	full = true
	if !drive.RoomToStart(e.cfg.FastState()) || len(left()) != 1 {
		t.Fatalf("%q", left())
	}
}

// While it is asked whether there is much room again something else does not fit: the answer is older than that and lets nothing in.
func TestAnOlderLookDoesNotSayThatThereIsRoom(t *testing.T) {
	e := setup(t)
	e.d.SetStatfs(func(string) (int64, int64, bool) { return 5 << 40, 9 << 40, true })
	io := errors.New("disk I/O error (778)")
	full, meanwhile := true, false
	drive.ImagineQuota(t, func() bool {
		if meanwhile {
			meanwhile, full = false, true
			if err := e.d.StorageError(io); !errors.Is(err, drive.ErrDiskFull) {
				t.Errorf("%v", err)
			}
			return false
		}
		return full
	})
	send := func() error {
		_, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "a.bin", 5, "")
		return err
	}
	if err := e.d.StorageError(io); !errors.Is(err, drive.ErrDiskFull) {
		t.Fatal(err)
	}
	meanwhile = true
	if err := send(); !errors.Is(err, drive.ErrDiskFull) {
		t.Fatalf("an upload when it had just filled up again: %v", err)
	}
	if err := send(); !errors.Is(err, drive.ErrDiskFull) {
		t.Fatalf("and the next: %v", err)
	}
	full = false
	if err := send(); err != nil {
		t.Fatalf("once there is room: %v", err)
	}
}
