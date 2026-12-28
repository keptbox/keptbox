package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// The first copy of the database is of one with an account in it: a copy from before the setup would, put back, offer the setup and
// everybody's files to whoever comes first, and be the only one of that day.
func TestNoCopyOfTheDatabaseBeforeTheSetup(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	database := dbtest.Open(t, cfg.DBPath())
	if _, err := migrate.Run(t.Context(), database, migrate.Embedded(), filepath.Join(t.TempDir(), "b")); err != nil {
		t.Fatal(err)
	}
	a, d := auth.New(database), drive.New(database, cfg, log)
	round := func() []string {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			maintenance(ctx, log, cfg, database, a, d, preview.New(filepath.Join(cfg.StateDir(), "thumbs"), 1, log), &clock{db: database, drive: d, log: log}, sinceBoot(), &rounds{every: time.Hour, quiet: time.Hour, apart: time.Hour, rest: time.Hour}, time.Hour)
		}()
		time.Sleep(700 * time.Millisecond)
		cancel()
		<-done
		copies, err := filepath.Glob(filepath.Join(cfg.BackupDir(), "daily-*"))
		if err != nil {
			t.Fatal(err)
		}
		return copies
	}
	if got := round(); len(got) != 0 {
		t.Errorf("before the setup: %v", got)
	}
	if _, err := a.Setup(t.Context(), auth.NewUser{Username: "alice", Email: "a@example.com", Password: "correct horse battery"},
		func(tx *sql.Tx, u auth.User) error {
			_, err := d.CreateRoot(t.Context(), tx, u.ID, u.Username)
			return err
		}); err != nil {
		t.Fatal(err)
	}
	if got := round(); len(got) != 1 {
		t.Errorf("the same day, after it: %v", got)
	}
}

func TestAServerThatMayNotWriteItsDatabaseSaysWhatToDo(t *testing.T) {
	cfg := config.Config{DataDir: "/srv/kept"}
	err := explainStart(cfg, db.ErrReadOnly)
	if !errors.Is(err, db.ErrReadOnly) || !strings.Contains(err.Error(), "/srv/kept/.kept") {
		t.Error(err)
	}
}

// The image runs the server as a person, whatever it is told.
func TestTheImageNeverRunsTheServerAsRoot(t *testing.T) {
	raw, err := os.ReadFile("../../../deploy/entrypoint.sh")
	if err != nil {
		t.Skip("no image here:", err)
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip(err)
	}
	run := func(owner string, files bool, vars ...string) (who string, said string) {
		t.Helper()
		dir := t.TempDir()
		data, bin := filepath.Join(dir, "data"), filepath.Join(dir, "bin")
		for _, d := range []string{data, bin, filepath.Join(dir, "elsewhere")} {
			if err := os.Mkdir(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if files {
			os.WriteFile(filepath.Join(data, "a.txt"), []byte("mine"), 0o644)
		}
		for name, does := range map[string]string{"id": "echo 0", "stat": `case "$3" in */data) echo ` + owner + `;; *) echo 1234;; esac`, "chown": "exit 0", "su-exec": `echo "$1"`} {
			if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+does+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		script := filepath.Join(dir, "entrypoint.sh")
		os.WriteFile(script, []byte(strings.ReplaceAll(string(raw), "/data", data)), 0o755)
		for i, v := range vars {
			vars[i] = strings.ReplaceAll(v, "HERE", dir)
		}
		c := exec.Command("sh", script, "serve")
		c.Env = append([]string{"PATH=" + bin + ":" + os.Getenv("PATH")}, vars...)
		var errs strings.Builder
		c.Stderr = &errs
		out, _ := c.Output()
		return strings.TrimSpace(string(out)), errs.String()
	}
	for _, c := range []struct {
		owner string
		files bool
		vars  []string
		want  string
		says  string
	}{
		{"1001", true, nil, "1001:1001", ""},
		{"0", false, nil, "1000:1000", ""},
		{"0", false, []string{"KEPT_UID=1002", "KEPT_GID=1003"}, "1002:1003", ""},
		{"0", false, []string{"KEPT_UID=0", "KEPT_GID=0"}, "1000:1000", "KEPT_UID=0"},
		{"0", false, []string{"KEPT_UID=root"}, "1000:1000", "KEPT_UID=root"},
		{"0", false, []string{"KEPT_UID=00"}, "1000:1000", "KEPT_UID=00"},
		{"0", true, nil, "", "belongs to root"},
		{"0", true, []string{"KEPT_DATA_DIR=HERE/elsewhere"}, "1234:1234", ""},
		{"1001", true, []string{"KEPT_DATA_DIR=HERE/not there"}, "1001:1001", ""},
	} {
		if who, said := run(c.owner, c.files, c.vars...); who != c.want || !strings.Contains(said, c.says) || c.says == "" && said != "" {
			t.Errorf("%+v: ran as %q, said %q", c, who, said)
		}
	}
}
