package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
)

func TestAServerStartsAgainWhenItsDiskIsBack(t *testing.T) {
	var away atomic.Bool
	restarted := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go watchDisk(ctx, time.Millisecond, func() error {
		if away.Load() {
			return errors.New("away")
		}
		return nil
	}, func() { restarted <- struct{}{} })

	time.Sleep(20 * time.Millisecond)
	select {
	case <-restarted:
		t.Fatal("restarted with nothing wrong")
	default:
	}
	away.Store(true)
	time.Sleep(20 * time.Millisecond)
	select {
	case <-restarted:
		t.Fatal("restarted with the disk still away")
	default:
	}
	away.Store(false)
	select {
	case <-restarted:
	case <-time.After(2 * time.Second):
		t.Fatal("did not restart")
	}
}

// A server that starts itself again where its data was, and the disk has gone once more: it begins no new one there, and
// waits for the disk.
func TestAServerThatStartsAgainBeginsNoNewOne(t *testing.T) {
	t.Setenv(startedAgain, "1")
	dir := t.TempDir()
	runs, there := 0, false
	var says bytes.Buffer
	err := untilTheDiskIsThere(t.Context(), time.Millisecond, &says, func() error {
		if runs++; runs < 3 {
			err := serveUntil(t.Context(), []string{"--data-dir", dir, "--new-data", "--listen", "127.0.0.1:0", "--update-url", "off"}, io.Discard)
			if left, _ := os.ReadDir(dir); len(left) != 0 {
				t.Errorf("it made %v", left)
			}
			return err
		}
		there = true
		return errRestart
	})
	if !there || !errors.Is(err, errRestart) {
		t.Errorf("after %d tries: %v", runs, err)
	}
	if strings.Count(says.String(), "waiting for the disk") != 1 {
		t.Errorf("it says %q", says.String())
	}
	t.Setenv(startedAgain, "")
	runs = 0
	if err := untilTheDiskIsThere(t.Context(), time.Millisecond, &says, func() error { runs++; return config.ErrDiskMissing }); !errors.Is(err, config.ErrDiskMissing) || runs != 1 {
		t.Errorf("one started by somebody: %d tries, %v", runs, err)
	}
}

// goes takes the data folder away as soon as the server says something, as a disk that is pulled just then.
type goes struct {
	at   string
	take func()
	once sync.Once
}

func (g *goes) Write(p []byte) (int, error) {
	if strings.Contains(string(p), g.at) {
		g.once.Do(g.take)
	}
	return len(p), nil
}

// The disk goes after a server saw its data and before it has opened them. It does not begin anew on what is left there, be that nothing or a
// state folder somebody made.
func TestADiskThatGoesWhileTheServerStarts(t *testing.T) {
	for _, now := range []struct{ at, left string }{
		{"starting KeptBox", ""}, {"starting KeptBox", ".kept"}, {"starting KeptBox", ".kept/backups"},
		{"had stopped without closing", ""}, {"had stopped without closing", ".kept"}, // just before it opens the database
	} {
		dir := filepath.Join(t.TempDir(), "data")
		if err := (config.Config{DataDir: dir}).EnsureDirs(); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"db.sqlite", "running"} {
			if err := os.WriteFile(filepath.Join(dir, ".kept", name), nil, 0o640); err != nil {
				t.Fatal(err)
			}
		}
		gone := false
		pulled := &goes{at: now.at, take: func() {
			gone = true
			if err := errors.Join(os.Rename(dir, dir+".away"), os.MkdirAll(filepath.Join(dir, now.left), 0o750)); err != nil {
				t.Error(err)
			}
		}}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		err := serveUntil(ctx, []string{"--data-dir", dir, "--listen", "127.0.0.1:0", "--update-url", "off"}, pulled)
		cancel()
		if !gone || !errors.Is(err, config.ErrDiskMissing) {
			t.Errorf("%v: %v", now, err)
		}
		if config.HasData(dir) {
			t.Errorf("%v: what is left there looks like data now", now)
		}
		if _, err := os.Lstat(filepath.Join(dir, "files")); err == nil {
			t.Errorf("%v: it made a folder for files", now)
		}
	}
}

// With the database elsewhere, that one is not tied to what is left where the data were.
func TestADiskThatGoesWhileTheServerStartsWithPostgreSQL(t *testing.T) {
	if !dbtest.OnPostgres() {
		t.Skip("needs PostgreSQL")
	}
	url, dir := dbtest.PostgresURL(t), filepath.Join(t.TempDir(), "data")
	args := []string{"--data-dir", dir, "--database", url, "--new-data", "--listen", "127.0.0.1:0", "--update-url", "off"}
	id := func() (id string) {
		d, err := db.OpenPostgres(t.Context(), url)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if err := d.QueryRow(`SELECT value FROM server_settings WHERE key = 'database_id'`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	run := func(at string, take func()) error {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		return serveUntil(ctx, args, &goes{at: at, take: func() { take(); time.AfterFunc(3*time.Second, cancel) }})
	}
	if err := run("listening", func() {}); err != nil {
		t.Fatal(err)
	}
	before := id()
	if err := os.WriteFile(filepath.Join(dir, ".kept", "running"), nil, 0o640); err != nil {
		t.Fatal(err)
	}
	err := run("had stopped without closing", func() {
		if err := errors.Join(os.Rename(dir, dir+".away"), os.MkdirAll(filepath.Join(dir, ".kept"), 0o750)); err != nil {
			t.Error(err)
		}
	})
	if !errors.Is(err, config.ErrDiskMissing) {
		t.Errorf("it says %v", err)
	}
	if now := id(); now != before {
		t.Errorf("the database is tied to another folder: %s, not %s", now, before)
	}
}

// A disk that comes and goes just as a server that started itself again looks for its data: what it says then may be anything, and it tries again.
// What is wrong with the server itself ends it all the same.
func TestAServerThatStartsAgainTriesMoreThanOnce(t *testing.T) {
	t.Setenv(startedAgain, "1")
	odd, runs := errors.New("unable to open database file"), 0
	err := untilTheDiskIsThere(t.Context(), time.Millisecond, io.Discard, func() error {
		if runs++; runs < 3 {
			return odd
		}
		return errRestart
	})
	if !errors.Is(err, errRestart) {
		t.Errorf("after %d tries: %v", runs, err)
	}
	runs = 0
	if err := untilTheDiskIsThere(t.Context(), time.Millisecond, io.Discard, func() error { runs++; return odd }); !errors.Is(err, odd) || runs < 2 || runs > 20 {
		t.Errorf("%d tries: %v", runs, err)
	}
}
