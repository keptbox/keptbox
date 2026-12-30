package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/keptbox/keptbox/server/internal/update"
)

// rollbackSetup is an install that was updated and whose database was then upgraded.
func rollbackSetup(t *testing.T) (exe string, cfg config.Config, r update.Record, backup string) {
	t.Helper()
	dir := t.TempDir()
	exe = filepath.Join(dir, "kept")
	for path, says := range map[string]string{exe: "v2.0.0", exe + ".previous": "v1.0.0"} {
		if err := os.WriteFile(path, fmt.Appendf(nil, "#!/bin/sh\necho 'kept %s (x, go)'\n", says), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg = config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	database, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	res, err := migrate.Run(ctx, database, migrate.Embedded(), cfg.BackupDir())
	if err != nil {
		t.Fatal(err)
	}
	database.Close()
	r = update.Record{Version: "1.0.0", Schema: res.To - 1, ReplacedAt: time.Now().Add(-time.Minute).UnixMilli()}
	raw, _ := json.Marshal(r)
	if err := os.WriteFile(exe+".previous.json", raw, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.BackupDir(), 0o750); err != nil {
		t.Fatal(err)
	}
	backup = filepath.Join(cfg.BackupDir(), fmt.Sprintf("db-v%04d-20260101T000000.000Z.sqlite", r.Schema))
	databaseOf(t, backup, r.Schema)
	return exe, cfg, r, backup
}

// databaseOf makes a database of an older schema.
func databaseOf(t *testing.T, path string, schema int) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := migrate.RunTo(ctx, d, migrate.Embedded(), t.TempDir(), schema); err != nil {
		t.Fatal(err)
	}
}

// A copy that is broken, or not the one of this upgrade, does not take the place of a database that works.
func TestRollbackLooksAtTheCopyFirst(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, backup string, schema int){
		"not a database": func(t *testing.T, backup string, _ int) {
			if err := os.WriteFile(backup, []byte("not a database at all, however long this text may be"), 0o640); err != nil {
				t.Fatal(err)
			}
		},
		"empty": func(t *testing.T, backup string, _ int) {
			if err := os.WriteFile(backup, nil, 0o640); err != nil {
				t.Fatal(err)
			}
		},
		"cut off": func(t *testing.T, backup string, _ int) {
			fi, err := os.Stat(backup)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(backup, fi.Size()/2); err != nil {
				t.Fatal(err)
			}
		},
		"of another schema": func(t *testing.T, backup string, schema int) {
			if err := os.Remove(backup); err != nil {
				t.Fatal(err)
			}
			databaseOf(t, backup, schema-1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			exe, cfg, r, backup := rollbackSetup(t)
			spoil(t, backup, r.Schema)
			before, _ := os.ReadFile(cfg.DBPath())
			if err := rollback(context.Background(), exe, cfg.DataDir, true, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
				t.Errorf("got %v", err)
			}
			if after, _ := os.ReadFile(cfg.DBPath()); !bytes.Equal(before, after) {
				t.Error("the database was changed")
			}
			if !strings.Contains(says(t, exe), "v2.0.0") {
				t.Error("the program went back")
			}
			if left, _ := filepath.Glob(cfg.DBPath() + ".*"); len(left) > 0 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

func says(t *testing.T, exe string) string {
	t.Helper()
	raw, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRollbackAsksBeforeTouchingTheDatabase(t *testing.T) {
	exe, cfg, _, _ := rollbackSetup(t)
	before, _ := os.ReadFile(cfg.DBPath())
	err := rollback(context.Background(), exe, cfg.DataDir, false, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "--restore-database") {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(says(t, exe), "v2.0.0") {
		t.Error("the binary went back anyway")
	}
	if after, _ := os.ReadFile(cfg.DBPath()); !bytes.Equal(before, after) {
		t.Error("the database was changed")
	}
}

func TestRollbackPutsBothBackAndKeepsTheDatabaseOfNow(t *testing.T) {
	exe, cfg, r, _ := rollbackSetup(t)
	now, _ := os.ReadFile(cfg.DBPath())
	if err := rollback(context.Background(), exe, cfg.DataDir, true, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(says(t, exe), "v1.0.0") {
		t.Error("the binary did not go back")
	}
	if got, err := schemaOf(context.Background(), cfg); err != nil || got != r.Schema {
		t.Errorf("the database did not go back: schema %d, %v", got, err)
	}
	kept, _ := filepath.Glob(cfg.DBPath() + ".before-rollback-*")
	var found bool
	for _, path := range kept {
		if raw, _ := os.ReadFile(path); bytes.Equal(raw, now) {
			found = true
		}
	}
	if !found {
		t.Errorf("the database of now was not kept: %v", kept)
	}
}

func TestRollbackDoesNotRunBesideAServer(t *testing.T) {
	exe, cfg, _, _ := rollbackSetup(t)
	release, err := db.Lock(lockPath(cfg))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	err = rollback(context.Background(), exe, cfg.DataDir, true, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(says(t, exe), "v2.0.0") {
		t.Error("the binary went back")
	}
}

func TestRollbackDoesNotUseACopyFromBeforeTheUpdate(t *testing.T) {
	exe, cfg, r, backup := rollbackSetup(t)
	old := time.UnixMilli(r.ReplacedAt).Add(-time.Hour)
	if err := os.Chtimes(backup, old, old); err != nil {
		t.Fatal(err)
	}
	err := rollback(context.Background(), exe, cfg.DataDir, true, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no copy") {
		t.Fatalf("got %v", err)
	}
	if got, err := schemaOf(context.Background(), cfg); err != nil || got != r.Schema+1 {
		t.Error("it used a stale copy")
	}
}

func TestRollbackWithoutAnUpgradedDatabaseOnlySwapsTheBinary(t *testing.T) {
	exe, cfg, r, _ := rollbackSetup(t)
	r.Schema += 1
	raw, _ := json.Marshal(r)
	if err := os.WriteFile(exe+".previous.json", raw, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := rollback(context.Background(), exe, cfg.DataDir, false, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(says(t, exe), "v1.0.0") {
		t.Error("the binary did not go back")
	}
}

func TestTwoServersOnOneFolderAreRefused(t *testing.T) {
	data := t.TempDir()
	stop, _ := startServer(t, data)
	defer stop()
	// With a limit, so that a second server starting is a failure and not a hang.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := serveUntil(ctx, []string{"--listen", "127.0.0.1:0", "--data-dir", data}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "another KeptBox") {
		t.Fatalf("got %v", err)
	}
}

func TestWaitingForBackgroundWorkHasAnEnd(t *testing.T) {
	var group sync.WaitGroup
	if !finished(&group, time.Second) {
		t.Fatal("nothing to wait for, and still waiting")
	}
	release := make(chan struct{})
	group.Add(1)
	go func() {
		defer group.Done()
		<-release
	}()
	if finished(&group, 20*time.Millisecond) {
		t.Fatal("it did not wait")
	}
	close(release)
	if !finished(&group, time.Second) {
		t.Fatal("it ended and that was not seen")
	}
}

func TestContainersAreToldToPullTheImage(t *testing.T) {
	old := inContainer
	inContainer = func() bool { return true }
	defer func() { inContainer = old }()
	err := updateCommand(nil, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "image") {
		t.Fatalf("got %v", err)
	}
}

func TestKeygenAndSignMakeAManifestThatVerifies(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	var out bytes.Buffer
	if err := updateKeygen([]string{key}, &out); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(key); fi.Mode().Perm() != 0o600 {
		t.Errorf("the private key is %v", fi.Mode().Perm())
	}
	if err := updateKeygen([]string{key}, &out); err == nil {
		t.Fatal("it replaced a key")
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	public, err := base64.StdEncoding.DecodeString(lines[len(lines)-1])
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "kept")
	if err := os.WriteFile(binary, []byte("program"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "m.json")
	for i, platform := range []string{"linux-amd64", "linux-arm64"} {
		args := []string{"--key", key, "--binary", binary, "--version", "1.2.0", "--url", "kept", "--platform", platform, "--manifest", manifest}
		if i == 0 { // the notes and the mark are given once, and stay when the next build is added
			args = append(args, "--notes", "https://example.com/1.2.0", "--important")
		}
		if err := updateSign(args, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}
	m, err := update.Fetch(context.Background(), nil, manifest)
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"linux-amd64", "linux-arm64"} {
		if _, err := m.Verified(platform, []ed25519.PublicKey{public}); err != nil {
			t.Errorf("%s: %v", platform, err)
		}
	}
	// What the notice shows is signed too (ADR 0049).
	if err := m.Trusted([]ed25519.PublicKey{public}); err != nil || m.URL != "https://example.com/1.2.0" || !m.Important {
		t.Errorf("the release itself: %v %+v", err, m)
	}
	err = updateSign([]string{"--key", key, "--binary", binary, "--version", "1.3.0", "--url", "kept", "--manifest", manifest}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("two versions in one manifest")
	}
}

// Update now is offered only where the program can be replaced: not under the systemd unit, where it
// belongs to root in a folder the service cannot write.
func TestCanWriteIn(t *testing.T) {
	dir := t.TempDir()
	if !canWriteIn(dir) {
		t.Error("a folder of one's own: want true")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if canWriteIn(filepath.Join(dir, "missing")) {
		t.Error("a missing folder: want false")
	}
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	if canWriteIn(dir) {
		t.Error("a folder that may not be written: want false")
	}
}

// The older build is tried before the database goes back: else the newer build would stand before a database it upgrades again, and
// what happened since would be gone for nothing.
func TestADatabaseDoesNotGoBackWithoutItsBuild(t *testing.T) {
	exe, cfg, _, _ := rollbackSetup(t)
	if err := os.WriteFile(exe+".previous", []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(cfg.DBPath())
	if err := rollback(context.Background(), exe, cfg.DataDir, true, &bytes.Buffer{}); err == nil {
		t.Fatal("went back to a build that does not run")
	}
	if after, _ := os.ReadFile(cfg.DBPath()); !bytes.Equal(before, after) {
		t.Error("the database went back alone")
	}
	if !strings.Contains(says(t, exe), "v2.0.0") {
		t.Error("the build was changed")
	}
}

// What cannot be finished leaves the database as it is, with what stands beside it: changes can be in the -wal file alone.
func TestARollbackThatStopsHalfWayMovesNothing(t *testing.T) {
	_, cfg, r, backup := rollbackSetup(t)
	path := cfg.DBPath()
	now, _ := os.ReadFile(path)
	beside := map[string]string{path + "-wal": "the last changes", path + "-shm": "and where they are"}
	for p, says := range beside {
		if err := os.WriteFile(p, []byte(says), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var inTheWay []string // a folder where the last of them should go, whichever second it is
	for s := range 8 {
		p := path + ".before-rollback-" + time.Now().UTC().Add(time.Duration(s-1)*time.Second).Format("20060102T150405") + "-shm"
		if err := os.MkdirAll(filepath.Join(p, "x"), 0o750); err != nil {
			t.Fatal(err)
		}
		inTheWay = append(inTheWay, p)
	}
	if err := restoreDatabase(context.Background(), cfg, backup, r.Schema, nil); err == nil {
		t.Fatal("it went through")
	}
	for p, says := range beside {
		if raw, err := os.ReadFile(p); err != nil || string(raw) != says {
			t.Errorf("%s: %q, %v", filepath.Base(p), raw, err)
		}
	}
	if raw, _ := os.ReadFile(path); !bytes.Equal(raw, now) {
		t.Error("the database is another one")
	}
	if left, _ := filepath.Glob(path + ".before-rollback-*"); len(left) != len(inTheWay) {
		t.Errorf("left behind: %v", left)
	}

	// Without anything in the way, the one of now is kept with what belongs to it, by the names SQLite looks for.
	for _, p := range inTheWay {
		os.RemoveAll(p)
	}
	if err := restoreDatabase(context.Background(), cfg, backup, r.Schema, nil); err != nil {
		t.Fatal(err)
	}
	kept, _ := filepath.Glob(path + ".before-rollback-*-wal")
	if len(kept) != 1 {
		t.Fatalf("kept: %v", kept)
	}
	if raw, _ := os.ReadFile(strings.TrimSuffix(kept[0], "-wal")); !bytes.Equal(raw, now) {
		t.Error("the -wal file is not beside its database")
	}
	for p := range beside {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s would be taken for the older database's", filepath.Base(p))
		}
	}
}
