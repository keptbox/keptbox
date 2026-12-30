package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
)

// server makes a data folder the way a stopped server leaves it.
func server(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	cfg := config.Config{DataDir: dir}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(context.Background(), cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`CREATE TABLE t (n INTEGER); INSERT INTO t VALUES (7)`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	if err := os.MkdirAll(filepath.Join(dir, "files", "alice"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files", "alice", "a.txt"), []byte("mine"), 0o640); err != nil {
		t.Fatal(err)
	}
	return dir
}

func move(args ...string) (string, error) {
	var out bytes.Buffer
	err := moveCommand(args, &out, &out)
	return out.String(), err
}

func TestTheDataMovesAndTheStartCommandStaysTheSame(t *testing.T) {
	data := server(t)
	target := filepath.Join(t.TempDir(), "keptbox")
	if out, err := move("--data-dir", data, target); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(target, "files", "alice", "a.txt"))
	if err != nil || string(b) != "mine" {
		t.Fatalf("%q %v", b, err)
	}
	cfg, err := located(data)
	if err != nil || cfg.DataDir != target {
		t.Fatalf("%+v %v", cfg, err)
	}
	d, err := db.Open(context.Background(), cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.QueryRow(`SELECT n FROM t`).Scan(&n); err != nil || n != 7 {
		t.Fatalf("the database did not come along: %d %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(target, movingMark)); err == nil {
		t.Fatal("still marked as unfinished")
	}
	if _, err := os.Stat(filepath.Join(data, "files", "alice", "a.txt")); err != nil {
		t.Fatalf("the old copy must stay until asked: %v", err)
	}
}

func TestThePasswordlessFollowUpRemovesOnlyTheOldCopy(t *testing.T) {
	data := server(t)
	target := filepath.Join(t.TempDir(), "keptbox")
	if out, err := move("--data-dir", data, target); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if out, err := move("--data-dir", data, "--remove-old"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(data, "files")); err == nil {
		t.Fatal("old copy still there")
	}
	if _, err := os.Stat(filepath.Join(target, "files", "alice", "a.txt")); err != nil {
		t.Fatal(err)
	}
	if cfg, err := located(data); err != nil || cfg.DataDir != target {
		t.Fatalf("the signpost must survive: %+v %v", cfg, err)
	}
}

func TestTheOnlyCopyIsNeverRemoved(t *testing.T) {
	data := server(t)
	if _, err := move("--data-dir", data, "--remove-old"); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(filepath.Join(data, "files", "alice", "a.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestTheOldCopyStaysWhileTheNewDiskIsMissing(t *testing.T) {
	data := server(t)
	target := filepath.Join(t.TempDir(), "keptbox")
	if out, err := move("--data-dir", data, target); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.Rename(target, target+".unplugged"); err != nil {
		t.Fatal(err)
	}
	if _, err := move("--data-dir", data, "--remove-old"); err == nil {
		t.Fatal("deleted the old copy with the new one out of reach")
	}
	if _, err := os.Stat(filepath.Join(data, "files", "alice", "a.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestAMoveIsRefusedWhereItWouldDoHarm(t *testing.T) {
	data := server(t)
	full := t.TempDir()
	if err := os.WriteFile(filepath.Join(full, "someone's.txt"), []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	inside, linked := filepath.Join(t.TempDir(), "link"), filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(filepath.Join(data, "files", "empty"), 0o750); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{inside: filepath.Join(data, "files", "empty"), linked: data} {
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := move("--data-dir", linked, filepath.Join(data, "files", "empty", "x")); err == nil || !strings.Contains(err.Error(), "inside each other") {
		t.Errorf("from a link: %v", err)
	}
	if _, err := move("--data-dir", data, inside); err == nil || !strings.Contains(err.Error(), "inside each other") {
		t.Errorf("into a link: %v", err)
	}
	for name, target := range map[string]string{
		"into itself":      data,
		"into a subfolder": filepath.Join(data, "files", "x"),
		"above itself":     filepath.Dir(data),
		"a used folder":    full,
	} {
		if _, err := move("--data-dir", data, target); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := os.Stat(filepath.Join(full, "someone's.txt")); err != nil {
		t.Fatal("touched a folder that was not ours")
	}
	if cfg, err := located(data); err != nil || cfg.DataDir != data {
		t.Fatalf("%+v %v", cfg, err)
	}
}

func TestARunningServerIsNotMoved(t *testing.T) {
	data := server(t)
	release, err := db.Lock(lockPath(config.Config{DataDir: data}))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	target := filepath.Join(t.TempDir(), "keptbox")
	if _, err := move("--data-dir", data, target); err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("copied anyway")
	}
}

func TestADiskTooSmallIsToldBeforeCopying(t *testing.T) {
	old := spaceFor
	defer func() { spaceFor = old }()
	spaceFor = func(string) (int64, int64, bool) { return 1 << 20, 1 << 30, true }
	data := server(t)
	target := filepath.Join(t.TempDir(), "keptbox")
	if _, err := move("--data-dir", data, target); err == nil || !strings.Contains(err.Error(), "free") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("started copying")
	}
}

func TestACopyThatFailsChangesNothing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	data := server(t)
	secret := filepath.Join(data, "files", "alice", "unreadable")
	if err := os.WriteFile(secret, []byte("x"), 0); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "keptbox")
	if _, err := move("--data-dir", data, target); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("left half a copy")
	}
	if cfg, err := located(data); err != nil || cfg.DataDir != data {
		t.Fatalf("%+v %v", cfg, err)
	}
}

func TestACopyCutOffByAPowerCutCanBeRepeated(t *testing.T) {
	data := server(t)
	target := filepath.Join(t.TempDir(), "keptbox")
	if err := os.MkdirAll(filepath.Join(target, "files"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(data, movingWord), filepath.Join(target, movingMark)} { // what the copy began with
		if err := os.WriteFile(p, []byte("a word"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(target, "files", "half"), []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	if out, err := move("--data-dir", data, target); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(target, "files", "half")); err == nil {
		t.Fatal("kept the leftovers")
	}
	for _, p := range []string{filepath.Join(data, movingWord), filepath.Join(target, movingWord)} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
}

// A folder with files of the same names at its top and somebody's mark in it is not ours to throw away.
func TestAMarkAnyoneCanMakeDeletesNothing(t *testing.T) {
	data := server(t)
	for _, mark := range []string{"", "a word"} {
		target := filepath.Join(t.TempDir(), "hdd")
		precious := filepath.Join(target, "files", "precious.txt")
		if err := os.MkdirAll(filepath.Dir(precious), 0o750); err != nil {
			t.Fatal(err)
		}
		for p, text := range map[string]string{precious: "x", filepath.Join(target, movingMark): mark} {
			if err := os.WriteFile(p, []byte(text), 0o640); err != nil {
				t.Fatal(err)
			}
		}
		if out, err := move("--data-dir", data, target); err == nil || !strings.Contains(err.Error(), "not empty") {
			t.Errorf("mark %q: %v: %s", mark, err, out)
		}
		if _, err := os.Lstat(precious); err != nil {
			t.Errorf("mark %q: %v", mark, err)
		}
	}
}

func TestADiskWithANewPathIsFound(t *testing.T) {
	data := server(t)
	first := filepath.Join(t.TempDir(), "HDD", "keptbox")
	if out, err := move("--data-dir", data, first); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	second := filepath.Join(t.TempDir(), "HDD1")
	if err := os.Rename(first, second); err != nil { // the automounter gave it another name
		t.Fatal(err)
	}
	if _, err := located(data); err == nil || !strings.Contains(err.Error(), "--found") {
		t.Fatalf("got %v", err)
	}
	if _, err := move("--data-dir", data, "--found", t.TempDir()); err == nil {
		t.Fatal("pointed to a folder without data")
	}
	if out, err := move("--data-dir", data, "--found", second); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if cfg, err := located(data); err != nil || cfg.DataDir != second {
		t.Fatalf("%+v %v", cfg, err)
	}
}

// The file that says where the data went is lost. The old copy beside it is no server: it is as it was on the day of the move, and with PostgreSQL
// it would share the database with the one that is used.
func TestTheOldCopyOfAMoveDoesNotStart(t *testing.T) {
	data, target := server(t), filepath.Join(t.TempDir(), "keptbox")
	if out, err := move("--data-dir", data, target); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.Remove(filepath.Join(data, "location")); err != nil {
		t.Fatal(err)
	}
	err := serveUntil(t.Context(), []string{"--data-dir", data, "--listen", "127.0.0.1:0", "--update-url", "off"}, io.Discard)
	if !errors.Is(err, config.ErrMoved) || !strings.Contains(err.Error(), target) {
		t.Errorf("it says %v", err)
	}
	if out, err := move("--data-dir", data, "--found", target); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if cfg, err := located(data); err != nil || cfg.DataDir != target {
		t.Errorf("found again: %+v %v", cfg, err)
	}
	// The new one can be moved on, and is none of an old copy's.
	if err := config.LeaveMoved(target, data); err != nil { // as when somebody pointed to it by hand
		t.Fatal(err)
	}
	third := filepath.Join(t.TempDir(), "keptbox")
	if out, err := move("--data-dir", data, third); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if cfg, err := located(third); err != nil || cfg.DataDir != third {
		t.Errorf("by itself: %+v %v", cfg, err)
	}
	// Whoever wants the old one back says so.
	if out, err := move("--data-dir", data, "--found", target); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if cfg, err := located(target); err != nil || cfg.DataDir != target {
		t.Errorf("the old copy, asked for: %+v %v", cfg, err)
	}
}

func TestCommandsFollowTheData(t *testing.T) {
	data := server(t)
	target := filepath.Join(t.TempDir(), "keptbox")
	if out, err := move("--data-dir", data, target); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var out, errs bytes.Buffer
	if err := dbBackup([]string{"--data-dir", data}, &out, &errs); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(strings.TrimSpace(out.String()), target) {
		t.Fatalf("backup went to %s", out.String())
	}
}

func TestADamagedDatabaseStopsTheStartAndSaysTheWayBack(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(cfg.BackupDir(), "daily-20261101.sqlite")
	if err := os.WriteFile(copyPath, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	err := explainStart(cfg, db.ErrDamaged)
	if err == nil || !strings.Contains(err.Error(), copyPath) || !strings.Contains(err.Error(), "not affected") {
		t.Fatalf("got %v", err)
	}
}

// The mark alone does not make a folder ours: whoever may write on a disk could put it there, and the
// move would empty that disk (the review before the release, 06 #2).
func TestAMarkInAFolderWithOtherThingsEmptiesNothing(t *testing.T) {
	data := server(t)
	for name, plant := range map[string]func(target string) error{
		"a file beside it": func(target string) error {
			return os.WriteFile(filepath.Join(target, "wedding.jpg"), []byte("x"), 0o640)
		},
		"a folder of its own": func(target string) error {
			return os.MkdirAll(filepath.Join(target, "photos"), 0o750)
		},
		"another server's data folder": func(target string) error {
			for _, d := range []string{"files", ".kept"} {
				if err := os.MkdirAll(filepath.Join(target, d), 0o750); err != nil {
					return err
				}
			}
			return os.WriteFile(filepath.Join(target, ".kept", "server.lock"), nil, 0o640)
		},
	} {
		target := filepath.Join(t.TempDir(), "hdd")
		if err := os.MkdirAll(target, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := plant(target); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, movingMark), nil, 0o640); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadDir(target)
		if out, err := move("--data-dir", data, target); err == nil || !strings.Contains(err.Error(), "not empty") {
			t.Errorf("%s: %v: %s", name, err, out)
		}
		if after, _ := os.ReadDir(target); len(after) != len(before) {
			t.Errorf("%s: %d things were there, %d are", name, len(before), len(after))
		}
	}
}
