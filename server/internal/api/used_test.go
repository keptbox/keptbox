package api_test

import (
	"net/http"
	"net/http/cookiejar"
	"testing"
	"time"
)

// Who uses KeptBox, and who only waits for news (ADR 0100): what came to a disk is scanned for the first.
func TestWhoCountsAsUsingIt(t *testing.T) {
	srv, d := newServerDrive(t, nil)
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	box := c.mkdir(root, "Box")
	l := c.link(box.ID, `{"allow_download":true}`)
	visitor := c.anon()
	counts := func(who *client, method, path string, headers ...string) bool {
		t.Helper()
		before := d.LastUse()
		time.Sleep(2 * time.Millisecond)
		who.do(method, path, "", headers...)
		return d.LastUse().After(before)
	}
	desktop := []string{"User-Agent", "KeptBox-Desktop (laptop; Linux)"}
	for path, want := range map[string]bool{
		"/api/v1/changes?cursor=0": false, "/api/v1/me": true, "/api/v1/me/disks": true, "/api/v1/nodes/" + root + "/children": true, "/api/v1/albums": true,
	} {
		if got := counts(c, "GET", path); got != want {
			t.Errorf("a page, %s: %v", path, got)
		}
	}
	for path, want := range map[string]bool{
		"/api/v1/changes?cursor=0": false, "/api/v1/me": false, "/api/v1/me/disks": false, "/api/v1/nodes/" + root + "/children": false,
	} {
		if got := counts(c, "GET", path, desktop...); got != want {
			t.Errorf("a computer, %s: %v", path, got)
		}
	}
	if !counts(c, "POST", "/api/v1/uploads", desktop...) {
		t.Error("a computer that sends something does not count")
	}
	if !counts(visitor, "GET", pub(l.Token, "")) {
		t.Error("whoever opens a link does not count")
	}
	// Whoever is not let in is nobody: a server on the internet is knocked at all night.
	for _, path := range []string{"/api/v1/me", "/api/v1/nodes/" + root + "/children", "/api/v1/health", "/", "/dav/", "/api/v1/public/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"} {
		if counts(visitor, "GET", path) {
			t.Errorf("a stranger at %s counts", path)
		}
	}
}
