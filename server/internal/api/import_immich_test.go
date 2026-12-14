package api_test

import (
	"net/http"
	"testing"
)

// Immich through the API (ADR 0055): the key is asked for, this server is not reached through it, and
// someone signed out starts nothing. The key is in no answer.
func TestImmichImportIsCheckedBeforeItStarts(t *testing.T) {
	c := newClient(t)
	c.setup()
	code := func(body string, want int) string {
		var e struct {
			Error struct{ Code, Message string }
		}
		c.expect(c.do("POST", "/api/v1/me/import", body), want).json(&e)
		return e.Error.Code
	}
	if got := code(`{"kind":"immich","url":"https://photos.example.org"}`, 400); got != "bad_request" {
		t.Fatalf("no key: %s", got)
	}
	if got := code(`{"kind":"immich","url":"http://127.0.0.1:2283","api_key":"the-secret-key"}`, 400); got != "import_forbidden" {
		t.Fatalf("this server: %s", got)
	}
	if got := code(`{"kind":"immich","url":"ftp://x","api_key":"k"}`, 400); got != "bad_request" {
		t.Fatalf("not an address: %s", got)
	}
	var status struct{ Job any }
	c.expect(c.do("GET", "/api/v1/me/import", ""), 200).json(&status)
	if status.Job != nil {
		t.Fatalf("nothing started: %v", status.Job)
	}
	out := &client{t: t, url: c.url, c: &http.Client{}}
	out.expect(out.do("POST", "/api/v1/me/import", `{"kind":"immich","url":"https://photos.example.org","api_key":"k"}`), 401)
}
