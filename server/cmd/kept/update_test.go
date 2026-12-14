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
	if err := os.WriteFile(backup, []byte("the database before the upgrade"), 0o640); err != nil {
		t.Fatal(err)
	}
	return exe, cfg, r, backup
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
	exe, cfg, _, _ := rollbackSetup(t)
	now, _ := os.ReadFile(cfg.DBPath())
	if err := rollback(context.Background(), exe, cfg.DataDir, true, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(says(t, exe), "v1.0.0") {
		t.Error("the binary did not go back")
	}
	if got, _ := os.ReadFile(cfg.DBPath()); string(got) != "the database before the upgrade" {
		t.Error("the database did not go back")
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
	if got, _ := os.ReadFile(cfg.DBPath()); string(got) == "the database before the upgrade" {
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
