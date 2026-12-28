package api_test

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Every route the server has, read from api.go, asked by everybody who has no business there. A new route is in it by
// itself; one that strangers may call has to be written down here first (threat model, open point 6).

// openToAll may be asked without signing in. Each has checks of its own, tested beside its code.
var openToAll = []string{
	"GET /api/v1/health", "GET /api/v1/server/proof", "GET /api/v1/setup", "POST /api/v1/setup", "POST /api/v1/setup/location",
	"POST /api/v1/setup/database", "POST /api/v1/auth/login", "POST /api/v1/auth/app-token", "POST /api/v1/auth/logout",
	"POST /api/v1/auth/passkey/begin", "POST /api/v1/auth/passkey/finish", "OPTIONS /api/v1/uploads", "GET /custom.css",
	// With a link: what the link gives. Its password is asked for below.
	"GET /api/v1/public/{token}", "POST /api/v1/public/{token}/unlock", "OPTIONS /api/v1/public/{token}/uploads",
}

type route struct{ method, path, how string }

func (r route) String() string { return r.method + " " + r.path }

func everyRoute(t *testing.T) (all []route) {
	t.Helper()
	src, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`mux\.(?:Handle|HandleFunc)\("([A-Z]+) (/[^"]*)", (.*)`).FindAllStringSubmatch(string(src), -1) {
		all = append(all, route{m[1], m[2], m[3]})
	}
	// Written in another way it would not be found: all but the pages, WebDAV and the answer to anything else under /api/.
	if n := strings.Count(string(src), "mux.Handle"); n != len(all)+4 {
		t.Fatalf("%d routes in api.go, %d read here", n-4, len(all))
	}
	return all
}

// victim is an account with one of everything. Every name and every text in it has the mark.
const mark = "zqmarkqz"

type victim struct {
	*client
	root, dir, file, trashed, album, link, token, locked, upload, version, appPassword, device, user string
	rev                                                                                              int64
}

func newVictim(admin *client) victim {
	t := admin.t
	u, c, root := admin.addUser("vera", "")
	v := victim{client: c, root: root, user: u.ID}
	v.dir = c.mkdir(root, mark+" folder").ID
	v.file = c.tusUpload(v.dir, mark+".txt", "first "+mark)
	c.tusUploadReplace(v.dir, mark+".txt", "second "+mark)
	var versions struct {
		Items []struct {
			ID any `json:"id"`
		} `json:"items"`
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+v.file+"/versions", ""), 200).json(&versions)
	if len(versions.Items) == 0 {
		t.Fatal("no older version")
	}
	v.version = fmt.Sprint(versions.Items[0].ID)
	v.trashed = c.tusUpload(v.dir, mark+" gone.txt", "gone "+mark)
	c.trash(v.trashed)
	v.locked = c.tusUpload(v.dir, mark+" locked.jpg", "locked "+mark)
	c.lockItems(v.locked)
	var a struct {
		ID string `json:"id"`
	}
	c.expect(c.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"%s album","items":[]}`, mark)), 201).json(&a)
	v.album = a.ID
	l := c.link(v.dir, `{"allow_download":true,"password":"the link's own"}`)
	v.link, v.token = l.ID, l.Token
	r := c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "20", "Upload-Metadata", meta("filename", mark+" half.txt", "parent_id", v.dir))
	c.expect(r, 201)
	v.upload = r.Header.Get("Location")[strings.LastIndex(r.Header.Get("Location"), "/")+1:]
	_, _, v.appPassword = c.appPassword(mark + " phone")
	v.device = c.devices()[0].ID
	v.rev = 1
	return v
}

// state is all the victim has, as they see it.
func (v victim) state() string {
	v.t.Helper()
	var b strings.Builder
	for _, p := range []string{"/nodes/" + v.root + "/children", "/nodes/" + v.dir + "/children", "/nodes/" + v.file + "/content", "/nodes/" + v.file + "/versions",
		"/nodes/" + v.dir + "/members", "/nodes/" + v.dir + "/links", "/trash", "/links", "/albums", "/albums/" + v.album, "/albums/" + v.album + "/items", "/me/favorites", "/me/app-passwords", "/me/vault"} {
		r := v.do("GET", "/api/v1"+p, "")
		fmt.Fprintf(&b, "%s %d %s\n", p, r.StatusCode, r.body)
	}
	r := v.do("HEAD", "/api/v1/uploads/"+v.upload, "", "Tus-Resumable", "1.0.0")
	fmt.Fprintf(&b, "upload %d %s\n", r.StatusCode, r.Header.Get("Upload-Offset"))
	b.WriteString(regexp.MustCompile(`"last_used[a-z_]*":[^,}]*`).ReplaceAllString(string(v.do("GET", "/api/v1/locked", "").body), ""))
	return regexp.MustCompile(`"last_used[a-z_]*":[^,}]*`).ReplaceAllString(b.String(), "")
}

// at puts the victim's things where the route wants one.
func (v victim) at(path string) string {
	id := v.file
	switch {
	case strings.Contains(path, "/trash/{id}"):
		id = v.trashed
	case strings.Contains(path, "/links/{id}"):
		id = v.link
	case strings.Contains(path, "/locked/items/{id}"):
		id = v.locked
	case strings.Contains(path, "/uploads/{id}"):
		id = v.upload
	case strings.Contains(path, "/app-passwords/{id}"):
		id = v.appPassword
	case strings.Contains(path, "/devices/{id}"):
		id = v.device
	case strings.HasSuffix(path, "/children"), strings.HasSuffix(path, "/links"), strings.HasSuffix(path, "/members"), strings.HasSuffix(path, "/folder-sizes"),
		strings.HasSuffix(path, "/rollback"), strings.HasSuffix(path, "/at"), strings.HasSuffix(path, "/trash"), strings.HasSuffix(path, "/shares"), strings.Contains(path, "/shared/{id}"):
		id = v.dir
	}
	return strings.NewReplacer("{id}", id, "{vid}", v.version, "{token}", v.token, "{album}", v.album, "{member}", v.user, "{uid}", v.upload, "{node}", v.file,
		"{category}", "photos", "{name}", "none").Replace(path)
}

// bodies are what a thief would send: the victim's ids where the request takes any.
func (v victim) body(r route, thief string) string {
	items := fmt.Sprintf(`{"items":[{"id":%q,"rev":%d},{"id":%q,"rev":%d}]`, v.file, v.rev, v.dir, v.rev)
	switch r.path[len("/api/v1"):] {
	case "/nodes/trash", "/trash/purge", "/trash/restore":
		return fmt.Sprintf(`{"items":[{"id":%q,"rev":1},{"id":%q,"rev":1}]}`, v.file, v.trashed)
	case "/nodes/move":
		return items + fmt.Sprintf(`,"parent_id":%q}`, thief)
	case "/me/favorites":
		return fmt.Sprintf(`{"ids":[%q,%q],"on":true}`, v.file, v.dir)
	case "/links", "/albums/{album}/items":
		return fmt.Sprintf(`{"items":[%q,%q]}`, v.file, v.dir)
	case "/albums":
		return fmt.Sprintf(`{"name":"mine","items":[%q]}`, v.file)
	case "/locked/items", "/locked/restore", "/locked/purge", "/files/gone", "/me/clean-photos/keep", "/locked/held", "/albums/{album}/items/remove":
		return fmt.Sprintf(`{"ids":[%q,%q,%q]}`, v.file, v.locked, v.dir)
	case "/me/duplicates/clean":
		return fmt.Sprintf(`{"groups":[{"keep":%q,"remove":[{"id":%q,"rev":1}]}]}`, v.file, v.trashed)
	case "/nodes/{id}/copy", "/nodes/{id}/extract":
		return fmt.Sprintf(`{"parent_id":%q}`, thief)
	case "/nodes/{id}/compress":
		return fmt.Sprintf(`{"name":"all.zip","ids":[%q]}`, v.file)
	case "/nodes/{id}/children":
		return `{"name":"planted","kind":"dir"}`
	case "/nodes/{id}/members", "/nodes/{id}/shares", "/albums/{album}/members":
		return `{"username":"eve"}`
	case "/nodes/{id}":
		return `{"name":"taken","rev":1}`
	case "/nodes/{id}/edit":
		return `{"turns":1,"rev":1}`
	case "/me/excluded/{category}", "/me/included/{category}":
		return fmt.Sprintf(`{"folders":[%q]}`, v.dir)
	case "/me/import":
		return fmt.Sprintf(`{"kind":"takeout","node_id":%q}`, v.file)
	case "/albums/{album}", "/me/app-passwords/{id}", "/people/{id}":
		return `{"name":"taken"}`
	case "/shared/{id}/in-my-files", "/shared/{id}/in-photos":
		return `{"on":true}`
	}
	if r.method == "GET" || r.method == "HEAD" || r.method == "DELETE" {
		return ""
	}
	return `{}`
}

func (v victim) ask(who *client, r route, thief string) resp {
	path := v.at(r.path)
	switch r.path {
	case "/api/v1/zip":
		path += "?id=" + v.file
	case "/api/v1/search":
		path += "?q=" + mark
	case "/api/v1/users/search":
		path += "?q=ver"
	case "/api/v1/files":
		path += "?category=documents&folder=" + v.dir
	case "/api/v1/nodes/{id}/archive/entry", "/api/v1/public/{token}/nodes/{id}/archive/entry":
		path += "?path=a"
	case "/api/v1/nodes/{id}/at":
		path += "?at=" + time.Now().UTC().Format(time.RFC3339)
	}
	if strings.Contains(r.path, "/uploads") {
		h := []string{"Tus-Resumable", "1.0.0", "Upload-Offset", "0", "Upload-Length", "7", "Content-Type", "application/offset+octet-stream", "Upload-Metadata", meta("filename", "planted.txt", "parent_id", v.dir)}
		body := ""
		if r.method == "PATCH" {
			body = "planted"
		}
		return who.do(r.method, path, body, h...)
	}
	return who.do(r.method, path, v.body(r, thief))
}

func TestEveryRouteAskedByAStranger(t *testing.T) {
	t.Parallel()
	admin := newClient(t)
	admin.setup()
	v := newVictim(admin)
	before := v.state()
	for _, r := range everyRoute(t) {
		if slices.Contains(openToAll, r.String()) {
			continue
		}
		got := v.ask(admin.anon(), r, "nowhere")
		if got.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: %d for somebody who is not signed in: %.120s", r, got.StatusCode, got.body)
		}
		if strings.Contains(string(got.body), mark) {
			t.Errorf("%s tells a stranger: %.200s", r, got.body)
		}
	}
	if after := v.state(); after != before {
		t.Errorf("a stranger changed something:\n%s\n---\n%s", before, after)
	}
}

func TestEveryRouteAskedByAnotherAccount(t *testing.T) {
	t.Parallel()
	admin := newClient(t)
	adminRoot := admin.setup()
	v := newVictim(admin)
	_, eve, eveRoot := admin.addUser("eve", "")
	before := v.state()
	// Its own session's end; an answer that never ends; the key of its own session, without which nothing else answers it then (page_key_test.go).
	ends := []string{"POST /api/v1/auth/logout", "GET /api/v1/events", "POST /api/v1/auth/page-key"}
	for _, asker := range []struct {
		name string
		c    *client
		root string
	}{{"another account", eve, eveRoot}, {"the administrator", admin, adminRoot}} {
		for _, r := range everyRoute(t) {
			isAdmin := strings.HasPrefix(r.path, "/api/v1/admin/")
			if slices.Contains(ends, r.String()) || (isAdmin && asker.c == admin) || slices.Contains(openToAll, r.String()) {
				continue
			}
			got := v.ask(asker.c, r, asker.root)
			if isAdmin && got.StatusCode != http.StatusForbidden {
				t.Errorf("%s: %d for %s, who does not run the server", r, got.StatusCode, asker.name)
			}
			// What the asker said themselves comes back in some answers; the search for the mark is one.
			if strings.Contains(string(got.body), mark) && r.path != "/api/v1/search" {
				t.Errorf("%s tells %s: %.200s", r, asker.name, got.body)
			}
			names := strings.Contains(r.path, "{") && !strings.Contains(r.path, "{category}")
			if r.String() == "DELETE /api/v1/nodes/{id}/favorite" {
				names = false // one's own heart, which was not there: always allowed
			}
			if names && got.StatusCode < 300 {
				t.Errorf("%s: %d for %s with somebody else's id: %.200s", r, got.StatusCode, asker.name, got.body)
			}
			if got.StatusCode >= 500 {
				t.Errorf("%s: %d: %.200s", r, got.StatusCode, got.body)
			}
		}
		asker.c.expect(asker.c.do("GET", "/api/v1/me", ""), 200) // still signed in: the answers above were for them
		if after := v.state(); after != before {
			t.Errorf("%s changed something:\n%s\n---\n%s", asker.name, before, after)
		}
	}
	var found struct {
		Items []node `json:"items"`
	}
	eve.expect(eve.do("GET", "/api/v1/search?q="+mark, ""), 200).json(&found)
	if len(found.Items) > 0 {
		t.Errorf("found in somebody else's files: %v", found.Items)
	}
}

// An answer meant for one account must not stay in a cache others are served from.
func TestAnswersAreNotKeptForOthers(t *testing.T) {
	t.Parallel()
	admin := newClient(t)
	admin.setup()
	v := newVictim(admin)
	for _, r := range everyRoute(t) {
		if r.method != "GET" || strings.HasPrefix(r.path, "/api/v1/admin/") || slices.Contains(openToAll, r.String()) || r.path == "/api/v1/events" {
			continue
		}
		got := v.ask(v.client, r, v.root)
		if cc := got.Header.Get("Cache-Control"); got.StatusCode == 200 && !strings.Contains(cc, "private") && !strings.Contains(cc, "no-store") && !strings.Contains(cc, "no-cache") {
			t.Errorf("%s: Cache-Control %q", r, cc)
		}
		if got.StatusCode == 200 && got.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: no nosniff", r)
		}
	}
}
