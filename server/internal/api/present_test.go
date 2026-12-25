package api_test

import (
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"
)

// Who asks for something is someone the background work gives way to, for as long as the answer takes. An open
// page that only waits for news, or looks how far the deleting is, is not: it would slow down what it waits for.
func TestTheDriveKnowsWhoIsAsking(t *testing.T) {
	srv, drv := newServerDrive(t, nil)
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	req, _ := http.NewRequest("GET", c.url+"/api/v1/events", nil)
	res, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	time.Sleep(500 * time.Millisecond)
	for range 3 {
		c.expect(c.do("GET", "/api/v1/trash/deleting", ""), 200)
	}
	if drv.OthersThere() {
		t.Fatal("someone is there, and nobody asks for anything")
	}
	first, rest := strings.Repeat("a", 1000), strings.Repeat("b", 1000)
	loc := newUpload(c, root, "long.bin", 2000)
	d := startDeadLine(t, c, loc, first)
	time.Sleep(500 * time.Millisecond)
	if !drv.OthersThere() {
		t.Fatal("nobody is there while a file is being uploaded")
	}
	d.pw.Write([]byte(rest))
	d.pw.Close()
	if s := <-d.status; s != 204 {
		t.Fatal(s)
	}
	time.Sleep(500 * time.Millisecond)
	if drv.OthersThere() {
		t.Fatal("still there after the last answer")
	}
}
