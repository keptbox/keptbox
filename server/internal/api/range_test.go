package api_test

import (
	"os"
	"path/filepath"
	"testing"
)

// A download that was cut off goes on where it was only with the same content. What changed on the server's disk, and was not found by
// the scan yet, is another one, whatever the list still says: it comes whole.
func TestADownloadDoesNotGoOnInAnotherContent(t *testing.T) {
	c, root, _, files := backupServer(t)
	id := c.tusUpload(root, "film.bin", "0123456789")
	url := "/api/v1/nodes/" + id + "/content"
	first := c.expect(c.do("GET", url, ""), 200)
	tag, date := first.Header.Get("ETag"), first.Header.Get("Last-Modified")
	if tag == "" || date == "" {
		t.Fatalf("%v", first.Header)
	}
	if got := c.expect(c.do("GET", url, "", "Range", "bytes=5-", "If-Range", tag), 206); string(got.body) != "56789" {
		t.Fatalf("%q", got.body)
	}
	c.expect(c.do("GET", url, "", "If-None-Match", tag), 304)

	found, err := filepath.Glob(filepath.Join(files, "*", "film.bin"))
	if err != nil || len(found) != 1 {
		t.Fatal(found, err)
	}
	if err := os.WriteFile(found[0], []byte("abcdefghij"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, with := range [][]string{{"Range", "bytes=5-", "If-Range", tag}, {"Range", "bytes=5-", "If-Range", date}, {"If-None-Match", tag}, {"If-Modified-Since", date}} {
		if got := c.expect(c.do("GET", url, "", with...), 200); string(got.body) != "abcdefghij" || got.Header.Get("ETag") != "" || got.Header.Get("Last-Modified") != "" {
			t.Errorf("%v: %q, %v", with, got.body, got.Header)
		}
	}
	// A player goes on without a word about which one it had.
	if got := c.expect(c.do("GET", url, "", "Range", "bytes=5-"), 206); string(got.body) != "fghij" {
		t.Fatalf("%q", got.body)
	}

	user, secret, _ := c.appPassword("pc")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	for _, with := range [][]string{{"Range", "bytes=5-", "If-Range", tag}, {"If-None-Match", tag}} {
		if res, body := d.do("GET", "/film.bin", "", with...); res.StatusCode != 200 || body != "abcdefghij" || res.Header.Get("ETag") == tag {
			t.Errorf("WebDAV, %v: %d, %q, %v", with, res.StatusCode, body, res.Header)
		}
	}
}
