package api_test

import (
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
)

// Over WebDAV a full or a read-only disk has its own answer for every way of writing: "not allowed", as the package would
// say, makes a program give the file up for good.
func TestWebDAVSaysWhenTheDiskTakesNothing(t *testing.T) {
	if dbtest.OnPostgres() {
		t.Skip("the disk is made full with a trigger of SQLite's")
	}
	var reserve string
	var deps api.Deps
	srv, _ := newServerDeps(t, func(c *config.Config) { reserve = filepath.Join(c.StateDir(), "reserve") }, func(d *api.Deps) { deps = *d })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	user, secret, _ := c.appPassword("test")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(201, "MKCOL", "/a", "")
	d.expect(201, "PUT", "/a/one.txt", "one")
	d.expect(201, "PUT", "/two.txt", "two")
	for _, now := range []struct {
		says   string
		status int
	}{{"database or disk is full", 507}, {"attempt to write a readonly database", 503}} {
		for _, on := range []string{"INSERT", "UPDATE"} {
			if _, err := deps.DB.Exec(`CREATE TRIGGER full_` + on + ` BEFORE ` + on + ` ON nodes BEGIN SELECT RAISE(ABORT, '` + now.says + `'); END`); err != nil {
				t.Fatal(err)
			}
		}
		for _, w := range [][]string{
			{"MKCOL", "/b", ""}, {"PUT", "/new.txt", "new"}, {"DELETE", "/two.txt", ""},
			{"MOVE", "/two.txt", "", "Destination", c.url + "/dav/a/two.txt"}, {"COPY", "/two.txt", "", "Destination", c.url + "/dav/a/two.txt"},
		} {
			if err := os.WriteFile(reserve, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if res, b := d.do(w[0], w[1], w[2], w[3:]...); res.StatusCode != now.status {
				t.Errorf("%s with %q: %d %s", w[0], now.says, res.StatusCode, b)
			}
			// What is sent does not get the room that is given up for people: it would fill it (ADR 0135).
			if _, err := os.Stat(reserve); (err != nil) != (now.status == 507 && w[0] != "PUT") {
				t.Errorf("%s with %q: the reserve: %v", w[0], now.says, err)
			}
		}
		for _, on := range []string{"INSERT", "UPDATE"} {
			if _, err := deps.DB.Exec(`DROP TRIGGER full_` + on); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := d.expect(200, "GET", "/two.txt", ""); got != "two" {
		t.Fatalf("the file: %q", got)
	}
}
