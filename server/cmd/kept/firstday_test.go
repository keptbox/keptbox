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
	given := ""
	run := func(owner string, files bool, vars ...string) (who string, said string) {
		t.Helper()
		dir := t.TempDir()
		data, bin := filepath.Join(dir, "data"), filepath.Join(dir, "bin")
		for _, d := range []string{data, bin, filepath.Join(dir, "elsewhere"), filepath.Join(dir, "fast"), filepath.Join(dir, "full-fast")} {
			if err := os.Mkdir(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		os.WriteFile(filepath.Join(dir, "full-fast", "a.txt"), []byte("mine"), 0o644)
		if files {
			os.WriteFile(filepath.Join(data, "a.txt"), []byte("mine"), 0o644)
		}
		for name, does := range map[string]string{"id": "echo 0", "stat": `case "$3" in */data) echo ` + owner + `;; */fast | */full-fast) echo 0;; *) echo 1234;; esac`, "chown": `echo "$1 ${2##*/}" >> "$GIVEN"; case "$2" in */fast) exit 1;; esac`, "su-exec": `echo "$1"`} {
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
		c.Env = append([]string{"PATH=" + bin + ":" + os.Getenv("PATH"), "GIVEN=" + filepath.Join(dir, "given")}, vars...)
		var errs strings.Builder
		c.Stderr = &errs
		out, _ := c.Output()
		gave, _ := os.ReadFile(filepath.Join(dir, "given"))
		given = strings.TrimSpace(string(gave))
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
	// The folder for the database (KEPT_FAST_DIR), made by Docker as root: it goes to the same user, and only while it is empty. That it could
	// not be given away is the server's to say.
	for _, c := range []struct{ owner, fast, want, gave string }{
		{"1001", "HERE/fast", "1001:1001", "1001:1001 fast"},
		{"0", "HERE/fast", "1000:1000", "1000:1000 data\n1000:1000 fast"},
		{"1001", "HERE/full-fast", "1001:1001", ""},
		{"1001", "HERE/elsewhere", "1001:1001", ""}, // somebody else's
		{"1001", "HERE/not there", "1001:1001", ""},
		{"1001", "off", "1001:1001", ""},
	} {
		if who, said := run(c.owner, false, "KEPT_FAST_DIR="+c.fast); who != c.want || given != c.gave || said != "" {
			t.Errorf("%+v: ran as %q, gave %q, said %q", c, who, given, said)
		}
	}
}

// `rclone` in the image runs as whoever the server runs as, with settings both of them find and may write
// (ADR 0124), and leaves settings somebody has already where they are.
func TestTheImagesRcloneSharesItsSettingsWithTheServer(t *testing.T) {
	raw, err := os.ReadFile("../../../deploy/rclone.sh")
	if err != nil {
		t.Skip("no image here:", err)
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip(err)
	}
	const ours = "/.kept/rclone/rclone.conf"
	for _, c := range []struct {
		name  string
		id    string // who runs it
		owner string // whose the data folder is
		make  string // what is there before
		vars  []string
		want  string // what ran, and with which settings
		says  string
	}{
		{"root becomes the owner of the data", "0", "1001", "data/.kept/", nil, "su-exec 1001:1001 HERE/rclone.sh config show my cloud:", ""},
		{"never as root", "0", "0", "data/.kept/", nil, "", "belongs to root"},
		{"beside the data", "1000", "1000", "data/.kept/", nil, "rclone config show my cloud: HERE/data" + ours, ""},
		{"the data was moved", "1000", "1000", "data/location disk/.kept/", nil, "rclone config show my cloud: HERE/disk" + ours, ""},
		{"its disk is away", "1000", "1000", "data/location data/.kept/", nil, "", "HERE/disk"},
		{"another data folder", "1000", "1000", "disk/.kept/", []string{"KEPT_DATA_DIR=HERE/disk"}, "rclone config show my cloud: HERE/disk" + ours, ""},
		{"nothing set up yet", "1000", "1000", "", nil, "", "set it up first"},
		{"settings named by hand", "1000", "1000", "data/.kept/", []string{"RCLONE_CONFIG=/my/own.conf"}, "rclone config show my cloud: /my/own.conf", ""},
		{"a folder mounted where rclone looks", "1000", "1000", "data/.kept/ home/.config/rclone/rclone.conf", nil, "rclone config show my cloud: its own", ""},
		{"the same, by XDG", "1000", "1000", "data/.kept/ xdg/rclone/rclone.conf", []string{"XDG_CONFIG_HOME=HERE/xdg"}, "rclone config show my cloud: its own", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			here := func(s string) string { return strings.ReplaceAll(s, "HERE", dir) }
			for _, d := range []string{"data", "bin", "home"} {
				os.Mkdir(filepath.Join(dir, d), 0o755)
			}
			for _, p := range strings.Fields(c.make) {
				full := filepath.Join(dir, p)
				if strings.HasSuffix(p, "/") {
					os.MkdirAll(full, 0o755)
					continue
				}
				os.MkdirAll(filepath.Dir(full), 0o755)
				os.WriteFile(full, []byte(here("HERE/disk\n")), 0o600)
			}
			for name, does := range map[string]string{
				"id": "echo " + c.id, "stat": "echo " + c.owner, "su-exec": `echo su-exec "$@"`,
				"real": `echo rclone "$@" "${RCLONE_CONFIG:-its own}"`,
			} {
				if err := os.WriteFile(filepath.Join(dir, "bin", name), []byte("#!/bin/sh\n"+does+"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			script := filepath.Join(dir, "rclone.sh")
			text := strings.NewReplacer("/usr/bin/rclone", filepath.Join(dir, "bin", "real"), "/data", filepath.Join(dir, "data")).Replace(string(raw))
			os.WriteFile(script, []byte(text), 0o755)
			cmd := exec.Command("sh", script, "config", "show", "my cloud:")
			cmd.Env = []string{"PATH=" + filepath.Join(dir, "bin") + ":" + os.Getenv("PATH"), "HOME=" + filepath.Join(dir, "home")}
			for _, v := range c.vars {
				cmd.Env = append(cmd.Env, here(v))
			}
			var errs strings.Builder
			cmd.Stderr = &errs
			out, err := cmd.Output()
			if got := strings.TrimSpace(string(out)); got != here(c.want) || (err == nil) != (c.want != "") || !strings.Contains(errs.String(), here(c.says)) || c.says == "" && errs.Len() > 0 {
				t.Errorf("ran %q (%v), said %q; want %q", got, err, errs.String(), here(c.want))
			}
			made := strings.Contains(c.want, ours)
			for _, d := range []string{"data", "disk"} {
				st, err := os.Stat(filepath.Join(dir, d, ".kept", "rclone"))
				if wanted := made && strings.Contains(c.want, "HERE/"+d+ours); (err == nil) != wanted {
					t.Errorf("a settings folder in %s: %v, want %v", d, err == nil, wanted)
				} else if wanted && st.Mode().Perm() != 0o700 {
					t.Errorf("the settings folder is open to others: %v", st.Mode())
				}
			}
		})
	}
}

// What a full disk made the server give up is set aside again within a minute of somebody being there, not at the next round: the disk can be
// full again by then.
func TestTheRoomIsSetAsideAgainSoon(t *testing.T) {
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
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		maintenance(ctx, log, cfg, database, a, d, preview.New(filepath.Join(cfg.StateDir(), "thumbs"), 1, log), &clock{db: database, drive: d, log: log}, sinceBoot(), &rounds{every: time.Hour, quiet: time.Hour, apart: time.Hour, rest: time.Hour}, 50*time.Millisecond)
	}()
	defer func() { cancel(); <-done }()
	there := func(within time.Duration) bool {
		for end := time.Now().Add(within); ; time.Sleep(10 * time.Millisecond) {
			_, one := os.Stat(filepath.Join(cfg.StateDir(), "reserve"))
			_, last := os.Stat(filepath.Join(cfg.StateDir(), "reserve-last"))
			if one == nil && last == nil {
				return true
			}
			if time.Now().After(end) {
				return false
			}
		}
	}
	if !there(20 * time.Second) {
		t.Skip("there is not so much room on this disk")
	}
	d.ReleaseBallast(false)
	if there(3 * time.Second) {
		t.Fatal("written with nobody here: the disk could not rest")
	}
	d.Used()
	stop := time.AfterFunc(100*time.Millisecond, d.Used)
	defer stop.Stop()
	if !there(20 * time.Second) {
		t.Fatal("it is not set aside again")
	}
}
