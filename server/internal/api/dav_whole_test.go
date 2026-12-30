package api_test

import (
	"database/sql"
	"io"
	"net/http"
	"net/http/cookiejar"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
)

func davOnSQLite(t *testing.T) (davClient, *sql.DB) {
	t.Helper()
	if dbtest.OnPostgres() {
		t.Skip("uses a SQLite trigger to simulate a storage failure")
	}
	var deps api.Deps
	srv, _ := newServerDeps(t, nil, func(d *api.Deps) { deps = *d })
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	user, secret, _ := c.appPassword("Sync")
	return davClient{t: t, url: srv.URL, user: user, pass: secret}, deps.DB
}

func TestWebDAVFailedOverwriteMoveKeepsDestination(t *testing.T) {
	d, db := davOnSQLite(t)
	d.expect(http.StatusCreated, "PUT", "/source.txt", "replacement")
	d.expect(http.StatusCreated, "PUT", "/report.txt", "current report")
	_, err := db.Exec(`CREATE TRIGGER fail_rename BEFORE UPDATE OF name ON nodes
		WHEN OLD.name = 'source.txt' BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`)
	if err != nil {
		t.Fatal(err)
	}

	d.expect(http.StatusInsufficientStorage, "MOVE", "/source.txt", "", "Destination", d.url+"/dav/report.txt", "Overwrite", "T")
	if got := d.expect(http.StatusOK, "GET", "/source.txt", ""); got != "replacement" {
		t.Errorf("source contents after failed MOVE = %q", got)
	}
	res, got := d.do("GET", "/report.txt", "")
	if res.StatusCode != http.StatusOK || got != "current report" {
		t.Errorf("destination after failed MOVE = %d %q", res.StatusCode, got)
	}
}

func TestWebDAVFailedFolderCopyLeavesNoLiveCopy(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, c, _ := admin.addUser("bob", `,"quota_bytes":100`)
	user, secret, _ := c.appPassword("Sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(http.StatusCreated, "MKCOL", "/source", "")
	d.expect(http.StatusCreated, "PUT", "/source/a.txt", strings.Repeat("a", 30))
	d.expect(http.StatusCreated, "PUT", "/source/b.txt", strings.Repeat("b", 30))

	d.expect(http.StatusRequestEntityTooLarge, "COPY", "/source", "", "Destination", c.url+"/dav/copy")
	res, list := d.do("PROPFIND", "/copy", "", "Depth", "1")
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("destination after failed COPY = %d, a.txt present = %t, b.txt present = %t",
			res.StatusCode, strings.Contains(list, "/copy/a.txt"), strings.Contains(list, "/copy/b.txt"))
	}
}

func TestWebDAVLockReportsFailedFileCreation(t *testing.T) {
	d, db := davOnSQLite(t)
	_, err := db.Exec(`CREATE TRIGGER fail_create BEFORE INSERT ON nodes
		WHEN NEW.name = 'report.txt' BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`)
	if err != nil {
		t.Fatal(err)
	}

	res, _ := d.do("LOCK", "/report.txt", lockAsk, "Depth", "0")
	if res.StatusCode/100 != 5 || res.Header.Get("Lock-Token") != "" {
		t.Errorf("LOCK with failed creation = %d, returned token = %t", res.StatusCode, res.Header.Get("Lock-Token") != "")
	}
	d.expect(http.StatusNotFound, "GET", "/report.txt", "")
	if _, err := db.Exec(`DROP TRIGGER fail_create`); err != nil {
		t.Fatal(err)
	}
	d.expect(http.StatusCreated, "LOCK", "/report.txt", lockAsk, "Depth", "0")
}

func TestWebDAVPutRejectsStaleSave(t *testing.T) {
	c := newClient(t)
	c.setup()
	firstUser, firstSecret, _ := c.appPassword("Laptop")
	otherUser, otherSecret, _ := c.appPassword("Desktop")
	first := davClient{t: t, url: c.url, user: firstUser, pass: firstSecret}
	other := davClient{t: t, url: c.url, user: otherUser, pass: otherSecret}
	first.expect(http.StatusCreated, "PUT", "/report.txt", "original")
	read, _ := first.do("GET", "/report.txt", "")
	tag := read.Header.Get("ETag")
	if read.StatusCode != http.StatusOK || tag == "" {
		t.Fatalf("initial GET = %d, ETag = %q", read.StatusCode, tag)
	}
	other.expect(http.StatusCreated, "PUT", "/report.txt", "newer edit")

	res, _ := first.do("PUT", "/report.txt", "older edit", "If-Match", tag)
	if res.StatusCode != http.StatusPreconditionFailed {
		t.Errorf("stale PUT = %d, want 412", res.StatusCode)
	}
	if got := other.expect(http.StatusOK, "GET", "/report.txt", ""); got != "newer edit" {
		t.Errorf("current contents after stale PUT = %q", got)
	}
}

func TestWebDAVPutReturnsCurrentETag(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("Sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	put, _ := d.do("PUT", "/report.txt", "first draft")
	get, body := d.do("GET", "/report.txt", "")
	if put.StatusCode != http.StatusCreated || get.StatusCode != http.StatusOK || body != "first draft" {
		t.Fatalf("PUT = %d, GET = %d %q", put.StatusCode, get.StatusCode, body)
	}
	if got, want := put.Header.Get("ETag"), get.Header.Get("ETag"); got == "" || got != want {
		t.Errorf("PUT ETag = %q, immediate GET ETag = %q", got, want)
	}
}

func TestWebDAVPartialPutKeepsWholeFile(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("Sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	d.expect(http.StatusCreated, "PUT", "/report.txt", "abcdef")

	res, _ := d.do("PUT", "/report.txt", "XY", "Content-Range", "bytes 2-3/6")
	got := d.expect(http.StatusOK, "GET", "/report.txt", "")
	if (res.StatusCode >= 400 && got == "abcdef") || (res.StatusCode/100 == 2 && got == "abXYef") {
		return
	}
	t.Errorf("partial PUT = %d, current contents = %q", res.StatusCode, got)
}

// A COPY over something: whole, or what was there stays, live and as it was.
func TestWebDAVCopyOverIsWholeOrNothing(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, c, _ := admin.addUser("bob", `,"quota_bytes":150`)
	user, secret, _ := c.appPassword("Sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	to := func(p string, more ...string) []string {
		return append([]string{"Destination", c.url + "/dav" + p}, more...)
	}
	d.expect(http.StatusCreated, "MKCOL", "/source", "")
	d.expect(http.StatusCreated, "PUT", "/source/a.txt", strings.Repeat("a", 30))
	d.expect(http.StatusCreated, "PUT", "/source/b.txt", strings.Repeat("b", 30))
	d.expect(http.StatusCreated, "MKCOL", "/there", "")
	d.expect(http.StatusCreated, "PUT", "/there/old.txt", "from before")
	names := func(p string) (out []string) {
		body := d.expect(http.StatusMultiStatus, "PROPFIND", p, "", "Depth", "1")
		for _, n := range []string{"a.txt", "b.txt", "old.txt", "(2)"} {
			if strings.Contains(body, n) {
				out = append(out, n)
			}
		}
		return out
	}
	// 71 of 150 are used: 60 more fit, and then no 60 more.
	d.expect(http.StatusNoContent, "COPY", "/source", "", to("/there")...)
	if got := names("/there"); !slices.Equal(got, []string{"a.txt", "b.txt"}) {
		t.Fatalf("after a copy over it: %v", got)
	}
	d.expect(http.StatusRequestEntityTooLarge, "COPY", "/source", "", to("/there")...)
	d.expect(http.StatusRequestEntityTooLarge, "COPY", "/source/a.txt", "", to("/there/b.txt")...)
	if got := names("/there"); !slices.Equal(got, []string{"a.txt", "b.txt"}) {
		t.Fatalf("after one that did not fit: %v", got)
	}
	if got := names("/"); len(got) != 0 {
		t.Fatalf("left beside it: %v", got)
	}
	if got := d.expect(http.StatusOK, "GET", "/there/b.txt", ""); got != strings.Repeat("b", 30) {
		t.Fatalf("%q", got)
	}
	var trash struct{ Items []node }
	c.expect(c.do("GET", "/api/v1/trash", ""), 200).json(&trash)
	if len(trash.Items) != 1 || trash.Items[0].Name != "there" {
		t.Fatalf("in the trash: %v", trash.Items)
	}
	// The folder alone, and not over what is there when that is not wanted.
	d.expect(http.StatusCreated, "COPY", "/source", "", to("/bare", "Depth", "0")...)
	if got := names("/bare"); len(got) != 0 {
		t.Fatalf("copied with Depth 0: %v", got)
	}
	d.expect(http.StatusPreconditionFailed, "COPY", "/source", "", to("/bare", "Depth", "0", "Overwrite", "F")...)
}

// What a client says about the file it changes is asked for every change, and in the very step that makes it.
func TestWebDAVAsksWhatTheClientExpects(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	user, secret, _ := c.appPassword("Sync")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	put, _ := d.do("PUT", "/a.txt", "first", "If-None-Match", "*")
	tag := put.Header.Get("ETag")
	if put.StatusCode != http.StatusCreated || tag == "" {
		t.Fatalf("%d %q", put.StatusCode, tag)
	}
	d.expect(http.StatusPreconditionFailed, "PUT", "/a.txt", "over it", "If-None-Match", "*")
	d.expect(http.StatusPreconditionFailed, "PUT", "/none.txt", "x", "If-Match", "*")
	d.expect(http.StatusNotFound, "GET", "/none.txt", "")
	d.expect(http.StatusCreated, "PUT", "/a.txt", "second", "If-Match", `"other", `+tag)
	for _, method := range []string{"DELETE", "MOVE", "COPY"} {
		d.expect(http.StatusPreconditionFailed, method, "/a.txt", "", "If-Match", tag, "Destination", c.url+"/dav/b.txt")
	}
	d.expect(http.StatusNotFound, "GET", "/b.txt", "")
	d.expect(http.StatusNotModified, "GET", "/a.txt", "", "If-None-Match", mustTag(d, "/a.txt"))
	if got := d.expect(http.StatusOK, "GET", "/a.txt", ""); got != "second" {
		t.Fatalf("%q", got)
	}
	// Somebody saves while this one is still sending.
	now := mustTag(d, "/a.txt")
	body, more := io.Pipe()
	defer more.Close()
	done := make(chan *http.Response)
	go func() {
		req, _ := http.NewRequest("PUT", c.url+"/dav/a.txt", body)
		req.SetBasicAuth(user, secret)
		req.Header.Set("If-Match", now)
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			res.Body.Close()
		}
		done <- res
	}()
	more.Write([]byte("slow "))
	time.Sleep(50 * time.Millisecond)              // it is let in by now, or else is refused at the start, which is as well
	c.tusUploadReplace(root, "a.txt", "meanwhile") // in the web app: here the first one holds the file
	more.Write([]byte("one"))
	more.Close()
	if res := <-done; res == nil || res.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("%v", res)
	}
	if got := d.expect(http.StatusOK, "GET", "/a.txt", ""); got != "meanwhile" {
		t.Fatalf("%q", got)
	}
}

func mustTag(d davClient, path string) string {
	d.t.Helper()
	res, _ := d.do("HEAD", path, "")
	if res.Header.Get("ETag") == "" {
		d.t.Fatalf("no tag for %s", path)
	}
	return res.Header.Get("ETag")
}
