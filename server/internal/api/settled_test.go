package api_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/db"
)

// theDisk is what the database holds on the disk, which a power cut leaves: nothing that was written since the disk was last waited for.
type theDisk struct {
	t     *testing.T
	path  string
	there string
	waits atomic.Int64
	fails atomic.Bool
}

func newDisk(t *testing.T) (*client, *theDisk) {
	t.Helper()
	if os.Getenv("KEPT_TEST_DB") == "postgres" {
		t.Skip("PostgreSQL waits for the disk by itself")
	}
	d := &theDisk{t: t, there: t.TempDir()}
	srv, _ := newServerDeps(t, nil, func(deps *api.Deps) { d.path = deps.Config.DBPath() })
	t.Cleanup(db.ImagineDisk(func(f *os.File) error {
		if d.fails.Load() {
			return syscall.EIO
		}
		if !strings.HasSuffix(f.Name(), "-wal") || !strings.HasPrefix(f.Name(), d.path) {
			return nil
		}
		d.waits.Add(1)
		for _, end := range []string{"", "-wal"} {
			data, err := os.ReadFile(d.path + end)
			if err == nil {
				err = os.WriteFile(filepath.Join(d.there, "db.sqlite"+end), data, 0o600)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}))
	c := newClient(t)
	c.url = srv.URL
	return c, d
}

// count asks the database as the disk has it now.
func (d *theDisk) count(query string, args ...any) (n int) {
	d.t.Helper()
	dir := d.t.TempDir()
	for _, end := range []string{"", "-wal"} {
		data, err := os.ReadFile(filepath.Join(d.there, "db.sqlite"+end))
		if err != nil {
			d.t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "db.sqlite"+end), data, 0o600); err != nil {
			d.t.Fatal(err)
		}
	}
	at, err := db.Open(context.Background(), filepath.Join(dir, "db.sqlite"))
	if err != nil {
		d.t.Fatal(err)
	}
	defer at.Close()
	if err := at.QueryRow(query, args...).Scan(&n); err != nil && err != sql.ErrNoRows {
		d.t.Fatal(err)
	}
	return n
}

// Somebody ends a link, changes the password, sends a file, and is told that it is done. Then the power goes.
func TestWhatWasSaidYesToIsThereAfterAPowerCut(t *testing.T) {
	c, disk := newDisk(t)
	root := c.setup()
	if disk.count(`SELECT count(*) FROM users`) != 1 {
		t.Fatal("the account just set up is not on the disk")
	}
	id := c.tusUpload(root, "a.txt", "one")
	if disk.count(`SELECT count(*) FROM nodes WHERE id = ?`, id) != 1 {
		t.Fatal("a file that was sent is not on the disk")
	}
	var link struct{ ID string }
	c.expect(c.do("POST", "/api/v1/nodes/"+id+"/links", `{"allow_download":true}`), 201).json(&link)
	c.expect(c.do("DELETE", "/api/v1/links/"+link.ID, ""), 204)
	if disk.count(`SELECT count(*) FROM share_links WHERE id = ? AND revoked_at IS NULL`, link.ID) != 0 {
		t.Fatal("a link that was ended works again after a power cut")
	}
	before := disk.count(`SELECT count(*) FROM sessions`)
	c.expect(c.do("POST", "/api/v1/auth/logout", ""), 204)
	if disk.count(`SELECT count(*) FROM sessions`) >= before {
		t.Fatal("who signed out is signed in again after a power cut")
	}
	c.expect(c.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`), 200)
	c.expect(c.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", c.rev(id)), 204)
	if disk.count(`SELECT count(*) FROM nodes WHERE id = ? AND trashed_at IS NULL`, id) != 0 {
		t.Fatal("what went to the trash is back after a power cut")
	}

	// A file that has not all come is no promise yet; whole, it is, also through a link and with nothing in it.
	n := disk.waits.Load()
	loc := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "6", "Upload-Metadata", meta("filename", "half.txt", "parent_id", root)), 201).Header.Get("Location")
	c.expect(c.do("PATCH", loc, "one", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204)
	if disk.waits.Load() != n {
		t.Fatal("the disk is waited for although the file is still on its way")
	}
	half := c.expect(c.do("PATCH", loc, "two", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "3"), 204).Header.Get("Kept-Node-Id")
	if disk.count(`SELECT count(*) FROM nodes WHERE id = ?`, half) != 1 {
		t.Fatal("a file sent in two parts is not on the disk")
	}
	var box struct{ ID, Token string }
	folder := c.mkdir(root, "Box").ID
	c.expect(c.do("POST", "/api/v1/nodes/"+folder+"/links", `{"allow_upload":true}`), 201).json(&box)
	for name, content := range map[string]string{"sent.txt": "abc", "empty.txt": ""} {
		if code, said := c.send(box.Token, name, content); code != 204 && code != 201 {
			t.Fatalf("%s: %d %s", name, code, said)
		}
		if disk.count(`SELECT count(*) FROM nodes WHERE name = ?`, name) != 1 {
			t.Fatalf("%s, sent through a link, is not on the disk", name)
		}
	}

	// WebDAV answers in its own way.
	user, secret, _ := c.appPassword("dav")
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+secret))
	c.expect(c.do("PUT", "/dav/b.txt", "two", "Authorization", auth, "Sec-Fetch-Site", ""), 201)
	if disk.count(`SELECT count(*) FROM nodes WHERE name = 'b.txt'`) != 1 {
		t.Fatal("a file sent over WebDAV is not on the disk")
	}
	c.expect(c.do("MOVE", "/dav/b.txt", "", "Authorization", auth, "Sec-Fetch-Site", "", "Destination", c.url+"/dav/c.txt"), 201)
	if disk.count(`SELECT count(*) FROM nodes WHERE name = 'c.txt'`) != 1 {
		t.Fatal("a file moved over WebDAV is not on the disk")
	}

	n = disk.waits.Load()
	c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", ""), 200)
	c.expect(c.do("HEAD", "/dav/c.txt", "", "Authorization", auth, "Sec-Fetch-Site", ""), 200)
	c.expect(c.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"wrong password"}`), 401)
	if disk.waits.Load() != n {
		t.Fatal("the disk is waited for although nothing was changed")
	}
}

// A disk that cannot write says so to the server, and the server to whoever asked: no yes, and nothing that only a yes has.
func TestADiskThatFailsGetsNoYes(t *testing.T) {
	c, disk := newDisk(t)
	root := c.setup()
	id := c.tusUpload(root, "a.txt", "one")
	loc := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "3", "Upload-Metadata", meta("filename", "b.txt", "parent_id", root)), 201).Header.Get("Location")
	disk.fails.Store(true)
	for _, ask := range [][]string{
		{"POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`},
		{"PATCH", loc, "two", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"},
		{"POST", "/api/v1/nodes/" + root + "/children", `{"name":"New","kind":"dir"}`},
		{"DELETE", "/api/v1/nodes/" + id, "", "If-Match", c.rev(id)},
	} {
		r := c.do(ask[0], ask[1], ask[2], ask[3:]...)
		if r.StatusCode != 503 || !strings.Contains(string(r.body), `"error"`) || strings.Contains(string(r.body), `"id"`) {
			t.Errorf("%s %s: %d %s", ask[0], ask[1], r.StatusCode, r.body)
		}
		for _, h := range []string{"Set-Cookie", "Kept-Node-Id", "Location", "X-KeptBox-Page"} {
			if v := r.Header.Get(h); v != "" {
				t.Errorf("%s %s: %s: %s", ask[0], ask[1], h, v)
			}
		}
		if fmt.Sprint(len(r.body)) != r.Header.Get("Content-Length") {
			t.Errorf("%s %s: length %s for %d", ask[0], ask[1], r.Header.Get("Content-Length"), len(r.body))
		}
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", ""), 200)
	disk.fails.Store(false)
	c.expect(c.do("POST", "/api/v1/nodes/"+root+"/children", `{"name":"Newer","kind":"dir"}`), 201)
}

// A download that is counted against a limit is counted for good before the file goes.
func TestACountedDownloadStaysCounted(t *testing.T) {
	c, disk := newDisk(t)
	root := c.setup()
	id := c.tusUpload(root, "secret.txt", "secret")
	once, often := c.link(id, `{"allow_download":true,"max_downloads":1}`), c.link(id, `{"allow_download":true}`)
	guest := c.anon()
	if r := guest.expect(guest.do("GET", pub(once.Token, "/nodes/"+id+"/content"), ""), 200); string(r.body) != "secret" {
		t.Fatalf("%q", r.body)
	}
	if n := disk.count(`SELECT download_count FROM share_links WHERE id = ?`, once.ID); n != 1 {
		t.Fatalf("counted %d times on the disk", n)
	}
	before := disk.waits.Load()
	guest.expect(guest.do("GET", pub(often.Token, "/nodes/"+id+"/content"), ""), 200)
	if n := disk.waits.Load(); n != before {
		t.Fatalf("a link without a limit waited for the disk %d times", n-before)
	}
	last := c.link(id, `{"allow_download":true,"max_downloads":1}`)
	disk.fails.Store(true)
	r := guest.do("GET", pub(last.Token, "/nodes/"+id+"/content"), "")
	disk.fails.Store(false)
	if r.StatusCode != 503 || strings.Contains(string(r.body), "secret") {
		t.Fatalf("on a disk that takes nothing: %d %q", r.StatusCode, r.body)
	}
	// Nobody got it, so it is there to be had once the disk is well again. Once.
	if r := guest.expect(guest.do("GET", pub(last.Token, "/nodes/"+id+"/content"), ""), 200); string(r.body) != "secret" {
		t.Fatalf("%q", r.body)
	}
	another := c.anon()
	if r := another.do("GET", pub(last.Token, "/nodes/"+id+"/content"), ""); r.StatusCode != 410 {
		t.Fatalf("a second time: %d", r.StatusCode)
	}
}
