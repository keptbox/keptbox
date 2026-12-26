package config

import (
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDefaults(t *testing.T) {
	c, err := Load(nil, env(nil), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8080" || c.LogLevel != slog.LevelInfo || c.LogFormat != "text" {
		t.Fatalf("unexpected defaults %+v", c)
	}
	if !filepath.IsAbs(c.DataDir) {
		t.Fatalf("data dir %q should be absolute", c.DataDir)
	}
}

func TestFlagsOverrideEnv(t *testing.T) {
	c, err := Load([]string{"-listen", ":9000"},
		env(map[string]string{"KEPT_LISTEN": ":7000", "KEPT_DATA_DIR": "/srv/kept", "KEPT_LOG_LEVEL": "debug"}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":9000" {
		t.Errorf("listen = %q, want flag value", c.Listen)
	}
	if c.DataDir != "/srv/kept" || c.LogLevel != slog.LevelDebug {
		t.Errorf("env not applied: %+v", c)
	}
	if c.DBPath() != "/srv/kept/.kept/db.sqlite" {
		t.Errorf("db path %q", c.DBPath())
	}
}

func TestInvalidValues(t *testing.T) {
	for _, args := range [][]string{
		{"-log-level", "loud"},
		{"-log-format", "xml"},
		{"stray"},
	} {
		if _, err := Load(args, env(nil), io.Discard); err == nil {
			t.Errorf("%v: expected error", args)
		}
	}
}

func TestPublicURL(t *testing.T) {
	c, err := Load([]string{"-public-url", "https://Kept.example.com/"}, env(nil), io.Discard)
	if err != nil || c.PublicURL != "https://Kept.example.com" {
		t.Fatalf("%q %v", c.PublicURL, err)
	}
	for _, bad := range []string{"kept.example.com", "ftp://x", "https://", "https://x/sub/path"} {
		if _, err := Load([]string{"-public-url", bad}, env(nil), io.Discard); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDisks(t *testing.T) {
	c, err := Load([]string{"-data-dir", "/srv/kept", "-disks", "alice:Photos=/mnt/d/Photos;bob:Old Backup=/mnt/e/;"}, env(nil), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := []Disk{{"alice", "Photos", "/mnt/d/Photos"}, {"bob", "Old Backup", "/mnt/e"}}
	if !slices.Equal(c.Disks, want) {
		t.Fatalf("%+v", c.Disks)
	}
	for _, bad := range []string{"nothing", "alice=/mnt/d", ":Photos=/mnt/d", "alice:=/mnt/d", "alice:a/b=/mnt/d", "alice:Photos=relative",
		"alice:Photos=/srv/kept", "alice:Photos=/srv", "alice:Photos=/", "alice:Photos=/srv/kept/files/bob"} {
		if _, err := Load([]string{"-data-dir", "/srv/kept", "-disks", bad}, env(nil), io.Discard); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// New versions are asked about at the official address unless the server's settings say otherwise
// (ADR 0049); "off" means never.
func TestUpdateAddress(t *testing.T) {
	for env, want := range map[string]string{"": OfficialUpdates, "off": "", "OFF": "", "https://example.com/k.json": "https://example.com/k.json"} {
		vars := map[string]string{"KEPT_DATA_DIR": t.TempDir()}
		if env != "" {
			vars["KEPT_UPDATE_URL"] = env
		}
		c, err := Load(nil, func(k string) string { return vars[k] }, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if c.UpdateURL != want {
			t.Errorf("KEPT_UPDATE_URL=%q: %q", env, c.UpdateURL)
		}
	}
	if c, _ := Load([]string{"--update-url", "off"}, func(string) string { return "" }, io.Discard); c.UpdateURL != "" {
		t.Errorf("--update-url off: %q", c.UpdateURL)
	}
}

func TestScanInterval(t *testing.T) {
	for _, c := range []struct {
		flag, env string
		want      time.Duration
	}{{"", "", ScanAuto}, {"", "auto", ScanAuto}, {"", "12h", 12 * time.Hour}, {"", "0", 0}, {"15m", "12h", 15 * time.Minute}, {"auto", "12h", ScanAuto}} {
		var args []string
		if c.flag != "" {
			args = []string{"-scan-interval", c.flag}
		}
		got, err := Load(args, env(map[string]string{"KEPT_SCAN_INTERVAL": c.env}), io.Discard)
		if err != nil || got.ScanInterval != c.want {
			t.Errorf("%+v: %v %v", c, got.ScanInterval, err)
		}
	}
	if _, err := Load([]string{"-scan-interval", "-5m"}, env(nil), io.Discard); err == nil {
		t.Error("took less than nothing")
	}
}

// How long to keep what is deleted is never guessed, nor does a very long time become a short one.
func TestDaysToKeep(t *testing.T) {
	for v, want := range map[string]int{"": 30, "7": 7, "0": 0, "-1": 0, "36500": 36500, "213504": 36500, "106752": 36500} {
		c, err := Load(nil, env(map[string]string{"KEPT_TRASH_DAYS": v}), io.Discard)
		if err != nil || c.TrashDays != want {
			t.Errorf("KEPT_TRASH_DAYS=%q: %d, %v", v, c.TrashDays, err)
		}
		if kept := time.Duration(c.TrashDays) * 24 * time.Hour; kept < 0 || want > 0 && kept < 7*24*time.Hour {
			t.Errorf("KEPT_TRASH_DAYS=%q keeps for %v", v, kept)
		}
	}
	for _, key := range []string{"KEPT_TRASH_DAYS", "KEPT_VERSION_DAYS"} {
		for _, v := range []string{"never", "30d", "1e3", "99999999999999999999"} {
			if _, err := Load(nil, env(map[string]string{key: v}), io.Discard); err == nil || !strings.Contains(err.Error(), key) {
				t.Errorf("%s=%s: %v", key, v, err)
			}
			by := "--" + strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(key, "KEPT_"), "_", "-"))
			if c, err := Load([]string{by, "12"}, env(map[string]string{key: v}), io.Discard); err != nil || c.TrashDays != 12 && c.VersionDays != 12 {
				t.Errorf("%s=%s, but %s says it: %v", key, v, by, err)
			}
			if _, err := Load([]string{"--help"}, env(map[string]string{key: v}), io.Discard); !errors.Is(err, flag.ErrHelp) {
				t.Errorf("no help with %s=%s: %v", key, v, err)
			}
		}
	}
}

// A switch is read as people write one. What cannot be read is said, and the server starts with what it does by itself.
func TestSwitches(t *testing.T) {
	for v, want := range map[string]bool{"true": true, "TRUE": true, "1": true, "on": true, "Yes": true, "false": false, "FALSE": false, "0": false, "off": false, "No": false} {
		var said strings.Builder
		c, err := Load(nil, env(map[string]string{"KEPT_WATCH": v, "KEPT_TRUST_PROXY": v, "KEPT_DATA_DIR": "/srv/kept", "KEPT_ASK_DISK": v}), &said)
		if err != nil || c.Watch != want || c.TrustProxy != want || c.DataDirGiven == want || said.Len() > 0 {
			t.Errorf("%s: %+v %v %s", v, c, err, said.String())
		}
		if SwitchedOff(v) == want {
			t.Errorf("SwitchedOff(%q)", v)
		}
	}
	if SwitchedOff("") || SwitchedOff("perhaps") {
		t.Error("off without a word")
	}
	for key, v := range map[string]string{"KEPT_WATCH": "perhaps", "KEPT_TRUST_PROXY": "perhaps", "KEPT_SCAN_INTERVAL": "-5m", "KEPT_PREVIEW_WORKERS": "many"} {
		var said strings.Builder
		c, err := Load(nil, env(map[string]string{key: v}), &said)
		if err != nil || !c.Watch || c.TrustProxy || c.ScanInterval != ScanAuto || c.PreviewWorkers < 1 || !strings.Contains(said.String(), key) {
			t.Errorf("%s=%s: %+v %v %s", key, v, c, err, said.String())
		}
	}
	if c, _ := Load(nil, env(map[string]string{"KEPT_PREVIEW_WORKERS": "1000000"}), io.Discard); c.PreviewWorkers != 64 {
		t.Errorf("%d workers", c.PreviewWorkers)
	}
}

// Through a link too, no disk shows the data folder, and no backup goes into it.
func TestLinksToTheDataFolder(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "disk", "kept")
	if err := os.MkdirAll(filepath.Join(data, ".kept"), 0o750); err != nil {
		t.Fatal(err)
	}
	links := map[string]string{"to-data": data, "to-state": filepath.Join(data, ".kept"), "to-disk": filepath.Join(dir, "disk")}
	for name, to := range links {
		if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ data, disk string }{{data, "to-data"}, {data, "to-state"}, {data, "to-disk"}, {filepath.Join(dir, "to-data"), "disk"},
		{filepath.Join(dir, "to-data"), "disk/kept/.kept"}, {filepath.Join(dir, "to-disk", "new"), "disk"}} {
		if _, err := Load([]string{"-data-dir", c.data, "-disks", "bob:Films=" + filepath.Join(dir, c.disk)}, env(nil), io.Discard); err == nil {
			t.Errorf("%+v was accepted", c)
		}
	}
	if _, err := Load([]string{"-data-dir", data, "-backup-targets", "b=" + filepath.Join(dir, "to-data", "backup")}, env(nil), io.Discard); err == nil {
		t.Error("a backup inside the data folder was accepted")
	}
	if _, err := Load([]string{"-data-dir", data, "-disks", "bob:Films=" + filepath.Join(dir, "films"), "-backup-targets", "b=" + filepath.Join(dir, "backup")}, env(nil), io.Discard); err != nil {
		t.Error(err)
	}
}
