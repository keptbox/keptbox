package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/disks"
)

// The disk under a running server goes away: nothing may be written in its place, and a file that
// only cannot be reached must not be reported as gone.
func TestAMissingDiskIsSaidAndNothingIsWrittenInItsPlace(t *testing.T) {
	var cfg config.Config
	srv := newServerWith(t, func(c *config.Config) { cfg = *c })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	// The data disk goes, its state folder with it (and on SQLite the database in it).
	state := cfg.StateDir()
	if err := os.Rename(state, state+".away"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Rename(state+".away", state) })

	deadline := time.Now().Add(5 * time.Second)
	var r resp
	for time.Now().Before(deadline) {
		if r = c.do("GET", "/api/v1/me", ""); r.StatusCode == http.StatusServiceUnavailable {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var body struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(r.body, &body); err != nil || body.Error.Code != "storage_offline" || !strings.Contains(body.Error.Message, "connected") {
		t.Fatalf("%d %s", r.StatusCode, r.body)
	}
	if r := c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "5"); r.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("upload: %d %s", r.StatusCode, r.body)
	}
	if _, err := os.Stat(state); err == nil {
		t.Fatal("a folder was made where the disk should be")
	}
	if r := c.do("GET", "/api/v1/health", ""); r.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("health: %d", r.StatusCode)
	}
	if r := c.do("GET", "/api/v1/setup", ""); r.StatusCode != http.StatusOK {
		t.Fatalf("the web app must still be able to ask: %d", r.StatusCode)
	}
	if err := os.Rename(state+".away", state); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if r = c.do("GET", "/api/v1/me", ""); r.StatusCode == http.StatusOK {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("did not come back by itself: %d", r.StatusCode)
}

// A machine with a memory card and a big disk, for the first question of a new server.
func setupOn(t *testing.T, big string, writable bool) (*client, config.Config, *atomic.Int32) {
	t.Helper()
	var cfg config.Config
	restarts := &atomic.Int32{}
	srv, _ := newServerDeps(t, func(c *config.Config) {
		c.Signpost = c.DataDir
		cfg = *c
	}, func(d *api.Deps) {
		d.Restart = func() { restarts.Add(1) }
		d.Places = func(current string) []disks.Place {
			return []disks.Place{{Path: current, Current: true, Writable: true, Card: true, FreeBytes: 40}, {Path: big, Writable: writable, Recommended: writable, FreeBytes: 900}}
		}
	})
	jar, _ := cookiejar.New(nil)
	return &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}, cfg, restarts
}

func TestANewServerAsksForTheDisk(t *testing.T) {
	big := t.TempDir()
	c, cfg, restarts := setupOn(t, big, true)
	var state struct {
		NeedsSetup bool `json:"needs_setup"`
		Places     []disks.Place
	}
	c.expect(c.do("GET", "/api/v1/setup", ""), http.StatusOK).json(&state)
	if !state.NeedsSetup || len(state.Places) != 2 {
		t.Fatalf("%+v", state)
	}
	c.expect(c.do("POST", "/api/v1/setup/location", `{"path":"`+big+`"}`), http.StatusAccepted)
	if restarts.Load() != 1 {
		t.Fatal("no restart")
	}
	got, err := config.Follow(cfg.Signpost)
	if err != nil || got != filepath.Join(big, "keptbox") {
		t.Fatalf("%q %v", got, err)
	}
}

func TestStayingOnTheCurrentDiskChangesNothing(t *testing.T) {
	c, cfg, restarts := setupOn(t, t.TempDir(), true)
	c.expect(c.do("POST", "/api/v1/setup/location", `{"path":"`+cfg.DataDir+`"}`), http.StatusNoContent)
	if restarts.Load() != 0 {
		t.Fatal("restarted for nothing")
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "location")); err == nil {
		t.Fatal("wrote a signpost")
	}
}

func TestOnlyADiskFromTheListCanBeChosen(t *testing.T) {
	other := t.TempDir()
	c, cfg, restarts := setupOn(t, t.TempDir(), true)
	for _, path := range []string{other, "/etc", "/", "../../etc", ""} {
		body, _ := json.Marshal(map[string]string{"path": path})
		c.expect(c.do("POST", "/api/v1/setup/location", string(body)), http.StatusBadRequest)
	}
	if entries, _ := os.ReadDir(other); len(entries) != 0 || restarts.Load() != 0 {
		t.Fatal("reached a folder that was not offered")
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "location")); err == nil {
		t.Fatal("wrote a signpost")
	}
}

func TestADiskThatCannotBeWrittenIsRefused(t *testing.T) {
	big := t.TempDir()
	c, _, restarts := setupOn(t, big, false)
	c.expect(c.do("POST", "/api/v1/setup/location", `{"path":"`+big+`"}`), http.StatusForbidden)
	if restarts.Load() != 0 {
		t.Fatal("restarted")
	}
}

// After the first account the question is closed: nobody may send a running server elsewhere.
func TestTheDiskCannotBeChangedOnceThereIsAnAccount(t *testing.T) {
	big := t.TempDir()
	c, cfg, restarts := setupOn(t, big, true)
	c.setup()
	c.anon().expect(c.anon().do("POST", "/api/v1/setup/location", `{"path":"`+big+`"}`), http.StatusConflict)
	c.expect(c.do("POST", "/api/v1/setup/location", `{"path":"`+big+`"}`), http.StatusConflict)
	var state struct {
		Places []disks.Place
	}
	c.expect(c.do("GET", "/api/v1/setup", ""), http.StatusOK).json(&state)
	if len(state.Places) != 0 || restarts.Load() != 0 {
		t.Fatalf("%+v", state)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "location")); err == nil {
		t.Fatal("wrote a signpost")
	}
}

func TestAnotherSiteCannotChooseTheDisk(t *testing.T) {
	big := t.TempDir()
	c, _, _ := setupOn(t, big, true)
	c.expect(c.do("POST", "/api/v1/setup/location", `{"path":"`+big+`"}`, "Sec-Fetch-Site", "cross-site"), http.StatusForbidden)
}

func TestWhoeverNamedTheFolderIsNotAsked(t *testing.T) {
	srv, _ := newServerDeps(t, func(x *config.Config) { x.DataDirGiven = true }, func(d *api.Deps) {
		d.Restart = func() {}
		d.Places = func(string) []disks.Place { return []disks.Place{{Current: true}, {Path: "/mnt/big", Writable: true}} }
	})
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	var state struct {
		Places []disks.Place
	}
	c.expect(c.do("GET", "/api/v1/setup", ""), http.StatusOK).json(&state)
	if len(state.Places) != 0 {
		t.Fatalf("%+v", state)
	}
	c.expect(c.do("POST", "/api/v1/setup/location", `{"path":"/mnt/big"}`), http.StatusConflict)
}

func TestAServerThatAlreadyChoseIsNotAskedAgain(t *testing.T) {
	srv, _ := newServerDeps(t, func(x *config.Config) {
		x.Signpost = t.TempDir() // the data is not in the folder named at start
	}, func(d *api.Deps) {
		d.Restart = func() {}
		d.Places = func(string) []disks.Place { return []disks.Place{{Current: true}, {}} }
	})
	jar, _ := cookiejar.New(nil)
	again := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	var state struct {
		Places []disks.Place
	}
	again.expect(again.do("GET", "/api/v1/setup", ""), http.StatusOK).json(&state)
	if len(state.Places) != 0 {
		t.Fatalf("%+v", state)
	}
}
