package api_test

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
)

// The data folder, on a NAS, goes while a file is on its way: whoever sends it hears that the disk is away, and not that something went
// wrong or that the upload is not known, for which an app begins it again. What comes meanwhile is not taken either.
func TestADataFolderThatGoesWhileAFileIsSent(t *testing.T) {
	var data string
	srv := newServerWith(t, func(c *config.Config) { data = c.DataDir })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	user, secret, _ := c.appPassword("sync")
	var me struct {
		RootID string `json:"root_id"`
	}
	c.expect(c.do("GET", "/api/v1/me", ""), 200).json(&me)
	meta := "filename " + base64.StdEncoding.EncodeToString([]byte("a.txt")) + ",parent_id " + base64.StdEncoding.EncodeToString([]byte(me.RootID))
	begun := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "10", "Upload-Metadata", meta), 201)
	for _, way := range []struct {
		name string
		send func(body io.Reader) *http.Request
	}{
		{"the app", func(body io.Reader) *http.Request {
			req, _ := http.NewRequest("PATCH", srv.URL+begun.Header.Get("Location"), body)
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			req.Header.Set("Tus-Resumable", "1.0.0")
			req.Header.Set("Upload-Offset", "0")
			req.Header.Set("Content-Type", "application/offset+octet-stream")
			return req
		}},
		{"WebDAV", func(body io.Reader) *http.Request {
			req, _ := http.NewRequest("PUT", srv.URL+"/dav/b.txt", body)
			req.SetBasicAuth(user, secret)
			return req
		}},
	} {
		t.Run(way.name, func(t *testing.T) {
			r, w := io.Pipe()
			go func() {
				w.Write([]byte("first"))
				time.Sleep(100 * time.Millisecond)
				err := errors.Join(os.Rename(data, data+".away"), os.Mkdir(data, 0o750))
				w.Write([]byte("later"))
				w.CloseWithError(err)
			}()
			res, err := c.c.Do(way.send(r))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(b), "disk with your files is not available") {
				t.Errorf("%d %s", res.StatusCode, b)
			}
			if left, _ := filepath.Glob(filepath.Join(data, "*")); len(left) != 0 {
				t.Errorf("made where it had been: %v", left)
			}
			if err := errors.Join(os.RemoveAll(data), os.Rename(data+".away", data)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Whatever is asked while the data folder is away, the answer is that it is, or what the database knows, and never that something does not exist
// or that the server is at fault: an app takes the first for an answer, and forgets the file.
func TestNothingIsSaidToBeGoneWhileTheDataFolderIsAway(t *testing.T) {
	var data string
	srv := newServerWith(t, func(c *config.Config) { data = c.DataDir })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	user, secret, _ := c.appPassword("sync")
	var me struct {
		RootID string `json:"root_id"`
	}
	c.expect(c.do("GET", "/api/v1/me", ""), 200).json(&me)
	dir := c.mkdir(me.RootID, "Dir")
	c.tusUpload(me.RootID, "a.png", pngBytes(40, 30))
	a := c.tusUploadReplace(me.RootID, "a.png", pngBytes(50, 30))
	txt, gone, held, song := c.tusUpload(dir.ID, "a.txt", "some words"), c.tusUpload(me.RootID, "gone.png", pngBytes(41, 30)), c.tusUpload(me.RootID, "held.png", pngBytes(42, 30)), c.tusUpload(me.RootID, "a.mp3", "no song")
	c.expect(c.do("DELETE", "/api/v1/nodes/"+gone, "", "If-Match", c.rev(gone)), 204)
	c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
	c.lockItems(held)
	link := c.link(dir.ID, `{"allow_download":true}`)
	var versions struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+a+"/versions", ""), 200).json(&versions)
	begun := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "10", "Upload-Metadata", meta("filename", "b.txt", "parent_id", me.RootID)), 201).Header.Get("Location")
	if err := errors.Join(os.Rename(data, data+".away"), os.Mkdir(data, 0o750)); err != nil {
		t.Fatal(err)
	}
	node := "/api/v1/nodes/" + a
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+secret))
	for _, ask := range [][]string{
		{"GET", node}, {"GET", node + "/content"}, {"GET", node + "/content", "", "Range", "bytes=0-3"}, {"GET", node + "/sha256"}, {"GET", node + "/thumbnail"}, {"GET", node + "/details"},
		{"GET", node + "/versions/" + versions.Items[0].ID + "/content"}, {"GET", node + "/versions/" + versions.Items[0].ID + "/thumbnail"},
		{"POST", node + "/versions/" + versions.Items[0].ID + "/restore", `{}`, "If-Match", `"2"`},
		{"PATCH", node, `{"name":"b.png"}`, "If-Match", `"2"`}, {"DELETE", node, "", "If-Match", `"2"`},
		{"POST", "/api/v1/nodes/trash", `{"items":[{"id":"` + a + `","rev":2},{"id":"` + txt + `","rev":1}]}`},
		{"POST", "/api/v1/nodes/move", `{"ids":["` + a + `","` + song + `"],"parent_id":"` + dir.ID + `"}`},
		{"POST", "/api/v1/nodes/copy", `{"ids":["` + a + `"],"parent_id":"` + dir.ID + `"}`}, {"POST", node + "/copy", `{"parent_id":"` + dir.ID + `"}`},
		{"POST", "/api/v1/nodes/" + me.RootID + "/children", `{"name":"New","kind":"dir"}`}, {"GET", "/api/v1/nodes/" + me.RootID + "/children"},
		{"GET", "/api/v1/nodes/" + txt + "/text"}, {"GET", "/api/v1/nodes/" + txt + "/content"}, {"GET", "/api/v1/zip?ids=" + a + "," + txt},
		{"GET", "/api/v1/trash"}, {"GET", "/api/v1/trash/" + gone + "/thumbnail"}, {"POST", "/api/v1/trash/" + gone + "/restore", `{}`},
		{"POST", "/api/v1/trash/restore", `{"ids":["` + gone + `"]}`},
		{"GET", "/api/v1/locked/items"}, {"GET", "/api/v1/locked/items/" + held + "/content"}, {"GET", "/api/v1/locked/items/" + held + "/thumbnail"},
		{"POST", "/api/v1/locked/items", `{"ids":["` + txt + `"]}`}, {"POST", "/api/v1/locked/restore", `{"ids":["` + held + `"]}`},
		{"HEAD", begun, "", "Tus-Resumable", "1.0.0"}, {"PATCH", begun, "0123456789", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"},
		{"POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "10", "Upload-Metadata", meta("filename", "c.txt", "parent_id", me.RootID)},
		{"GET", pub(link.Token, "")}, {"GET", pub(link.Token, "/nodes/"+txt+"/content")}, {"GET", pub(link.Token, "/zip")},
		{"GET", "/dav/a.png", "", "Authorization", basic}, {"PROPFIND", "/dav/", "", "Authorization", basic, "Depth", "1"}, {"PUT", "/dav/new.txt", "new", "Authorization", basic},
		{"MOVE", "/dav/a.png", "", "Authorization", basic, "Destination", srv.URL + "/dav/c.png"}, {"COPY", "/dav/a.png", "", "Authorization", basic, "Destination", srv.URL + "/dav/c.png"},
		{"DELETE", "/dav/a.png", "", "Authorization", basic}, {"MKCOL", "/dav/New", "", "Authorization", basic},
	} {
		body, headers := "", []string{}
		if len(ask) > 2 {
			body, headers = ask[2], ask[3:]
		}
		r := c.do(ask[0], ask[1], body, headers...)
		said := string(r.body)
		if r.StatusCode != http.StatusServiceUnavailable && (r.StatusCode >= 400 || strings.Contains(said, `"code":"not_found"`) || strings.Contains(said, `"code":"internal"`)) {
			t.Errorf("%s %s: %d %.200s", ask[0], strings.NewReplacer(a, "A", txt, "TXT", gone, "GONE", held, "HELD").Replace(ask[1]), r.StatusCode, said)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(data, "*")); len(left) != 0 {
		t.Errorf("made where it had been: %v", left)
	}
	if err := errors.Join(os.RemoveAll(data), os.Rename(data+".away", data)); err != nil {
		t.Fatal(err)
	}
	c.expect(c.do("GET", node+"/content", ""), 200)
}
