package config

import (
	"io"
	"log/slog"
	"path/filepath"
	"slices"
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
