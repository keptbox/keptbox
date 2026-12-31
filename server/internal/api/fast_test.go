package api_test

import (
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/disks"
)

// withFast puts the database into dir, as a start with KEPT_FAST_DIR=dir (ADR 0139).
func withFast(t *testing.T, c *config.Config, dir string) {
	t.Helper()
	err := c.EnsureDirs()
	if err == nil {
		err = c.BeginFast(dir)
	}
	if err == nil {
		err = c.SwitchFast(dir)
	}
	if err == nil {
		*c, err = c.WithFast(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	c.FastWanted = dir
}

// setupFast is a new server whose database is in a fast folder already, asked where the files go.
func setupFast(t *testing.T, big string) (*client, config.Config, *atomic.Int32) {
	t.Helper()
	var cfg config.Config
	restarts := &atomic.Int32{}
	srv, _ := newServerDeps(t, func(c *config.Config) {
		c.Signpost = c.DataDir
		withFast(t, c, t.TempDir())
		cfg = *c
	}, func(d *api.Deps) {
		d.Restart = func() { restarts.Add(1) }
		d.Places = func(current string) []disks.Place {
			return []disks.Place{{Path: current, Current: true, Writable: true}, {Path: big, Writable: true}}
		}
	})
	jar, _ := cookiejar.New(nil)
	return &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}, cfg, restarts
}

func TestTheFastFolderGoesWithTheDiskThatIsChosen(t *testing.T) {
	big := t.TempDir()
	c, cfg, restarts := setupFast(t, big)
	c.expect(c.do("POST", "/api/v1/setup/location", `{"path":"`+big+`"}`), http.StatusAccepted)
	folder, err := config.Follow(cfg.Signpost)
	if err != nil || folder != filepath.Join(big, "keptbox") || restarts.Load() != 1 {
		t.Fatalf("%q %v", folder, err)
	}
	next, err := config.Config{DataDir: folder}.WithFast("")
	if err != nil || next.FastDir != cfg.FastDir || next.DBPath() != cfg.DBPath() {
		t.Fatalf("the next start has its database at %s, not at %s: %v", next.DBPath(), cfg.DBPath(), err)
	}
	if _, err := os.Lstat(filepath.Join(folder, ".kept", "db.sqlite")); err == nil {
		t.Fatal("a second, empty database lies on the disk")
	}
}

// A server that comes back after a reinstall: the disk has everything, its database with it.
func TestADiskWithDataKeepsItsDatabaseWhenAFastFolderIsThere(t *testing.T) {
	big := t.TempDir()
	c, cfg, _ := setupFast(t, big)
	old := config.Config{DataDir: filepath.Join(big, "keptbox")}
	if err := old.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old.DBPath(), []byte("everything"), 0o640); err != nil {
		t.Fatal(err)
	}
	c.expect(c.do("POST", "/api/v1/setup/location", `{"path":"`+big+`"}`), http.StatusAccepted)
	if data, err := os.ReadFile(old.DBPath()); err != nil || string(data) != "everything" {
		t.Fatalf("%q %v", data, err)
	}
	next, err := config.Config{DataDir: old.DataDir}.WithFast("")
	if err != nil || next.DBPath() != old.DBPath() {
		t.Fatalf("until it is taken over, the database is the disk's own, not %s: %v", next.DBPath(), err)
	}
	if next, err = (config.Config{DataDir: old.DataDir}).WithFast(cfg.FastDir); err != nil || !next.Unfinished(cfg.FastDir) {
		t.Fatalf("the next start would refuse the fast folder: %v", err)
	}
}

// The disk that is chosen holds the database of this server, or belongs to one whose fast folder is away.
func TestADiskThatWouldLeaveTheDatabaseBehindIsRefused(t *testing.T) {
	for name, make := range map[string]func(t *testing.T, folder string, cfg config.Config){
		"a fast folder": func(t *testing.T, folder string, _ config.Config) {
			other := config.Config{DataDir: t.TempDir()}
			withFast(t, &other, folder)
		},
		"one whose fast folder is away": func(t *testing.T, folder string, _ config.Config) {
			other := config.Config{DataDir: folder}
			withFast(t, &other, t.TempDir())
			if err := os.RemoveAll(other.FastDir); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			big := t.TempDir()
			c, cfg, restarts := setupFast(t, big)
			folder := filepath.Join(big, "keptbox")
			if err := os.MkdirAll(folder, 0o750); err != nil {
				t.Fatal(err)
			}
			make(t, folder, cfg)
			var said struct{ Error struct{ Code string } }
			c.expect(c.do("POST", "/api/v1/setup/location", `{"path":"`+big+`"}`), http.StatusConflict).json(&said)
			if said.Error.Code != "disk_not_usable" {
				t.Fatalf("%+v", said)
			}
			if got, _ := config.Follow(cfg.Signpost); got == folder || restarts.Load() != 0 {
				t.Fatalf("went there all the same: %q", got)
			}
		})
	}
}

func TestTheAdministratorSeesTheRoomInTheFastFolder(t *testing.T) {
	var over map[string]any
	fast := t.TempDir()
	srv, _ := newServerDeps(t, func(c *config.Config) { withFast(t, c, fast) }, nil)
	jar, _ := cookiejar.New(nil)
	admin := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	admin.setup()
	admin.expect(admin.do("GET", "/api/v1/admin/overview", ""), 200).json(&over)
	if free, _ := over["fast_free"].(float64); over["fast_dir"] != fast || free <= 0 || over["fast_total"].(float64) < free {
		t.Fatalf("%v", over)
	}
	if os.Getenv("KEPT_TEST_FAST") != "" {
		return
	}
	over = nil
	plain := newServerWith(t, nil)
	jar, _ = cookiejar.New(nil)
	admin = &client{t: t, url: plain.URL, c: &http.Client{Jar: jar}}
	admin.setup()
	admin.expect(admin.do("GET", "/api/v1/admin/overview", ""), 200).json(&over)
	for _, key := range []string{"fast_dir", "fast_free", "fast_total"} {
		if _, there := over[key]; there {
			t.Fatalf("%s without a fast folder: %v", key, over)
		}
	}
}
