package api_test

import (
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
)

// The bytes of a big upload come in for hours. Who was signed out meanwhile, or whose app password was taken back, does not get the file
// put in place any more.
func TestAnUploadEndsWithWhatLetItIn(t *testing.T) {
	const theirs = "what somebody else sends"
	data := ""
	srv := newServerWith(t, func(cfg *config.Config) { data = cfg.DataDir })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	tus, dav := c.tusUpload(root, "tus.txt", "mine"), c.tusUpload(root, "dav.txt", "mine")
	user, secret, _ := c.appPassword("a phone")
	other := c.anon()
	other.expect(other.do("POST", "/api/v1/auth/login", fmt.Sprintf(`{"login":%q,"password":%q}`, user, c.pw)), 200)
	at := other.expect(other.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(len(theirs)),
		"Upload-Metadata", meta("filename", "tus.txt", "parent_id", root, "on_conflict", "replace")), 201).Header.Get("Location")

	// begin sends the first byte; what it returns sends the rest and gives the answer's status.
	begin := func(method, url string, set func(*http.Request)) func() int {
		body, w := io.Pipe()
		req, err := http.NewRequest(method, c.url+url, body)
		if err != nil {
			t.Fatal(err)
		}
		set(req)
		status := make(chan int, 1)
		go func() {
			res, err := other.c.Do(req)
			if err != nil {
				t.Error(err)
				status <- 0
				return
			}
			res.Body.Close()
			status <- res.StatusCode
		}()
		io.WriteString(w, theirs[:1])
		return func() int {
			io.WriteString(w, theirs[1:])
			w.Close()
			return <-status
		}
	}
	endTus := begin("PATCH", at, func(r *http.Request) {
		r.Header.Set("Tus-Resumable", "1.0.0")
		r.Header.Set("Content-Type", "application/offset+octet-stream")
		r.Header.Set("Upload-Offset", "0")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	})
	endDav := begin("PUT", "/dav/dav.txt", func(r *http.Request) { r.SetBasicAuth(user, secret) })
	for range 200 { // until the first byte of both is on the disk
		begun := 0
		filepath.WalkDir(data, func(p string, e fs.DirEntry, _ error) error {
			if i, err := e.Info(); err == nil && !e.IsDir() && i.Size() == 1 && filepath.Base(filepath.Dir(p)) == "uploads" {
				begun++
			}
			return nil
		})
		if begun == 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	c.expect(c.do("POST", "/api/v1/me/password", fmt.Sprintf(`{"current_password":%q,"new_password":"quite another password"}`, c.pw)), 204)
	if s := endTus(); s != 401 {
		t.Errorf("the upload of a session that ended: %d", s)
	}
	if s := endDav(); s < 400 {
		t.Errorf("the upload with an app password that is gone: %d", s)
	}
	for _, id := range []string{tus, dav} {
		if got := string(c.expect(c.do("GET", "/api/v1/nodes/"+id+"/content", ""), 200).body); got != "mine" {
			t.Errorf("replaced by %q", got)
		}
	}
}
