package db

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// afterThePower is a database as the disk has it when the power goes: what was written since the disk was last waited for is not in it.
func afterThePower(t *testing.T, path string) (at func() *sql.DB, stop func()) {
	t.Helper()
	there := t.TempDir()
	stop = ImagineDisk(func(f *os.File) error {
		if f.Name() == filepath.Dir(path) {
			return nil
		}
		for _, end := range []string{"", "-wal", "-journal"} {
			if data, err := os.ReadFile(path + end); err == nil {
				if err := os.WriteFile(filepath.Join(there, "db.sqlite"+end), data, 0o600); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return func() *sql.DB {
		d, err := Open(context.Background(), filepath.Join(there, "db.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		return d
	}, stop
}

func TestWhatIsSettledIsThereAfterAPowerCut(t *testing.T) {
	for _, wal := range []bool{true, false} {
		old := walWorks
		walWorks = func(string) bool { return wal }
		path := filepath.Join(t.TempDir(), "db.sqlite")
		d, err := Open(context.Background(), path)
		walWorks = old
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if _, err := d.Exec(`CREATE TABLE t (n INTEGER); INSERT INTO t VALUES (1)`); err != nil {
			t.Fatal(err)
		}
		after, stop := afterThePower(t, path)
		defer stop()
		if _, err := d.Exec(`INSERT INTO t VALUES (2)`); err != nil {
			t.Fatal(err)
		}
		if err := Settle(d); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Exec(`INSERT INTO t VALUES (4)`); err != nil { // nobody was told yet
			t.Fatal(err)
		}
		var sum int
		if err := after().QueryRow(`SELECT sum(n) FROM t`).Scan(&sum); err != nil || sum != 3 {
			t.Fatalf("shared memory %v: %d %v", wal, sum, err)
		}
		stop()
	}
}

// Many wait for the disk at once: those who come while it writes for somebody else may have committed too late for that, and need one more, all of them the same.
func TestWhoComesWhileTheDiskIsAtWorkWaitsForTheNextTurn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	d, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`CREATE TABLE t (n INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if err := Settle(d); err != nil { // the folder is done with
		t.Fatal(err)
	}
	var turns, finished atomic.Int32
	begun, goOn := make(chan struct{}), make(chan struct{})
	defer ImagineDisk(func(f *os.File) error {
		if strings.HasSuffix(f.Name(), "-wal") && turns.Add(1) == 1 {
			close(begun)
			<-goOn
		}
		return nil
	})()
	var all sync.WaitGroup
	settle := func() {
		all.Go(func() {
			if err := Settle(d); err != nil {
				t.Error(err)
			}
			finished.Add(1)
		})
	}
	settle()
	<-begun
	for range 20 {
		settle()
	}
	time.Sleep(50 * time.Millisecond)
	if n := finished.Load(); n != 0 {
		t.Fatalf("%d were told yes by a turn that had begun before them", n)
	}
	close(goOn)
	all.Wait()
	if n := turns.Load(); n < 2 || n > 3 {
		t.Fatalf("the disk was asked %d times", n)
	}
}

func TestADiskThatFailsOrWentSettlesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := Open(context.Background(), filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`CREATE TABLE t (n INTEGER)`); err != nil {
		t.Fatal(err)
	}
	stop := ImagineDisk(func(*os.File) error { return syscall.EIO })
	err = Settle(d)
	stop()
	if !errors.Is(err, syscall.EIO) {
		t.Fatalf("%v", err)
	}
	if err := Settle(d); err != nil {
		t.Fatalf("it works again: %v", err)
	}
	if err := os.Rename(dir, dir+"-away"); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(dir+"-away", dir)
	if err := Settle(d); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the disk went: %v", err)
	}
}
