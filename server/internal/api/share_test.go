package api_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
)

// anon returns a client on the same server with no cookies: a stranger who
// has been sent a link.
func (c *client) anon() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: c.t, url: c.url, c: &http.Client{Jar: jar}}
}

type linkResp struct {
	ID            string `json:"id"`
	Token         string `json:"token"`
	URL           string `json:"url"`
	HasPassword   bool   `json:"has_password"`
	DownloadCount int64  `json:"download_count"`
}

func (c *client) mkdir(parent, name string) node {
	c.t.Helper()
	var n node
	c.expect(c.do("POST", "/api/v1/nodes/"+parent+"/children", fmt.Sprintf(`{"name":%q,"kind":"dir"}`, name)), 201).json(&n)
	return n
}

func (c *client) link(nodeID, body string) linkResp {
	c.t.Helper()
	var l linkResp
	c.expect(c.do("POST", "/api/v1/nodes/"+nodeID+"/links", body), 201).json(&l)
	return l
}

func pub(token, rest string) string { return "/api/v1/public/" + token + rest }

// fixture: My files/Shared/{inside.txt, Sub/deep.txt}, My files/Private/secret.txt
type tree struct {
	root, shared, sub, private string
	inside, deep, secret       string
}

func makeTree(c *client) tree {
	var t tree
	t.root = c.setup()
	t.shared = c.mkdir(t.root, "Shared").ID
	t.sub = c.mkdir(t.shared, "Sub").ID
	t.private = c.mkdir(t.root, "Private").ID
	t.inside = c.tusUpload(t.shared, "inside.txt", "inside content")
	t.deep = c.tusUpload(t.sub, "deep.txt", "deep content")
	t.secret = c.tusUpload(t.private, "secret.txt", "TOP SECRET")
	return t
}

func TestFolderLinkBrowseAndDownload(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l := owner.link(tr.shared, `{"allow_download":true}`)
	if !strings.HasPrefix(l.URL, "/s/") || len(l.Token) != 43 {
		t.Fatalf("link %+v", l)
	}
	a := owner.anon()

	var info struct {
		Root struct {
			ID, Name, Kind string
		}
		AllowDownload bool `json:"allow_download"`
	}
	r := a.expect(a.do("GET", pub(l.Token, ""), ""), 200)
	r.json(&info)
	if info.Root.ID != tr.shared || info.Root.Name != "Shared" || !info.AllowDownload {
		t.Fatalf("info %s", r.body)
	}
	// Nothing identifying the owner's account leaks.
	for _, leak := range []string{"alice@example.com", "owner", "parent_id", "content_hash", tr.root} {
		if strings.Contains(string(r.body), leak) {
			t.Errorf("public info contains %q: %s", leak, r.body)
		}
	}
	if r.Header.Get("Referrer-Policy") != "no-referrer" || !strings.Contains(r.Header.Get("X-Robots-Tag"), "noindex") {
		t.Errorf("public headers: %v", r.Header)
	}

	var list struct{ Items []node }
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.shared+"/children"), ""), 200).json(&list)
	if len(list.Items) != 2 {
		t.Fatalf("children %+v", list.Items)
	}
	if got := a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.deep+"/content"), ""), 200); string(got.body) != "deep content" {
		t.Fatalf("deep: %q", got.body)
	}
	var path struct{ Items []node }
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.deep+"/path"), ""), 200).json(&path)
	if len(path.Items) != 3 || path.Items[0].ID != tr.shared {
		t.Fatalf("path must start at the shared folder, not above it: %+v", path.Items)
	}
}

// All a link shares comes as one zip, and only for those who may download.
func TestLinkDownloadsAllAsOneZip(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l := owner.link(tr.shared, `{"allow_download":true,"max_downloads":2}`)
	a := owner.anon()

	r := a.expect(a.do("GET", pub(l.Token, "/zip"), ""), 200)
	z, err := zip.NewReader(bytes.NewReader(r.body), int64(len(r.body)))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) == 0 {
		t.Fatal("empty zip")
	}
	for _, f := range z.File {
		if strings.Contains(f.Name, "outside") {
			t.Errorf("reached outside the folder: %s", f.Name)
		}
	}
	a.expect(a.do("GET", pub(l.Token, "/zip"), ""), 200)
	a.expect(a.do("GET", pub(l.Token, "/zip"), ""), 410) // two downloads, two zips

	upload := owner.link(tr.shared, `{"allow_upload":true}`)
	a.expect(a.do("GET", pub(upload.Token, "/zip"), ""), 403)

	locked := owner.link(tr.shared, `{"allow_download":true,"password":"open sesame"}`)
	a.expect(a.do("GET", pub(locked.Token, "/zip"), ""), 401)
}

// A link made over the home address must work for whoever it is sent to.
func TestLinkSaysItsPublicAddress(t *testing.T) {
	srv := newServerWith(t, func(c *config.Config) { c.PublicURL = "https://kept.example.org/" })
	jar, _ := cookiejar.New(nil)
	owner := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	tr := makeTree(owner)
	l := owner.link(tr.shared, `{"allow_download":true}`)
	if l.URL != "https://kept.example.org/s/"+l.Token {
		t.Fatalf("%q", l.URL)
	}
}

func TestLinkCannotReachOutsideTheSharedFolder(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l := owner.link(tr.sub, `{"allow_download":true}`) // share only Shared/Sub
	a := owner.anon()

	outside := []string{tr.root, tr.shared, tr.private, tr.secret, tr.inside, "01ZZZZZZZZZZZZZZZZZZZZZZZZ", "../" + tr.secret}
	for _, id := range outside {
		for _, ep := range []string{"/children", "/path", "/content", "/thumbnail", "/text", "/archive", "/archive/entry?path=x"} {
			r := a.do("GET", pub(l.Token, "/nodes/"+id+ep), "")
			if r.StatusCode < 400 {
				t.Errorf("%s%s: status %d, body %q", id, ep, r.StatusCode, r.body)
			}
			if strings.Contains(string(r.body), "TOP SECRET") || strings.Contains(string(r.body), "inside content") {
				t.Fatalf("content outside the share leaked through %s%s", id, ep)
			}
		}
	}
	// The owner's own API does not accept a link token as authentication.
	a.expect(a.do("GET", "/api/v1/nodes/"+tr.secret+"/content", "", "Authorization", "Bearer "+l.Token), 401)
}

func TestLinkDiesWithTrashAndRevoke(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l := owner.link(tr.shared, `{"allow_download":true}`)
	a := owner.anon()

	// A file inside, moved to the trash, is no longer reachable.
	var inside node
	owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.inside, ""), 200).json(&inside)
	owner.expect(owner.do("DELETE", "/api/v1/nodes/"+tr.inside, "", "If-Match", fmt.Sprint(inside.Rev)), 204)
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), ""), 404)

	// The shared folder itself in the trash: the whole link stops working...
	var shared node
	owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.shared, ""), 200).json(&shared)
	owner.expect(owner.do("DELETE", "/api/v1/nodes/"+tr.shared, "", "If-Match", fmt.Sprint(shared.Rev)), 204)
	a.expect(a.do("GET", pub(l.Token, ""), ""), 404)
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.deep+"/content"), ""), 404)
	// ...and works again once restored.
	owner.expect(owner.do("POST", "/api/v1/trash/"+tr.shared+"/restore", ""), 200)
	a.expect(a.do("GET", pub(l.Token, ""), ""), 200)

	owner.expect(owner.do("DELETE", "/api/v1/links/"+l.ID, ""), 204)
	a.expect(a.do("GET", pub(l.Token, ""), ""), 404)
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.deep+"/content"), ""), 404)
	owner.expect(owner.do("DELETE", "/api/v1/links/"+l.ID, ""), 404)

	a.expect(a.do("GET", pub("not-a-real-token", ""), ""), 404)
	a.expect(a.do("GET", pub(strings.Repeat("A", 43), ""), ""), 404)
}

// Whose folder is in the trash, or deleted for good: whoever has the link gets, on every route, the answer of a link that never was.
func TestLinkOfWhatIsGoneIsNoLink(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	never := strings.Repeat("A", 43)
	body := `{"allow_download":true,"allow_upload":true}`
	ids := fmt.Sprintf(`{"items":["%s","%s"],%s`, tr.inside, tr.deep, `"allow_download":true}`)
	locked := owner.link(tr.shared, `{"allow_download":true,"allow_upload":true,"password":"open sesame"}`)
	in := owner.anon()
	in.expect(in.do("POST", pub(locked.Token, "/unlock"), `{"password":"open sesame"}`), 204)
	var many linkResp
	owner.expect(owner.do("POST", "/api/v1/links", ids), 201).json(&many)
	links := map[string]struct {
		c *client
		l linkResp
	}{"plain": {owner.anon(), owner.link(tr.shared, body)}, "with a password, open": {in, locked}, "several": {owner.anon(), many}}
	alike := func(when string) {
		t.Helper()
		for name, x := range links {
			for _, q := range []struct{ method, path, body string }{
				{"GET", "", ""}, {"GET", "/nodes/" + tr.shared + "/children", ""}, {"GET", "/nodes/" + tr.inside + "/content", ""},
				{"GET", "/nodes/" + tr.inside + "/thumbnail", ""}, {"GET", "/nodes/" + tr.inside + "/path", ""},
				{"GET", "/nodes/" + tr.inside + "/text", ""}, {"GET", "/zip", ""},
				{"POST", "/unlock", `{"password":"open sesame"}`}, {"POST", "/uploads", ""},
			} {
				got, want := x.c.do(q.method, pub(x.l.Token, q.path), q.body), x.c.do(q.method, pub(never, q.path), q.body)
				if got.StatusCode != want.StatusCode || string(got.body) != string(want.body) {
					t.Errorf("%s, %s: %s %s: %d %s, of one that never was %d %s", when, name, q.method, q.path, got.StatusCode, string(got.body), want.StatusCode, string(want.body))
				}
			}
		}
	}
	var shared node
	owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.shared, ""), 200).json(&shared)
	owner.expect(owner.do("DELETE", "/api/v1/nodes/"+tr.shared, "", "If-Match", fmt.Sprint(shared.Rev)), 204)
	alike("in the trash")
	owner.expect(owner.do("POST", "/api/v1/trash/"+tr.shared+"/restore", ""), 200)
	for name, x := range links {
		if got := x.c.do("GET", pub(x.l.Token, ""), ""); got.StatusCode != 200 {
			t.Errorf("%s, back again: %d %s", name, got.StatusCode, string(got.body))
		}
	}
	owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.shared, ""), 200).json(&shared)
	owner.expect(owner.do("DELETE", "/api/v1/nodes/"+tr.shared, "", "If-Match", fmt.Sprint(shared.Rev)), 204)
	owner.expect(owner.do("DELETE", "/api/v1/trash/"+tr.shared, ""), 204)
	alike("deleted for good")
}

func TestLinkExpires(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	owner.expect(owner.do("POST", "/api/v1/nodes/"+tr.shared+"/links",
		fmt.Sprintf(`{"allow_download":true,"expires_at":%d}`, time.Now().Add(-time.Minute).UnixMilli())), 400)
	l := owner.link(tr.shared, fmt.Sprintf(`{"allow_download":true,"expires_at":%d}`, time.Now().Add(1200*time.Millisecond).UnixMilli()))
	a := owner.anon()
	a.expect(a.do("GET", pub(l.Token, ""), ""), 200)
	time.Sleep(1300 * time.Millisecond)
	a.expect(a.do("GET", pub(l.Token, ""), ""), 410)
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), ""), 410)
}

func TestDownloadLimitIsExactUnderConcurrency(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l := owner.link(tr.inside, `{"allow_download":true,"max_downloads":3}`)
	a := owner.anon()

	// Twelve different browsers at once (one browser repeating a download it
	// was counted for is free: see TestSeekingAfterACountedDownloadIsFree).
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, gone := 0, 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		b := owner.anon()
		go func() {
			defer wg.Done()
			r := b.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), "")
			mu.Lock()
			defer mu.Unlock()
			switch r.StatusCode {
			case 200:
				ok++
			case 410:
				gone++
			default:
				t.Errorf("status %d", r.StatusCode)
			}
		}()
	}
	wg.Wait()
	if ok != 3 || gone != 9 {
		t.Fatalf("%d downloads succeeded, %d refused; want exactly 3 and 9", ok, gone)
	}
	a.expect(a.do("GET", pub(l.Token, ""), ""), 410)

	var links struct{ Items []linkResp }
	owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.inside+"/links", ""), 200).json(&links)
	if len(links.Items) != 1 || links.Items[0].DownloadCount != 3 {
		t.Fatalf("owner view: %+v", links.Items)
	}
}

func TestPasswordProtectedLink(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l := owner.link(tr.shared, `{"allow_download":true,"password":"open sesame"}`)
	other := owner.link(tr.sub, `{"allow_download":true,"password":"open sesame"}`)
	if !l.HasPassword {
		t.Fatal("has_password not set")
	}
	a := owner.anon()

	// Nothing, not even the name, before the password.
	r := a.expect(a.do("GET", pub(l.Token, ""), ""), 401)
	if strings.Contains(string(r.body), "Shared") {
		t.Fatal("name leaked before unlocking")
	}
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), ""), 401)
	a.expect(a.do("POST", pub(l.Token, "/unlock"), `{"password":"wrong"}`), 401)

	// A forged cookie does not help.
	a.expect(a.do("GET", pub(l.Token, ""), "", "Cookie", "kept_link_"+l.ID+"=99999999999.forged"), 401)

	a.expect(a.do("POST", pub(l.Token, "/unlock"), `{"password":"open sesame"}`), 204)
	a.expect(a.do("GET", pub(l.Token, ""), ""), 200)
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), ""), 200)

	// Unlocking one link does not unlock another, even with the same password.
	a.expect(a.do("GET", pub(other.Token, ""), ""), 401)
	// Nor does copying its cookie under the other link's name.
	var unlocked string
	for _, ck := range a.c.Jar.Cookies(mustURL(a.url + pub(l.Token, ""))) {
		if ck.Name == "kept_link_"+l.ID {
			unlocked = ck.Value
		}
	}
	if unlocked == "" {
		t.Fatal("unlock cookie not scoped to the link's path")
	}
	b := owner.anon()
	b.expect(b.do("GET", pub(other.Token, ""), "", "Cookie", "kept_link_"+other.ID+"="+unlocked), 401)

	// Guessing is rate limited.
	c := owner.anon()
	limited := false
	for i := 0; i < 15; i++ {
		if c.do("POST", pub(l.Token, "/unlock"), `{"password":"guess"}`).StatusCode == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("password guessing is not rate limited")
	}
}

func TestUploadOnlyLink(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l := owner.link(tr.shared, `{"allow_upload":true}`)
	a := owner.anon()

	var info struct {
		AllowDownload bool `json:"allow_download"`
		AllowUpload   bool `json:"allow_upload"`
	}
	a.expect(a.do("GET", pub(l.Token, ""), ""), 200).json(&info)
	if info.AllowDownload || !info.AllowUpload {
		t.Fatalf("%+v", info)
	}
	// An upload box does not show what is in it.
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.shared+"/children"), ""), 403)
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), ""), 403)
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/thumbnail"), ""), 403)

	// Uploading a file with the name of an existing one never replaces it,
	// even when asking to.
	r := a.expect(a.do("POST", pub(l.Token, "/uploads"), "", "Tus-Resumable", "1.0.0", "Upload-Length", "6",
		"Upload-Metadata", meta("filename", "inside.txt", "on_conflict", "replace", "parent_id", tr.private)), 201)
	loc := r.Header.Get("Location")
	if !strings.HasPrefix(loc, pub(l.Token, "/uploads/")) {
		t.Fatalf("location %q", loc)
	}
	done := a.expect(a.do("PATCH", loc, "hacked", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204)
	if done.Header.Get("Kept-Node-Id") != "" {
		t.Fatal("uploader must not learn the new file's id")
	}
	if got := owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.inside+"/content", ""), 200); string(got.body) != "inside content" {
		t.Fatalf("owner's file was replaced: %q", got.body)
	}
	var list struct{ Items []node }
	owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.shared+"/children", ""), 200).json(&list)
	names := []string{}
	for _, n := range list.Items {
		names = append(names, n.Name)
	}
	if !strings.Contains(strings.Join(names, ","), "inside (2).txt") {
		t.Fatalf("upload should be renamed, folder has %v", names)
	}
	// parent_id in the metadata is ignored: nothing went into Private.
	owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.private+"/children", ""), 200).json(&list)
	if len(list.Items) != 1 {
		t.Fatalf("upload escaped into another folder: %+v", list.Items)
	}
}

func TestUploadsBelongToTheirLink(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l1 := owner.link(tr.shared, `{"allow_upload":true}`)
	l2 := owner.link(tr.shared, `{"allow_upload":true}`)
	a := owner.anon()
	r := a.expect(a.do("POST", pub(l1.Token, "/uploads"), "", "Tus-Resumable", "1.0.0", "Upload-Length", "10",
		"Upload-Metadata", meta("filename", "x.bin")), 201)
	uid := r.Header.Get("Location")[strings.LastIndex(r.Header.Get("Location"), "/")+1:]

	// Another link cannot see, write to or cancel it.
	a.expect(a.do("HEAD", pub(l2.Token, "/uploads/"+uid), "", "Tus-Resumable", "1.0.0"), 404)
	a.expect(a.do("PATCH", pub(l2.Token, "/uploads/"+uid), "0123456789", "Tus-Resumable", "1.0.0",
		"Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 404)
	a.expect(a.do("DELETE", pub(l2.Token, "/uploads/"+uid), "", "Tus-Resumable", "1.0.0"), 404)
	// Nor can a download-only link.
	l3 := owner.link(tr.shared, `{"allow_download":true}`)
	a.expect(a.do("HEAD", pub(l3.Token, "/uploads/"+uid), "", "Tus-Resumable", "1.0.0"), 404)
	a.expect(a.do("POST", pub(l3.Token, "/uploads"), "", "Tus-Resumable", "1.0.0", "Upload-Length", "1",
		"Upload-Metadata", meta("filename", "y")), 403)

	// The link that started it can.
	a.expect(a.do("HEAD", pub(l1.Token, "/uploads/"+uid), "", "Tus-Resumable", "1.0.0"), 200)
}

func TestLinkSettingsAreValidated(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	for _, body := range []string{
		`{}`, // neither view nor upload
		`{"allow_download":true,"max_downloads":0}`,
		`{"allow_download":true,"password":"abc"}`,
		`{"allow_download":true,"unknown_field":1}`,
	} {
		owner.expect(owner.do("POST", "/api/v1/nodes/"+tr.shared+"/links", body), 400)
	}
	// Files cannot receive uploads; the whole drive cannot be shared at once.
	owner.expect(owner.do("POST", "/api/v1/nodes/"+tr.inside+"/links", `{"allow_upload":true}`), 400)
	owner.expect(owner.do("POST", "/api/v1/nodes/"+tr.root+"/links", `{"allow_download":true}`), 400)
	// Signed-out people cannot make links.
	owner.anon().expect(owner.anon().do("POST", "/api/v1/nodes/"+tr.shared+"/links", `{"allow_download":true}`), 401)
}

func TestDangerousFilesThroughALinkAreDownloadsOnly(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	html := owner.tusUpload(tr.shared, "page.html", "<script>alert(document.cookie)</script>")
	l := owner.link(tr.shared, `{"allow_download":true}`)
	a := owner.anon()
	r := a.expect(a.do("GET", pub(l.Token, "/nodes/"+html+"/content"), ""), 200)
	if r.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment") ||
		!strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("headers: %v", r.Header)
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

// Only a request that continues a download already counted is free. Any way
// of asking for the whole file, or for its first byte, counts: a suffix range
// longer than the file, a zero written differently, several ranges, or a
// "resume" that never started.
func TestDownloadLimitCannotBeDodgedWithRanges(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	file := owner.tusUpload(tr.shared, "secret.txt", "0123456789")
	for _, rg := range []string{"bytes=-1000", "bytes=00-", "bytes=0000-", "bytes=1-,0-", "bytes=5-9,0-4", "bytes= 0-", "bytes=1-"} {
		l := owner.link(file, `{"allow_download":true,"max_downloads":1}`)
		a := owner.anon()
		a.do("GET", pub(l.Token, "/nodes/"+file+"/content"), "", "Range", rg)
		// The one allowed download must now be used up.
		if r := a.anon().do("GET", pub(l.Token, "/nodes/"+file+"/content"), ""); r.StatusCode != 410 {
			t.Errorf("Range %q did not count: a full download afterwards got %d", rg, r.StatusCode)
		}
	}
}

// Seeking and resuming in the same browser after a counted download stays
// free, so a video can be watched with a limit of one.
func TestSeekingAfterACountedDownloadIsFree(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	file := owner.tusUpload(tr.shared, "film.txt", "0123456789")
	l := owner.link(file, `{"allow_download":true,"max_downloads":1}`)
	a := owner.anon()
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+file+"/content"), "", "Range", "bytes=0-"), 206)
	for _, rg := range []string{"bytes=5-", "bytes=2-3", "bytes=9-"} {
		a.expect(a.do("GET", pub(l.Token, "/nodes/"+file+"/content"), "", "Range", rg), 206)
	}
	// Watching it again from the start in the same browser is free too.
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+file+"/content"), ""), 200)
	// The limit is used up for everything else, even in that browser.
	a.expect(a.do("GET", pub(l.Token, ""), ""), 410)
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+file+"/text"), ""), 410)
	// Someone else cannot ride on it.
	b := owner.anon()
	b.expect(b.do("GET", pub(l.Token, "/nodes/"+file+"/content"), "", "Range", "bytes=5-"), 410)
	b.expect(b.do("HEAD", pub(l.Token, "/nodes/"+file+"/content"), ""), 410) // not even its size and type
}

// A receipt is for one file through one link: it cannot be forged, moved to
// another file, or carried to another link of the same file.
func TestDownloadReceiptsCannotBeReused(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	other := owner.tusUpload(tr.shared, "other.txt", "abcdefghij")
	l := owner.link(tr.shared, `{"allow_download":true,"max_downloads":1}`)
	l2 := owner.link(tr.shared, `{"allow_download":true,"max_downloads":1}`)
	a := owner.anon()
	r := a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), ""), 200)
	var receipt string
	for _, ck := range r.Cookies() {
		if ck.Name == "kept_download" {
			receipt = ck.Value
		}
	}
	if receipt == "" {
		t.Fatal("no receipt cookie")
	}
	b := owner.anon()
	cookie := func(v string) []string { return []string{"Cookie", "kept_download=" + v} }
	// Another file through the same (now used up) link.
	b.expect(b.do("GET", pub(l.Token, "/nodes/"+other+"/content"), "", cookie(receipt)...), 410)
	// Forged or tampered values.
	exp, _, _ := strings.Cut(receipt, ".")
	for _, v := range []string{"", "x", exp + ".AAAA", "99999999999." + strings.SplitN(receipt, ".", 2)[1]} {
		b.expect(b.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), "", cookie(v)...), 410)
	}
	// The same file through another link: counts there.
	b.expect(b.do("GET", pub(l2.Token, "/nodes/"+tr.inside+"/content"), "", cookie(receipt)...), 200)
	owner.anon().expect(owner.anon().do("GET", pub(l2.Token, ""), ""), 410)
}

// Text previews and archive entries are not served in ranges; a Range header
// must not make them free.
func TestPreviewsThroughALinkAlwaysCount(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	text := owner.tusUpload(tr.shared, "notes.txt", "some notes")
	archive := owner.tusUpload(tr.shared, "docs.zip", zipString(map[string]string{"a.txt": "entry a"}))
	for _, target := range []struct{ id, ep string }{{text, "/text"}, {archive, "/archive/entry?path=a.txt"}} {
		l := owner.link(target.id, `{"allow_download":true,"max_downloads":1}`)
		a := owner.anon()
		r := a.expect(a.do("GET", pub(l.Token, "/nodes/"+target.id+target.ep), "", "Range", "bytes=1-"), 200)
		if r.Header.Get("Accept-Ranges") != "" {
			t.Fatalf("%s offers ranges: each would count as a download", target.ep)
		}
		a.expect(a.do("GET", pub(l.Token, "/nodes/"+target.id+target.ep), ""), 410)
	}
}

// linkUpload starts an upload through a link and returns the status and Location.
func (c *client) linkUpload(token, name string, size int) (int, string) {
	r := c.do("POST", pub(token, "/uploads"), "", "Tus-Resumable", "1.0.0",
		"Upload-Length", fmt.Sprint(size), "Upload-Metadata", meta("filename", name))
	return r.StatusCode, r.Header.Get("Location")
}

// An upload that has started reserves its whole size. Someone with an upload
// link can start uploads and never send them; once the owner turns the link
// off, what those uploads reserved must be free again, not for a week.
func TestRevokingAnUploadLinkReleasesItsReservations(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, root := admin.addUser("bob", `,"quota_bytes":1000`)
	inbox := bob.mkdir(root, "Inbox")
	l := bob.link(inbox.ID, `{"allow_upload":true}`)
	stranger := bob.anon()
	st, loc := stranger.linkUpload(l.Token, "never-sent.bin", 1000)
	if st != 201 {
		t.Fatalf("start: %d", st)
	}
	if st, _ := bob.startUpload(root, "mine.txt", 10); st != 413 {
		t.Fatalf("while reserved: %d", st)
	}
	bob.expect(bob.do("DELETE", "/api/v1/links/"+l.ID, ""), 204)
	if st, body := bob.startUpload(root, "mine.txt", 10); st != 201 {
		t.Fatalf("after revoking the link: %d %s", st, body)
	}
	// And the abandoned upload is gone, for the owner too.
	id := loc[strings.LastIndex(loc, "/")+1:]
	bob.expect(bob.do("HEAD", "/api/v1/uploads/"+id, "", "Tus-Resumable", "1.0.0"), 404)
}

// Each started upload is a row and a file: a link cannot be used to make
// them without end.
func TestUploadLinkLimitsUnfinishedUploads(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	inbox := owner.mkdir(root, "Inbox")
	l := owner.link(inbox.ID, `{"allow_upload":true}`)
	a := owner.anon()
	var first string
	for i := 0; i < 50; i++ {
		st, loc := a.linkUpload(l.Token, fmt.Sprintf("f%d.bin", i), 10)
		if st != 201 {
			t.Fatalf("upload %d: %d", i, st)
		}
		if i == 0 {
			first = loc
		}
	}
	if st, _ := a.linkUpload(l.Token, "one-too-many.bin", 10); st != 429 {
		t.Fatalf("51st unfinished upload: %d", st)
	}
	a.expect(a.do("DELETE", first, "", "Tus-Resumable", "1.0.0"), 204)
	if st, _ := a.linkUpload(l.Token, "after-cancel.bin", 10); st != 201 {
		t.Fatalf("after cancelling one: %d", st)
	}
	// The owner's own uploads are not limited by the link's.
	if st, body := owner.startUpload(root, "mine.bin", 10); st != 201 {
		t.Fatalf("owner: %d %s", st, body)
	}
}

func TestEditingALink(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, owner, root := admin.addUser("bob", "")
	file := owner.tusUpload(root, "a.txt", "hello")
	l := owner.link(file, `{"allow_download":true,"password":"first","max_downloads":1}`)
	path := "/api/v1/links/" + l.ID
	v := owner.anon()
	v.expect(v.do("POST", pub(l.Token, "/unlock"), `{"password":"first"}`), 204)
	v.expect(v.do("GET", pub(l.Token, ""), ""), 200)

	// A new password locks out whoever entered the old one.
	owner.expect(owner.do("PATCH", path, `{"password":"second"}`), 200)
	v.expect(v.do("GET", pub(l.Token, ""), ""), 401)
	v.expect(v.do("POST", pub(l.Token, "/unlock"), `{"password":"first"}`), 401)
	v.expect(v.do("POST", pub(l.Token, "/unlock"), `{"password":"second"}`), 204)

	// Fields not sent stay; removing the password opens the link.
	var got linkResp
	owner.expect(owner.do("PATCH", path, `{"password":""}`), 200).json(&got)
	if got.HasPassword || got.Token != l.Token {
		t.Fatalf("after removing the password: %+v", got)
	}
	a := owner.anon()
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+file+"/content"), ""), 200) // the one download
	b := owner.anon()
	b.expect(b.do("GET", pub(l.Token, "/nodes/"+file+"/content"), ""), 410)
	// Raising the limit brings a used-up link back; null removes it.
	owner.expect(owner.do("PATCH", path, `{"max_downloads":2}`), 200)
	b.expect(b.do("GET", pub(l.Token, "/nodes/"+file+"/content"), ""), 200)
	owner.expect(owner.do("PATCH", path, `{"max_downloads":null}`), 200)
	owner.anon().expect(owner.anon().do("GET", pub(l.Token, ""), ""), 200)

	// Settings are checked as when creating a link.
	for _, bad := range []string{`{"expires_at":1}`, `{"max_downloads":0}`, `{"max_upload_bytes":5}`, `{"password":"abc"}`, `{"allow_upload":true}`} {
		owner.expect(owner.do("PATCH", path, bad), 400)
	}
	// Only its owner can change it, and only while it exists.
	admin.expect(admin.do("PATCH", path, `{"max_downloads":5}`), 404)
	owner.expect(owner.do("DELETE", path, ""), 204)
	owner.expect(owner.do("PATCH", path, `{"max_downloads":5}`), 404)
}

func shareWith(c *client, nodeID, username string, status int) linkResp {
	c.t.Helper()
	var l linkResp
	c.expect(c.do("POST", "/api/v1/nodes/"+nodeID+"/shares", `{"username":"`+username+`"}`), status).json(&l)
	return l
}

// A link for one account is useless to anyone else, even with the token.
func TestSharedWithAnAccountOnly(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	folder := owner.mkdir(root, "Holiday")
	inside := owner.tusUpload(folder.ID, "photo.png", pngBytes(20, 20))
	outside := owner.tusUpload(root, "private.txt", "private")
	_, friend, _ := owner.addUser("friend", "")
	_, stranger, _ := owner.addUser("stranger", "")
	anon := owner.anon()

	l := shareWith(owner, folder.ID, "friend", 201)
	if again := shareWith(owner, folder.ID, " Friend ", 200); again.ID != l.ID {
		t.Fatal("sharing again made a second link")
	}
	routes := []string{"", "/nodes/" + folder.ID + "/children", "/nodes/" + folder.ID + "/path", "/nodes/" + inside + "/content",
		"/nodes/" + inside + "/thumbnail", "/nodes/" + inside + "/text", "/nodes/" + inside + "/archive"}

	for _, route := range routes {
		anon.expect(anon.do("GET", pub(l.Token, route), ""), 404)
		stranger.expect(stranger.do("GET", pub(l.Token, route), ""), 404)
	}
	anon.expect(anon.do("POST", pub(l.Token, "/unlock"), `{"password":""}`), 404)
	stranger.expect(stranger.do("POST", pub(l.Token, "/unlock"), `{"password":""}`), 404)

	friend.expect(friend.do("GET", pub(l.Token, ""), ""), 200)
	owner.expect(owner.do("GET", pub(l.Token, ""), ""), 200)
	body := friend.expect(friend.do("GET", pub(l.Token, "/nodes/"+folder.ID+"/children"), ""), 200).body
	if !strings.Contains(string(body), "photo.png") {
		t.Fatalf("children: %s", body)
	}
	friend.expect(friend.do("GET", pub(l.Token, "/nodes/"+inside+"/content"), ""), 200)

	// The scope of a link, and nothing of the owner's API.
	friend.expect(friend.do("GET", pub(l.Token, "/nodes/"+outside+"/content"), ""), 404)
	friend.expect(friend.do("GET", "/api/v1/nodes/"+inside, ""), 404)
	friend.expect(friend.do("GET", "/api/v1/nodes/"+inside+"/content", ""), 404)

	// In their list, and in nobody else's.
	if got := string(friend.expect(friend.do("GET", "/api/v1/shared-with-me", ""), 200).body); !strings.Contains(got, "Holiday") || !strings.Contains(got, l.URL) {
		t.Fatalf("list: %s", got)
	}
	if got := string(stranger.expect(stranger.do("GET", "/api/v1/shared-with-me", ""), 200).body); strings.Contains(got, "Holiday") {
		t.Fatalf("stranger's list: %s", got)
	}
	anon.expect(anon.do("GET", "/api/v1/shared-with-me", ""), 401)

	// Read-only: no uploads through it.
	if code, _ := friend.linkUpload(l.Token, "x.txt", 1); code != 403 {
		t.Fatalf("upload: %d", code)
	}

	// Turned off: gone for them too.
	owner.expect(owner.do("DELETE", "/api/v1/links/"+l.ID, ""), 204)
	friend.expect(friend.do("GET", pub(l.Token, ""), ""), 404)
	if got := string(friend.expect(friend.do("GET", "/api/v1/shared-with-me", ""), 200).body); strings.Contains(got, "Holiday") {
		t.Fatalf("list after turning off: %s", got)
	}
}

func TestSharingWithAccountsIsChecked(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	file := owner.tusUpload(root, "a.txt", "a")
	_, friend, _ := owner.addUser("friend", "")
	owner.expect(owner.do("POST", "/api/v1/nodes/"+file+"/shares", `{"username":"nobody"}`), 404)
	var me struct {
		User struct {
			Username string `json:"username"`
		} `json:"user"`
	}
	owner.expect(owner.do("GET", "/api/v1/me", ""), 200).json(&me)
	owner.expect(owner.do("POST", "/api/v1/nodes/"+file+"/shares", `{"username":"`+me.User.Username+`"}`), 400)
	owner.expect(owner.do("POST", "/api/v1/nodes/"+root+"/shares", `{"username":"friend"}`), 400)
	friend.expect(friend.do("POST", "/api/v1/nodes/"+file+"/shares", `{"username":"friend"}`), 404) // not theirs

	// In the owner's trash: not listed, and not reachable.
	l := shareWith(owner, file, "friend", 201)
	var n node
	owner.expect(owner.do("GET", "/api/v1/nodes/"+file, ""), 200).json(&n)
	owner.expect(owner.do("DELETE", "/api/v1/nodes/"+file, "", "If-Match", fmt.Sprintf(`"%d"`, n.Rev)), 204)
	friend.expect(friend.do("GET", pub(l.Token, ""), ""), 404)
	if got := string(friend.expect(friend.do("GET", "/api/v1/shared-with-me", ""), 200).body); strings.Contains(got, "a.txt") {
		t.Fatalf("trashed item listed: %s", got)
	}
}

// A link's name and what it allows can be changed later, under the rules it was made with (K602).
func TestLinkNameAndWhatItAllows(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	dir := c.mkdir(root, "Shared")
	file := c.tusUpload(root, "a.txt", "hello")
	l := c.link(dir.ID, `{"allow_download":true,"name":"  For the family  "}`)
	var got struct {
		Name          *string `json:"name"`
		AllowDownload bool    `json:"allow_download"`
		AllowUpload   bool    `json:"allow_upload"`
	}
	c.expect(c.do("GET", "/api/v1/links", ""), 200)
	c.expect(c.do("PATCH", "/api/v1/links/"+l.ID, `{"name":"Holiday photos","allow_upload":true}`), 200).json(&got)
	if got.Name == nil || *got.Name != "Holiday photos" || !got.AllowUpload || !got.AllowDownload {
		t.Fatalf("changed: %+v", got)
	}
	if b := string(c.expect(c.do("GET", "/api/v1/links", ""), 200).body); !strings.Contains(b, "Holiday photos") {
		t.Fatalf("list: %s", b)
	}
	// Both off, or uploads into a file, are refused; an empty name takes it away.
	c.expect(c.do("PATCH", "/api/v1/links/"+l.ID, `{"allow_download":false,"allow_upload":false}`), 400)
	fl := c.link(file, `{"allow_download":true}`)
	c.expect(c.do("PATCH", "/api/v1/links/"+fl.ID, `{"allow_upload":true}`), 400)
	c.expect(c.do("PATCH", "/api/v1/links/"+l.ID, fmt.Sprintf(`{"name":%q}`, strings.Repeat("x", 121))), 400)
	c.expect(c.do("PATCH", "/api/v1/links/"+l.ID, `{"name":"   "}`), 200).json(&got)
	if got.Name != nil {
		t.Fatalf("an empty name stayed: %+v", got)
	}
	// Uploads off: the folder takes nothing through it any more.
	c.expect(c.do("PATCH", "/api/v1/links/"+l.ID, `{"allow_upload":false}`), 200).json(&got)
	if got.AllowUpload {
		t.Fatalf("still takes uploads: %+v", got)
	}
	// Only the owner's.
	_, other, _ := c.addUser("other", "")
	other.expect(other.do("PATCH", "/api/v1/links/"+l.ID, `{"name":"mine now"}`), 404)
	// A link for one person stays a way to view: it takes no uploads, and is turned off, not emptied.
	folder := c.mkdir(root, "For other")
	p := shareWith(c, folder.ID, "other", 201)
	c.expect(c.do("PATCH", "/api/v1/links/"+p.ID, `{"allow_upload":true}`), 400)
	c.expect(c.do("PATCH", "/api/v1/links/"+p.ID, `{"allow_download":false}`), 400)
	c.expect(c.do("PATCH", "/api/v1/links/"+p.ID, `{"name":"For a friend","allow_download":true}`), 200)
}

// A receipt works only for the client it was given to (review L2), and a big preview counts as a
// download while the grid's sizes do not (review L1).
func TestReceiptsStayWithTheirClientAndBigPreviewsCount(t *testing.T) {
	srv := newServerWith(t, func(c *config.Config) { c.TrustProxy = true })
	jar, _ := cookiejar.New(nil)
	owner := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	tr := makeTree(owner)
	l := owner.link(tr.inside, `{"allow_download":true,"max_downloads":1}`)
	a := owner.anon()
	from := func(ip string, extra ...string) []string { return append([]string{"X-Forwarded-For", ip}, extra...) }
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), "", from("203.0.113.7")...), 200)
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), "", from("203.0.113.7", "Range", "bytes=1-")...), 206)
	// The same cookie from another network: not a pass to hand on.
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), "", from("198.51.100.9")...), 410)

	photo := owner.tusUpload(tr.shared, "view.jpg", jpegBytes(1600, 1200))
	p := owner.link(photo, `{"allow_download":true,"max_downloads":1}`)
	b := owner.anon()
	for range 3 {
		if r := b.do("GET", pub(p.Token, "/nodes/"+photo+"/thumbnail?size=256"), ""); r.StatusCode >= 400 {
			t.Fatalf("a small preview: %d %s", r.StatusCode, r.body)
		}
	}
	b.expect(b.do("GET", pub(p.Token, ""), ""), 200) // nothing counted yet
	if r := b.do("GET", pub(p.Token, "/nodes/"+photo+"/thumbnail?size=2048"), ""); r.StatusCode >= 400 {
		t.Fatalf("a big preview: %d %s", r.StatusCode, r.body)
	}
	owner.anon().expect(owner.anon().do("GET", pub(p.Token, ""), ""), 410) // that was the one download
	owner.anon().expect(owner.anon().do("GET", pub(p.Token, "/nodes/"+photo+"/thumbnail?size=2048"), ""), 410)
}

// zipNames reads the names in a zip that came as a response.
func zipNames(t *testing.T, body []byte) []string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	return names
}

// K729: a zip of what one chose through a link, never more than the link shows.
func TestLinkZipOfTheChosen(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l := owner.link(tr.shared, `{"allow_download":true,"max_downloads":3}`)
	a := owner.anon()

	names := zipNames(t, a.expect(a.do("GET", pub(l.Token, "/zip?id="+tr.inside), ""), 200).body)
	if len(names) != 1 || !strings.HasSuffix(names[0], "inside.txt") {
		t.Fatalf("chose inside.txt, got %v", names)
	}
	names = zipNames(t, a.expect(a.do("GET", pub(l.Token, "/zip?id="+tr.sub+"&id="+tr.inside), ""), 200).body)
	if !slices.ContainsFunc(names, func(n string) bool { return strings.HasSuffix(n, "deep.txt") }) || len(names) < 2 {
		t.Fatalf("chose Sub and inside.txt, got %v", names)
	}
	// Outside the link, alone or among what is inside, by any ID: nothing, and no download counted.
	for _, id := range []string{tr.secret, tr.private, tr.root, "01ZZZZZZZZZZZZZZZZZZZZZZZZ", tr.inside + "&id=" + tr.secret} {
		a.expect(a.do("GET", pub(l.Token, "/zip?id="+id), ""), 404)
	}
	// What is in the trash is not shown either.
	gone := owner.tusUpload(tr.shared, "gone.txt", "gone")
	owner.expect(owner.do("DELETE", "/api/v1/nodes/"+gone, "", "If-Match", owner.rev(gone)), 204)
	a.expect(a.do("GET", pub(l.Token, "/zip?id="+gone), ""), 404)
	a.expect(a.do("GET", pub(l.Token, "/zip?"+strings.Repeat("id="+tr.inside+"&", 1001)), ""), 400)
	a.expect(a.do("GET", pub(l.Token, "/zip"), ""), 200) // the third: the refused ones counted nothing
	a.expect(a.do("GET", pub(l.Token, "/zip?id="+tr.inside), ""), 410)

	upload := owner.link(tr.shared, `{"allow_upload":true}`)
	a.expect(a.do("GET", pub(upload.Token, "/zip?id="+tr.inside), ""), 403)
}

// K729: what a link shows, saved into one's own files when signed in on the same server.
func TestLinkSaveToMyFiles(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l := owner.link(tr.shared, `{"allow_download":true,"max_downloads":3}`)
	_, bob, bobRoot := owner.addUser("bob", "")
	children := func(c *client, id string) map[string]node {
		var out struct{ Items []node }
		c.expect(c.do("GET", "/api/v1/nodes/"+id+"/children", ""), 200).json(&out)
		m := map[string]node{}
		for _, n := range out.Items {
			m[n.Name] = n
		}
		return m
	}

	// Not signed in: nothing, and nothing counted.
	a := owner.anon()
	a.expect(a.do("POST", pub(l.Token, "/save"), `{"ids":["`+tr.inside+`"]}`), 401)
	// Outside the link, or into someone else's folder: nothing.
	for _, id := range []string{tr.secret, tr.private, tr.root, "01ZZZZZZZZZZZZZZZZZZZZZZZZ"} {
		bob.expect(bob.do("POST", pub(l.Token, "/save"), `{"ids":["`+tr.inside+`","`+id+`"]}`), 404)
	}
	bob.expect(bob.do("POST", pub(l.Token, "/save"), `{"ids":["`+tr.inside+`"],"parent_id":"`+tr.private+`"}`), 404)
	// From another site, with bob's cookie: refused.
	bob.expect(bob.do("POST", pub(l.Token, "/save"), `{"ids":["`+tr.inside+`"]}`, "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"), 403)
	bob.expect(bob.do("POST", pub(l.Token, "/save"), `{"ids":[`+strings.TrimSuffix(strings.Repeat(`"`+tr.inside+`",`, 1001), ",")+`]}`), 400)
	if len(children(bob, bobRoot)) != 0 {
		t.Fatal("a refused save left something")
	}

	var saved struct{ Items []node }
	bob.expect(bob.do("POST", pub(l.Token, "/save"), `{"ids":["`+tr.inside+`"]}`), 201).json(&saved)
	mine := children(bob, bobRoot)
	if len(saved.Items) != 1 || mine["inside.txt"].ID == "" || mine["inside.txt"].ID == tr.inside {
		t.Fatalf("saved %+v, bob has %+v", saved.Items, mine)
	}
	if got := string(bob.expect(bob.do("GET", "/api/v1/nodes/"+mine["inside.txt"].ID+"/content", ""), 200).body); got != "inside content" {
		t.Fatalf("the copy says %q", got)
	}
	// All of it, into a folder of bob's own.
	into := bob.mkdir(bobRoot, "From links")
	bob.expect(bob.do("POST", pub(l.Token, "/save"), `{"parent_id":"`+into.ID+`"}`), 201)
	folder := children(bob, into.ID)["Shared"]
	if folder.ID == "" || children(bob, children(bob, folder.ID)["Sub"].ID)["deep.txt"].ID == "" {
		t.Fatal("the whole folder did not arrive")
	}
	// The owner's files are as they were, and stay theirs.
	if len(children(owner, tr.shared)) != 2 {
		t.Fatal("the owner's folder changed")
	}
	// Three downloads: two saves and one more; then the link is used up.
	a.expect(a.do("GET", pub(l.Token, "/zip"), ""), 200)
	bob.expect(bob.do("POST", pub(l.Token, "/save"), `{}`), 410)

	// Upload only: nothing to take.
	upload := owner.link(tr.shared, `{"allow_upload":true}`)
	bob.expect(bob.do("POST", pub(upload.Token, "/save"), `{}`), 403)
	// A password: only after it is given.
	locked := owner.link(tr.shared, `{"allow_download":true,"password":"open sesame"}`)
	bob.expect(bob.do("POST", pub(locked.Token, "/save"), `{"ids":["`+tr.inside+`"]}`), 401)
	bob.expect(bob.do("POST", pub(locked.Token, "/unlock"), `{"password":"open sesame"}`), 204)
	bob.expect(bob.do("POST", pub(locked.Token, "/save"), `{"ids":["`+tr.inside+`"]}`), 201)
	// A link for one account: that account only.
	_, carol, _ := owner.addUser("carol", "")
	forCarol := shareWith(owner, tr.inside, "carol", 201)
	bob.expect(bob.do("POST", pub(forCarol.Token, "/save"), `{}`), 404)
	carol.expect(carol.do("POST", pub(forCarol.Token, "/save"), `{}`), 201)
	// Too big for the space one has.
	_, small, _ := owner.addUser("dan", `,"quota_bytes":5`)
	small.expect(small.do("POST", pub(locked.Token, "/unlock"), `{"password":"open sesame"}`), 204)
	small.expect(small.do("POST", pub(locked.Token, "/save"), `{"ids":["`+tr.inside+`"]}`), 413)
	// Refusals take nothing from the link: a folder not one's own, no space, then the one download.
	once := owner.link(tr.shared, `{"allow_download":true,"max_downloads":1}`)
	bob.expect(bob.do("POST", pub(once.Token, "/save"), `{"parent_id":"`+tr.private+`"}`), 404)
	bob.expect(bob.do("POST", pub(once.Token, "/save"), `{"parent_id":"`+mine["inside.txt"].ID+`"}`), 400)
	small.expect(small.do("POST", pub(once.Token, "/save"), `{}`), 413)
	bob.expect(bob.do("POST", pub(once.Token, "/save"), `{}`), 201)
	// A vault file's link shows sealed bytes, opened only in the browser: not saved.
	sealed := owner.tusUpload(tr.shared, "photo.jpg.kbv", "sealed bytes")
	vaultLink := owner.link(sealed, `{"allow_download":true}`)
	bob.expect(bob.do("POST", pub(vaultLink.Token, "/save"), `{}`), 403)
}

// K813: one link for several items shows those, and nothing beside them: not their folder, not a
// sibling left out, not the owner's other files, by any route.
func TestLinkForSeveral(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	left := owner.tusUpload(tr.shared, "left-out.txt", "LEFT OUT") // beside the chosen, not chosen
	var l struct {
		linkResp
		Items []string `json:"items"`
	}
	owner.expect(owner.do("POST", "/api/v1/links", `{"items":["`+tr.inside+`","`+tr.sub+`","`+tr.inside+`"],"allow_download":true,"max_downloads":5}`), 201).json(&l)
	if len(l.Items) != 2 || l.Items[0] != tr.inside {
		t.Fatalf("items %v (a repeat counts once)", l.Items)
	}
	a := owner.anon()
	var info struct {
		Root  struct{ ID, Name, Kind string }
		Items int `json:"items"`
	}
	a.expect(a.do("GET", pub(l.Token, ""), ""), 200).json(&info)
	if info.Root.Kind != "dir" || info.Items != 2 || info.Root.ID != l.ID {
		t.Fatalf("info %+v", info)
	}
	names := func(path string) []string {
		var out struct{ Items []struct{ Name string } }
		a.expect(a.do("GET", pub(l.Token, path), ""), 200).json(&out)
		var n []string
		for _, i := range out.Items {
			n = append(n, i.Name)
		}
		return n
	}
	if got := names("/nodes/" + l.ID + "/children"); !slices.Equal(got, []string{"inside.txt", "Sub"}) {
		t.Fatalf("the items: %v", got)
	}
	if got := names("/nodes/" + tr.sub + "/children"); !slices.Equal(got, []string{"deep.txt"}) {
		t.Fatalf("inside an item: %v", got)
	}
	if got := names("/nodes/" + tr.deep + "/path"); len(got) < 2 || got[1] != "Sub" {
		t.Fatalf("the path starts at the link's own folder: %v", got)
	}
	if got := string(a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.deep+"/content"), ""), 200).body); got != "deep content" {
		t.Fatalf("%q", got)
	}
	// Nothing beside them, by any route: the folder they are in, a sibling, the owner's other files.
	for _, id := range []string{tr.shared, left, tr.secret, tr.private, tr.root, "01ZZZZZZZZZZZZZZZZZZZZZZZZ"} {
		for _, rest := range []string{"/content", "/children", "/path", "/text", "/thumbnail?size=256", "/thumbnail?size=2048", "/archive"} {
			if r := a.do("GET", pub(l.Token, "/nodes/"+id+rest), ""); r.StatusCode != 404 && r.StatusCode != 400 {
				t.Errorf("%s%s: %d %s", id, rest, r.StatusCode, r.body)
			}
		}
		a.expect(a.do("GET", pub(l.Token, "/zip?id="+id), ""), 404)
	}
	// All of it as one zip: the items and what is in them, nothing else.
	zipped := strings.Join(zipNames(t, a.expect(a.do("GET", pub(l.Token, "/zip"), ""), 200).body), " ")
	if !strings.Contains(zipped, "inside.txt") || !strings.Contains(zipped, "deep.txt") || strings.Contains(zipped, "left-out") || strings.Contains(zipped, "secret") {
		t.Fatalf("zip: %s", zipped)
	}
	// Saved into someone's own files: the items.
	_, bob, bobRoot := owner.addUser("bob", "")
	bob.expect(bob.do("POST", pub(l.Token, "/save"), `{}`), 201)
	var mine struct{ Items []node }
	bob.expect(bob.do("GET", "/api/v1/nodes/"+bobRoot+"/children", ""), 200).json(&mine)
	if len(mine.Items) != 2 {
		t.Fatalf("bob has %+v", mine.Items)
	}
	// Never a way in for uploads.
	a.expect(a.do("POST", pub(l.Token, "/uploads"), "", "Tus-Resumable", "1.0.0", "Upload-Length", "1", "Upload-Metadata", meta("filename", "x.txt")), 403)
	owner.expect(owner.do("PATCH", "/api/v1/links/"+l.ID, `{"allow_upload":true}`), 400)
	// Not even when its first item is a folder, which a link for one could take uploads into.
	var folderFirst linkResp
	owner.expect(owner.do("POST", "/api/v1/links", `{"items":["`+tr.sub+`","`+tr.inside+`"],"allow_download":true}`), 201).json(&folderFirst)
	owner.expect(owner.do("PATCH", "/api/v1/links/"+folderFirst.ID, `{"allow_upload":true}`), 400)
	// An item in the trash is gone from it; all of them, and the link opens nothing.
	owner.expect(owner.do("DELETE", "/api/v1/nodes/"+tr.inside, "", "If-Match", owner.rev(tr.inside)), 204)
	if got := names("/nodes/" + l.ID + "/children"); !slices.Equal(got, []string{"Sub"}) {
		t.Fatalf("after the trash: %v", got)
	}
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), ""), 404)
	owner.expect(owner.do("DELETE", "/api/v1/nodes/"+tr.sub, "", "If-Match", owner.rev(tr.sub)), 204)
	a.expect(a.do("GET", pub(l.Token, ""), ""), 404)
}

// K813: what a link for several may hold, and what it may not.
func TestLinkForSeveralRefuses(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	_, bob, bobRoot := owner.addUser("bob", "")
	bobs := bob.tusUpload(bobRoot, "bobs.txt", "BOB")
	vault := owner.mkdir(tr.root, "KeptBox Vault")
	sealed := owner.tusUpload(vault.ID, "x.kbv", "sealed")
	for body, status := range map[string]int{
		`{"items":["` + tr.inside + `"],"allow_download":true}`:                                          400, // one: a link for one
		`{"items":["` + tr.inside + `","` + tr.inside + `"],"allow_download":true}`:                      400, // one, twice
		`{"items":["` + tr.inside + `","` + bobs + `"],"allow_download":true}`:                           404, // someone else's
		`{"items":["` + tr.inside + `","` + tr.root + `"],"allow_download":true}`:                        400, // all of My files
		`{"items":["` + tr.inside + `","` + sealed + `"],"allow_download":true}`:                         400, // the vault's
		`{"items":["` + tr.inside + `","` + vault.ID + `"],"allow_download":true}`:                       400,
		`{"items":["` + tr.shared + `","` + tr.private + `"],"allow_download":true,"allow_upload":true}`: 400, // no uploads
		`{"items":["` + tr.inside + `","` + tr.secret + `"]}`:                                            400, // viewing at least
	} {
		owner.expect(owner.do("POST", "/api/v1/links", body), status)
	}
	many := make([]string, 1001)
	for i := range many {
		many[i] = `"` + fmt.Sprintf("01X%023d", i) + `"`
	}
	owner.expect(owner.do("POST", "/api/v1/links", `{"items":[`+strings.Join(many, ",")+`],"allow_download":true}`), 400)
	// The one-node route does not take items.
	owner.expect(owner.do("POST", "/api/v1/nodes/"+tr.inside+"/links", `{"items":["`+tr.secret+`"],"allow_download":true}`), 400)
	bob.expect(bob.do("POST", "/api/v1/links", `{"items":["`+tr.inside+`","`+tr.secret+`"],"allow_download":true}`), 404)
}

// Finding 1: saving a shared subfolder named "KeptBox Vault" into My files must not put another
// account's files into the recipient's vault folder or hide them from My files.
func TestSaveSharedVaultNamedFolderDoesNotEnterVault(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	sub := owner.mkdir(root, "Shared")
	named := owner.mkdir(sub.ID, "KeptBox Vault")
	owner.tusUpload(named.ID, "notes.txt", "from another account")
	l := owner.link(named.ID, `{"allow_download":true}`)

	_, bob, bobRoot := owner.addUser("bob", "")
	var saved struct{ Items []node }
	bob.expect(bob.do("POST", pub(l.Token, "/save"), `{}`), 201).json(&saved)
	if len(saved.Items) != 1 {
		t.Fatalf("saved: %+v", saved.Items)
	}
	if saved.Items[0].Name == "KeptBox Vault" {
		t.Fatalf("saved folder took the vault folder name at root: %+v", saved.Items[0])
	}
	var mine struct{ Items []node }
	bob.expect(bob.do("GET", "/api/v1/nodes/"+bobRoot+"/children", ""), 200).json(&mine)
	if len(mine.Items) != 1 || mine.Items[0].ID != saved.Items[0].ID {
		t.Fatalf("saved folder missing from bob's My files: %+v", mine.Items)
	}
	// Starting bob's vault over must not touch the saved folder or its file.
	bob.expect(bob.do("PUT", "/api/v1/me/vault", `{"header":"h1","revision":0}`), 200)
	bob.expect(bob.do("POST", "/api/v1/me/vault/delete", `{"password":"another good password"}`), 204)
	bob.expect(bob.do("GET", "/api/v1/nodes/"+saved.Items[0].ID, ""), 200)
	// Renaming a folder at the top of My files to "KeptBox Vault" is refused with 403 vault_folder.
	hand := bob.mkdir(bobRoot, "Ordinary")
	bob.expect(bob.do("PATCH", "/api/v1/nodes/"+hand.ID, `{"name":"KeptBox Vault"}`, "If-Match", fmt.Sprint(hand.Rev)), 403)
}

// Finding 4: a big preview the server cannot make (AVIF, damaged image, invalid size) must not
// consume a download from the link's limit, so falling back to the file itself still works.
func TestFailedPublicPreviewDoesNotCountDownload(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	avif := owner.tusUpload(root, "holiday.avif", "not-a-supported-decoder-format")
	l := owner.link(avif, `{"allow_download":true,"max_downloads":1}`)

	a := owner.anon()
	// Invalid size: 400 and counts nothing.
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+avif+"/thumbnail?size=9999"), ""), 400)
	// Unsupported image (AVIF): 415 and counts nothing.
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+avif+"/thumbnail?size=2048"), ""), 415)
	// Falling back to the file itself must succeed and use the single allowed download.
	if got := string(a.expect(a.do("GET", pub(l.Token, "/nodes/"+avif+"/content"), ""), 200).body); got != "not-a-supported-decoder-format" {
		t.Fatalf("fallback content: %q", got)
	}
	// Now the link is exhausted: a fresh visitor gets 410 on both content and preview (not 415).
	b := owner.anon()
	b.expect(b.do("GET", pub(l.Token, "/nodes/"+avif+"/content"), ""), 410)
	b.expect(b.do("GET", pub(l.Token, "/nodes/"+avif+"/thumbnail?size=2048"), ""), 410)
}

// The owner sees how often a link was opened: once for a visit however often its page is loaded, not before the
// password, not by the owner, and not for a link that has ended. Nobody else learns the number.
func TestLinkOpensAreCounted(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	l := owner.link(tr.shared, `{"allow_download":true,"password":"open sesame"}`)
	type opens struct {
		ID       string `json:"id"`
		Count    int64  `json:"open_count"`
		OpenedAt *int64 `json:"opened_at"`
	}
	seen := func() opens {
		t.Helper()
		var list struct{ Items []opens }
		owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.shared+"/links", ""), 200).json(&list)
		if len(list.Items) != 1 {
			t.Fatalf("links %+v", list.Items)
		}
		return list.Items[0]
	}
	if s := seen(); s.Count != 0 || s.OpenedAt != nil {
		t.Fatalf("a new link: %+v", s)
	}
	visit := func(c *client) {
		t.Helper()
		c.expect(c.do("GET", pub(l.Token, ""), ""), 401)
		c.expect(c.do("POST", pub(l.Token, "/unlock"), `{"password":"open sesame"}`), 204)
		for range 3 {
			r := c.expect(c.do("GET", pub(l.Token, ""), ""), 200)
			if strings.Contains(string(r.body), "open") {
				t.Fatalf("the public side tells about opens: %s", r.body)
			}
		}
		c.expect(c.do("GET", pub(l.Token, "/nodes/"+tr.inside+"/content"), ""), 200)
	}
	a := owner.anon()
	a.expect(a.do("GET", pub(l.Token, ""), ""), 401)
	if s := seen(); s.Count != 0 {
		t.Fatalf("counted before the password: %+v", s)
	}
	visit(owner.anon())
	if s := seen(); s.Count != 1 || s.OpenedAt == nil || *s.OpenedAt == 0 {
		t.Fatalf("one visit: %+v", s)
	}
	visit(owner.anon())
	visit(owner) // to look at it oneself is no visit
	if s := seen(); s.Count != 2 {
		t.Fatalf("two visits and the owner's: %+v", s)
	}
	// Used up: nothing is shown, so nothing is counted.
	owner.expect(owner.do("PATCH", "/api/v1/links/"+l.ID, `{"max_downloads":1}`), 200)
	b := owner.anon()
	if r := b.do("GET", pub(l.Token, ""), ""); r.StatusCode == 200 {
		t.Fatal("a used up link opened")
	}
	if s := seen(); s.Count != 2 {
		t.Fatalf("a used up link was counted: %+v", s)
	}
}

// The film inside a motion photo goes to whoever may have the photo, and to nobody else; through a link it is a
// download like the photo.
func TestTheFilmInAMotionPhoto(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	film := "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom" + strings.Repeat("f", 600)
	xmp := "http://ns.adobe.com/xap/1.0/\x00" + fmt.Sprintf(`GCamera:MicroVideoOffset="%d"`, len(film))
	photo := owner.tusUpload(root, "moving.jpg", "\xff\xd8\xff\xe1\x00"+string(rune(len(xmp)+2))+xmp+"\xff\xd9"+film)
	still := owner.tusUpload(root, "still.jpg", "\xff\xd8\xff\xd9"+strings.Repeat("s", 600))
	at := "/api/v1/nodes/" + photo
	// The apps ask whether there is one without fetching it.
	if r := owner.expect(owner.do("HEAD", at+"/content?motion=1", ""), 200); r.Header.Get("Content-Type") != "video/mp4" || len(r.body) > 0 {
		t.Fatalf("asked only: %d bytes of %s", len(r.body), r.Header.Get("Content-Type"))
	}
	owner.expect(owner.do("HEAD", "/api/v1/nodes/"+still+"/content?motion=1", ""), 404)
	r := owner.expect(owner.do("GET", at+"/content?motion=1", ""), 200)
	if string(r.body) != film || r.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("%d bytes of %s", len(r.body), r.Header.Get("Content-Type"))
	}
	if r := owner.expect(owner.do("GET", at+"/content?motion=1", "", "Range", "bytes=4-7"), 206); string(r.body) != "ftyp" {
		t.Fatalf("a part of it: %q", r.body)
	}
	owner.expect(owner.do("GET", "/api/v1/nodes/"+still+"/content?motion=1", ""), 404)
	a := owner.anon()
	a.expect(a.do("GET", at+"/content?motion=1", ""), 401)
	l := owner.link(photo, `{"allow_download":true,"max_downloads":1}`)
	for range 3 { // asking uses up no download
		a.expect(a.do("HEAD", pub(l.Token, "/nodes/"+photo+"/content?motion=1"), ""), 200)
	}
	a.expect(a.do("GET", pub(l.Token, "/nodes/"+photo+"/content?motion=1"), ""), 200)
	b := owner.anon()
	if r := b.do("GET", pub(l.Token, "/nodes/"+photo+"/content?motion=1"), ""); r.StatusCode == 200 {
		t.Fatal("the link's one download was used, and the film still came")
	}
}
