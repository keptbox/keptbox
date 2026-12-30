package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// What a passphrase costs to try is said by the place itself. A place someone else can write on could ask for
// 4 GB and 64 passes, for every one of its thousand "repositories" (06 #3).
func TestAPlaceCannotMakeAPassphraseExpensive(t *testing.T) {
	ctx := context.Background()
	target := &Folder{Dir: t.TempDir()}
	for i, c := range []Config{{Memory: 4 << 20, Time: 64, Threads: 1}, {Memory: 64 << 10, Time: 4, Threads: 1}, {Memory: 64<<10 + 1, Time: 3, Threads: 1}, {Memory: 64 << 10, Time: 3, Threads: 16}} {
		c.Version, c.Salt, c.Check = version, make([]byte, saltSize), bytes.Repeat([]byte{1}, 32)
		started := time.Now()
		if _, err := c.Open("any passphrase"); !errors.Is(err, ErrWrongKey) || time.Since(started) > 50*time.Millisecond {
			t.Errorf("config %d: %v after %v", i, err, time.Since(started))
		}
	}
	c, _, err := NewConfig("the one")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(c)
	for i := range mostRepos + 1 {
		if err := target.Put(ctx, fmt.Sprintf("r%04d/config", i), bytes.NewReader(raw)); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Now()
	if _, _, err := FindRepo(ctx, target, "not the one"); err == nil || errors.Is(err, ErrWrongKey) || time.Since(started) > time.Second {
		t.Errorf("too many: %v after %v", err, time.Since(started))
	}
	// Who asked has gone: the rest is not tried.
	os.Remove(filepath.Join(target.Dir, "r0000", "config"))
	gone, cancel := context.WithCancel(ctx)
	time.AfterFunc(200*time.Millisecond, cancel)
	started = time.Now()
	if _, _, err := FindRepo(gone, target, "not the one"); !errors.Is(err, context.Canceled) || time.Since(started) > 5*time.Second {
		t.Errorf("after the asker left: %v after %v", err, time.Since(started))
	}
}

// The names in a snapshot are used to build paths: one that is not a name of ours makes the snapshot damaged,
// before anything is fetched, and never a crash (06 #4).
func TestASnapshotWithStrangeNamesIsDamaged(t *testing.T) {
	ctx := context.Background()
	e := newRepo(t, &Folder{Dir: t.TempDir()})
	for i, blob := range []string{"", "a", "../config", "ab/../../config", strings.Repeat("a", 63), strings.Repeat("A", 64), strings.Repeat("a", 62) + "\n*", strings.Repeat("g", 64)} {
		name := fmt.Sprintf("%s/snapshots/202601010000%02d.000Z", e.Repo, i)
		name = strings.Replace(name, "snapshots/20260101", "snapshots/20260101T", 1)
		var sealed bytes.Buffer
		raw, _ := json.Marshal(Snapshot{Time: 1, Entries: []Entry{{Path: "a.txt", Size: 1, Hash: "x", Blob: blob}}})
		if err := e.Keys.seal(&sealed, bytes.NewReader(raw), name); err != nil {
			t.Fatal(err)
		}
		if err := e.Target.Put(ctx, name, &sealed); err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("%q: %v", blob, p)
				}
			}()
			if _, err := e.Restore(ctx, name, t.TempDir()); !errors.Is(err, ErrDamaged) {
				t.Errorf("%q: %v", blob, err)
			}
		}()
	}
}

// How much room a cloud has is asked by starting a program: once for all who ask at the same time (06 #5).
func TestAPlaceIsAskedForItsRoomOnce(t *testing.T) {
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	script := "#!/bin/sh\necho x >> " + count + "\nsleep 0.3\necho '{\"total\":1000,\"free\":500}'\n"
	if err := os.WriteFile(filepath.Join(dir, "rclone"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	m := &Manager{Now: time.Now}
	m.init()
	gone, cancel := context.WithCancel(context.Background())
	var all sync.WaitGroup
	for i := range 50 {
		all.Add(1)
		go func() {
			defer all.Done()
			ctx := context.Background()
			if i%2 == 0 { // one who leaves early takes the answer from nobody
				ctx = gone
			}
			if got := m.roomOf(ctx, "cloud", "rclone:x:y"); i%2 == 1 && (!got.ok || got.free != 500) {
				t.Errorf("%+v", got)
			}
		}()
	}
	time.AfterFunc(100*time.Millisecond, cancel)
	all.Wait()
	if b, _ := os.ReadFile(count); len(b) != 2 {
		t.Errorf("asked %d times", len(b)/2)
	}
}

// Turned on while its disk is away, a backup would mark the empty folder the disk leaves, and from then on fill
// the system disk and say that all is well (09 #4).
func TestABackupIsNotTurnedOnWithoutItsDisk(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO users (id, username, display_name, email, password_hash, created_at, updated_at) VALUES ('u1', 'ada', 'Ada', 'a@example.com', 'x', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	usb := filepath.Join(dir, "usb")
	if err := os.Mkdir(usb, 0o750); err != nil {
		t.Fatal(err)
	}
	away := true
	defer func(was func(string) bool) { withoutItsDisk = was }(withoutItsDisk)
	withoutItsDisk = func(p string) bool { return away && strings.HasPrefix(p, usb) }
	m := &Manager{DB: d, Specs: map[string]string{"usb": usb, "new": filepath.Join(usb, "new")}, Names: []string{"usb", "new"}}
	for _, place := range m.Names {
		for _, passphrase := range []string{"", "a long passphrase"} {
			if err := m.Enable(ctx, "u1", place, passphrase); !errors.Is(err, ErrTargetGone) {
				t.Errorf("%s %q: %v", place, passphrase, err)
			}
		}
	}
	if left, _ := os.ReadDir(usb); len(left) != 0 {
		t.Errorf("written into the empty folder: %v", left)
	}
	away = false
	if err := m.Enable(ctx, "u1", "usb", ""); err != nil {
		t.Error(err)
	}
}

// A run by a clock that was ahead does not put the next one off until that day (09 #5).
func TestARunInTheFutureDoesNotStopTheNightlyOnes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d := dbtest.Open(t, filepath.Join(dir, "db.sqlite"))
	if _, err := migrate.Run(ctx, d, migrate.Embedded(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO users (id, username, display_name, email, password_hash, created_at, updated_at) VALUES ('u1', 'ada', 'Ada', 'a@example.com', 'x', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	m := &Manager{DB: d, Specs: map[string]string{"disk": filepath.Join(dir, "copy")}, Names: []string{"disk"}, Now: func() time.Time { return now },
		Source: func(string, []string) Source { return &memSource{} }, NewHash: sha256.New, Log: slog.New(slog.DiscardHandler)}
	if err := m.Enable(ctx, "u1", "disk", ""); err != nil {
		t.Fatal(err)
	}
	ranAt := func() (at int64) { d.QueryRow(`SELECT last_run_at FROM backup_jobs`).Scan(&at); return at }
	for last, due := range map[time.Time]bool{now.AddDate(5, 0, 0): true, now.Add(-time.Hour): false} {
		if _, err := d.Exec(`UPDATE backup_jobs SET last_run_at = ?, last_error = NULL`, last.UnixMilli()); err != nil {
			t.Fatal(err)
		}
		m.StartDue(ctx)
		wait := 500 * time.Millisecond
		if due {
			wait = 20 * time.Second // a run waits for the disk, which may be busy
		}
		for end := time.Now().Add(wait); ranAt() != now.UnixMilli() && time.Now().Before(end); {
			time.Sleep(5 * time.Millisecond)
		}
		if ran := ranAt() == now.UnixMilli(); ran != due {
			t.Errorf("last run %s: ran %v, want %v", last, ran, due)
		}
	}
}
