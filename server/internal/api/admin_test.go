package api_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"hash"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/backup"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/migrate"
	"github.com/zeebo/blake3"
)

type adminUser struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	IsAdmin    bool   `json:"is_admin"`
	Disabled   bool   `json:"disabled"`
	QuotaBytes *int64 `json:"quota_bytes"`
	UsedBytes  int64  `json:"used_bytes"`
}

// addUser has the admin create an account and returns a signed-in client for it.
func (c *client) addUser(username, extra string) (adminUser, *client, string) {
	c.t.Helper()
	body := fmt.Sprintf(`{"username":%q,"email":"%s@example.com","password":"another good password"%s}`, username, username, extra)
	var u adminUser
	c.expect(c.do("POST", "/api/v1/admin/users", body), 201).json(&u)
	other := c.anon()
	var me struct {
		RootID string `json:"root_id"`
	}
	other.expect(other.do("POST", "/api/v1/auth/login", fmt.Sprintf(`{"login":%q,"password":"another good password"}`, username)), 200).json(&me)
	other.pw = "another good password"
	return u, other, me.RootID
}

func (c *client) startUpload(parent, name string, size int) (int, string) {
	r := c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0",
		"Upload-Length", fmt.Sprint(size), "Upload-Metadata", meta("filename", name, "parent_id", parent))
	return r.StatusCode, string(r.body)
}

func TestOnlyAdminsCanAdminister(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, _ := admin.addUser("bob", "")

	for _, rq := range [][2]string{
		{"GET", "/api/v1/admin/overview"},
		{"GET", "/api/v1/admin/users"},
		{"POST", "/api/v1/admin/users"},
		{"PATCH", "/api/v1/admin/users/whatever"},
	} {
		body := ""
		if rq[0] != "GET" {
			body = `{"username":"eve","email":"eve@example.com","password":"another good password","is_admin":true}`
		}
		bob.expect(bob.do(rq[0], rq[1], body), 403)
		admin.anon().expect(admin.anon().do(rq[0], rq[1], body), 401)
	}
	// Signing up through setup is closed once the server is set up.
	bob.anon().expect(bob.anon().do("POST", "/api/v1/setup", `{"username":"eve","email":"eve@example.com","password":"another good password"}`), 409)
}

func TestAdminCreatesAndListsUsers(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	u, bob, root := admin.addUser("bob", `,"quota_bytes":1000`)
	if u.IsAdmin || u.QuotaBytes == nil || *u.QuotaBytes != 1000 {
		t.Fatalf("%+v", u)
	}
	bob.tusUpload(root, "a.txt", strings.Repeat("x", 300))

	var list struct{ Items []adminUser }
	admin.expect(admin.do("GET", "/api/v1/admin/users", ""), 200).json(&list)
	if len(list.Items) != 2 || list.Items[1].Username != "bob" || list.Items[1].UsedBytes != 300 {
		t.Fatalf("%+v", list.Items)
	}
	var me struct {
		UsedBytes int64 `json:"used_bytes"`
		User      struct {
			QuotaBytes *int64 `json:"quota_bytes"`
		}
		DiskTotal *int64 `json:"disk_total"`
		DiskFree  *int64 `json:"disk_free"`
	}
	bob.expect(bob.do("GET", "/api/v1/me", ""), 200).json(&me)
	if me.UsedBytes != 300 || *me.User.QuotaBytes != 1000 {
		t.Fatalf("me %+v", me)
	}
	// With a quota, the quota is the limit: the disk is not told (K1125).
	if me.DiskTotal != nil || me.DiskFree != nil {
		t.Fatalf("a quota's holder is told the disk: %+v", me)
	}
	// Without one, the disk is: its size and what is left, for the side menu's bar.
	var adminMe struct {
		DiskTotal *int64 `json:"disk_total"`
		DiskFree  *int64 `json:"disk_free"`
	}
	admin.expect(admin.do("GET", "/api/v1/me", ""), 200).json(&adminMe)
	if adminMe.DiskTotal == nil || adminMe.DiskFree == nil || *adminMe.DiskTotal <= 0 || *adminMe.DiskFree > *adminMe.DiskTotal {
		t.Fatalf("no disk for one without a quota: %+v", adminMe)
	}
	var ov struct {
		Users    int    `json:"users"`
		Files    int64  `json:"files"`
		Bytes    int64  `json:"bytes"`
		Database string `json:"database"`
	}
	admin.expect(admin.do("GET", "/api/v1/admin/overview", ""), 200).json(&ov)
	wantDB := "sqlite"
	if dbtest.OnPostgres() {
		wantDB = "postgres"
	}
	if ov.Users != 2 || ov.Files != 1 || ov.Bytes != 300 || ov.Database != wantDB {
		t.Fatalf("overview %+v", ov)
	}
	admin.expect(admin.do("POST", "/api/v1/admin/users", `{"username":"bob","email":"other@example.com","password":"another good password"}`), 409)
}

func TestQuotaIsEnforcedEvenForConcurrentUploads(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, root := admin.addUser("bob", `,"quota_bytes":100`)

	if st, body := bob.startUpload(root, "big.bin", 101); st != 413 || !strings.Contains(body, "quota_exceeded") {
		t.Fatalf("over quota: %d %s", st, body)
	}
	// Six uploads of 30 bytes started at once: only three fit in 100.
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if st, _ := bob.startUpload(root, fmt.Sprintf("f%d", i), 30); st == 201 {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if ok != 3 {
		t.Fatalf("%d uploads started, want 3", ok)
	}
}

func TestTrashCountsTowardsQuota(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, root := admin.addUser("bob", `,"quota_bytes":100`)
	id := bob.tusUpload(root, "a.bin", strings.Repeat("x", 80))
	var n node
	bob.expect(bob.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
	bob.expect(bob.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", fmt.Sprint(n.Rev)), 204)
	if st, _ := bob.startUpload(root, "b.bin", 50); st != 413 {
		t.Fatalf("trash should still count: %d", st)
	}
	bob.expect(bob.do("DELETE", "/api/v1/trash/"+id, ""), 204)
	if st, _ := bob.startUpload(root, "b.bin", 50); st != 201 {
		t.Fatalf("space should be free after deleting forever: %d", st)
	}
	// Admins can lift the quota.
	var u adminUser
	admin.expect(admin.do("GET", "/api/v1/admin/users", ""), 200)
	var list struct{ Items []adminUser }
	admin.expect(admin.do("GET", "/api/v1/admin/users", ""), 200).json(&list)
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+list.Items[1].ID, `{"quota_bytes":null}`), 200).json(&u)
	if u.QuotaBytes != nil {
		t.Fatal("quota not lifted")
	}
	if st, _ := bob.startUpload(root, "c.bin", 10_000); st != 201 {
		t.Fatalf("unlimited: %d", st)
	}
}

func TestDisablingAnAccount(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	u, bob, root := admin.addUser("bob", "")
	folder := bob.mkdir(root, "Holiday")
	l := bob.link(folder.ID, `{"allow_download":true}`)
	stranger := admin.anon()
	stranger.expect(stranger.do("GET", pub(l.Token, ""), ""), 200)

	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"disabled":true}`), 200)
	bob.expect(bob.do("GET", "/api/v1/me", ""), 401)
	r := bob.anon().do("POST", "/api/v1/auth/login", `{"login":"bob","password":"another good password"}`)
	if r.StatusCode != 403 || !strings.Contains(string(r.body), "disabled") {
		t.Fatalf("login of disabled account: %d %s", r.StatusCode, r.body)
	}
	// A wrong password does not reveal that the account exists but is disabled.
	r = bob.anon().do("POST", "/api/v1/auth/login", `{"login":"bob","password":"wrong wrong wrong"}`)
	if r.StatusCode != 401 {
		t.Fatalf("wrong password: %d", r.StatusCode)
	}
	stranger.expect(stranger.do("GET", pub(l.Token, ""), ""), 404)

	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"disabled":false}`), 200)
	bob.anon().expect(bob.anon().do("POST", "/api/v1/auth/login", `{"login":"bob","password":"another good password"}`), 200)
	stranger.expect(stranger.do("GET", pub(l.Token, ""), ""), 200)
}

// An import goes on by itself for hours: it ends with the account.
func TestDisablingAnAccountStopsItsImport(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	u, bob, root := admin.addUser("bob", "")
	files := map[string]string{}
	for i := range 1500 {
		files[fmt.Sprintf("Takeout/Drive/%04d.txt", i)] = "content"
	}
	id := bob.tusUpload(root, "takeout.zip", zipOf(t, files))
	bob.expect(bob.do("POST", "/api/v1/me/import", fmt.Sprintf(`{"kind":"takeout","node_id":%q}`, id)), 202)
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"disabled":true}`), 200)
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"disabled":false}`), 200)
	bob.expect(bob.do("POST", "/api/v1/auth/login", `{"login":"bob","password":"another good password"}`), 200)
	for range 600 {
		var got struct {
			Job struct {
				State string `json:"state"`
			} `json:"job"`
		}
		bob.expect(bob.do("GET", "/api/v1/me/import", ""), 200).json(&got)
		if got.Job.State != "running" {
			if got.Job.State != "stopped" {
				t.Errorf("%q", got.Job.State)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("it goes on")
}

func TestAdminsCannotLockThemselvesOut(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	var list struct{ Items []adminUser }
	admin.expect(admin.do("GET", "/api/v1/admin/users", ""), 200).json(&list)
	me := list.Items[0].ID
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+me, `{"is_admin":false}`), 400)
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+me, `{"disabled":true}`), 400)

	// Another admin can be demoted while one remains.
	u, _, _ := admin.addUser("carol", `,"is_admin":true,"own_password":"correct horse battery"`)
	if !u.IsAdmin {
		t.Fatal("carol should be an admin")
	}
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"is_admin":false}`), 200)
	admin.expect(admin.do("GET", "/api/v1/admin/users", ""), 200)
}

func TestPasswordResetAndChange(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	u, bob, _ := admin.addUser("bob", "")

	// An admin reset signs the account out everywhere.
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"password":"temporary password 1","own_password":"correct horse battery"}`), 200)
	bob.expect(bob.do("GET", "/api/v1/me", ""), 401)
	bob.expect(bob.do("POST", "/api/v1/auth/login", `{"login":"bob","password":"temporary password 1"}`), 200)

	// A second device.
	phone := bob.anon()
	phone.expect(phone.do("POST", "/api/v1/auth/login", `{"login":"bob","password":"temporary password 1"}`), 200)

	bob.expect(bob.do("POST", "/api/v1/me/password", `{"current_password":"nope","new_password":"my own password!"}`), 403)
	bob.expect(bob.do("POST", "/api/v1/me/password", `{"current_password":"temporary password 1","new_password":"short"}`), 400)
	bob.expect(bob.do("POST", "/api/v1/me/password", `{"current_password":"temporary password 1","new_password":"my own password!"}`), 204)
	// This session stays, the other device is signed out.
	bob.expect(bob.do("GET", "/api/v1/me", ""), 200)
	phone.expect(phone.do("GET", "/api/v1/me", ""), 401)
	bob.anon().expect(bob.anon().do("POST", "/api/v1/auth/login", `{"login":"bob","password":"my own password!"}`), 200)
}

func TestUploadLinkCap(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	box := owner.mkdir(root, "Inbox")
	owner.expect(owner.do("POST", "/api/v1/nodes/"+box.ID+"/links", `{"allow_download":true,"max_upload_bytes":10}`), 400)
	l := owner.link(box.ID, `{"allow_upload":true,"max_upload_bytes":10}`)
	a := owner.anon()
	up := func(name, content string) int {
		r := a.do("POST", pub(l.Token, "/uploads"), "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(len(content)),
			"Upload-Metadata", meta("filename", name))
		if r.StatusCode != 201 {
			return r.StatusCode
		}
		return a.do("PATCH", r.Header.Get("Location"), content, "Tus-Resumable", "1.0.0",
			"Content-Type", "application/offset+octet-stream", "Upload-Offset", "0").StatusCode
	}
	if st := up("one.txt", "123456"); st != 204 {
		t.Fatalf("first: %d", st)
	}
	if st := up("two.txt", "123456"); st != 413 {
		t.Fatalf("over the link's cap: %d", st)
	}
	if st := up("three.txt", "1234"); st != 204 {
		t.Fatalf("exactly at the cap: %d", st)
	}
}

func TestDeletingAnAccount(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	u, bob, root := admin.addUser("bob", "")
	bob.tusUpload(root, "a.txt", "hello")
	l := bob.link(bob.mkdir(root, "Shared").ID, `{"allow_download":true}`)
	stranger := bob.anon()
	stranger.expect(stranger.do("GET", pub(l.Token, ""), ""), 200)
	path := "/api/v1/admin/users/" + u.ID

	bob.expect(bob.do("DELETE", path, `{"confirm":"bob"}`), 403) // not an administrator
	admin.expect(admin.do("DELETE", path, `{"confirm":"Bob"}`), 400)
	admin.expect(admin.do("DELETE", path, `{}`), 400)
	bob.expect(bob.do("GET", "/api/v1/me", ""), 200) // nothing happened

	var list struct{ Items []adminUser }
	admin.expect(admin.do("GET", "/api/v1/admin/users", ""), 200).json(&list)
	for _, x := range list.Items {
		if x.Username == "alice" {
			admin.expect(admin.do("DELETE", "/api/v1/admin/users/"+x.ID, `{"confirm":"alice"}`), 400) // not yourself
		}
	}
	admin.expect(admin.do("DELETE", path, `{"confirm":"bob","own_password":"correct horse battery"}`), 204)
	bob.expect(bob.do("GET", "/api/v1/me", ""), 401) // signed out
	stranger.expect(stranger.do("GET", pub(l.Token, ""), ""), 404)
	admin.expect(admin.do("DELETE", path, `{"confirm":"bob","own_password":"correct horse battery"}`), 404)
}

func TestZipAndExportOverHTTP(t *testing.T) {
	admin := newClient(t)
	adminRoot := admin.setup()
	admin.tusUpload(adminRoot, "admin-only.txt", "ADMIN")
	_, bob, root := admin.addUser("bob", "")
	folder := bob.mkdir(root, "Docs")
	bob.tusUpload(folder.ID, "a.txt", "hello")

	r := bob.expect(bob.do("GET", "/api/v1/me/export", ""), 200)
	if !strings.Contains(r.Header.Get("Content-Disposition"), "kept-export-bob") || r.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("headers %v", r.Header)
	}
	if !strings.Contains(string(r.body), "Docs/a.txt") || strings.Contains(string(r.body), "admin-only") {
		t.Fatal("export holds the wrong files")
	}
	r = bob.expect(bob.do("GET", "/api/v1/zip?id="+folder.ID, ""), 200)
	if !strings.Contains(r.Header.Get("Content-Disposition"), "Docs.zip") {
		t.Fatalf("name: %v", r.Header)
	}
	bob.expect(bob.do("GET", "/api/v1/zip", ""), 400)
	admin.expect(admin.do("GET", "/api/v1/zip?id="+folder.ID, ""), 404) // someone else's

	var n node
	bob.expect(bob.do("POST", "/api/v1/nodes/"+root+"/compress", fmt.Sprintf(`{"name":"pack","ids":[%q]}`, folder.ID)), 201).json(&n)
	if n.Name != "pack.zip" {
		t.Fatalf("name %q", n.Name)
	}
	bob.expect(bob.do("POST", "/api/v1/nodes/"+root+"/compress", fmt.Sprintf(`{"name":"pack","ids":[%q],"password":"abc"}`, folder.ID)), 400)
	admin.expect(admin.do("POST", "/api/v1/nodes/"+adminRoot+"/compress", fmt.Sprintf(`{"name":"steal","ids":[%q]}`, folder.ID)), 404)
}

// Custom CSS: set by administrators only, seen by everyone, as a stylesheet.
func TestCustomCSS(t *testing.T) {
	c := newClient(t)
	c.setup()
	_, member, _ := c.addUser("member", "")
	anon := c.anon()

	r := anon.expect(anon.do("GET", "/custom.css", ""), 200)
	if len(r.body) != 0 || r.Header.Get("Content-Type") != "text/css; charset=utf-8" || r.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("empty stylesheet: %q %v", r.body, r.Header)
	}

	member.expect(member.do("PUT", "/api/v1/admin/custom-css", `{"css":"body{}"}`), 403)
	member.expect(member.do("GET", "/api/v1/admin/custom-css", ""), 403)
	anon.expect(anon.do("PUT", "/api/v1/admin/custom-css", `{"css":"body{}"}`), 401)
	if r := anon.do("GET", "/custom.css", ""); len(r.body) != 0 {
		t.Fatal("a refused change was stored")
	}

	c.expect(c.do("PUT", "/api/v1/admin/custom-css", `{"css":"body{color:red}"}`), 204)
	c.expect(c.do("PUT", "/api/v1/admin/custom-css", `{"css":"body{color:blue}"}`), 204) // replaces
	r = anon.expect(anon.do("GET", "/custom.css", ""), 200)
	if string(r.body) != "body{color:blue}" {
		t.Fatalf("stylesheet: %q", r.body)
	}
	anon.expect(anon.do("GET", "/custom.css", "", "If-None-Match", r.Header.Get("ETag")), 304)
	if got := string(c.expect(c.do("GET", "/api/v1/admin/custom-css", ""), 200).body); !strings.Contains(got, "color:blue") {
		t.Fatalf("admin read: %s", got)
	}

	big, _ := json.Marshal(map[string]string{"css": strings.Repeat("a", 64<<10+1)})
	c.expect(c.do("PUT", "/api/v1/admin/custom-css", string(big)), 413)
}

type deviceItem struct {
	ID      string `json:"id"`
	Current bool   `json:"current"`
}

func (c *client) devices() []deviceItem {
	c.t.Helper()
	var out struct {
		Items []deviceItem `json:"items"`
	}
	c.expect(c.do("GET", "/api/v1/me/devices", ""), 200).json(&out)
	return out.Items
}

// A second signed-in device of the same account.
func (c *client) secondDevice(username, password string) *client {
	c.t.Helper()
	other := c.anon()
	other.expect(other.do("POST", "/api/v1/auth/login", fmt.Sprintf(`{"login":%q,"password":%q}`, username, password)), 200)
	return other
}

func TestDevices(t *testing.T) {
	c := newClient(t)
	c.setup()
	_, member, _ := c.addUser("member", "")
	password := "another good password"
	phone := member.secondDevice("member", password)
	tablet := member.secondDevice("member", password)

	list := member.devices()
	if len(list) != 3 {
		t.Fatalf("devices: %+v", list)
	}
	current := 0
	var phoneID string
	for _, d := range list {
		if d.Current {
			current++
		}
	}
	for _, d := range phone.devices() {
		if d.Current {
			phoneID = d.ID
		}
	}
	if current != 1 || phoneID == "" {
		t.Fatalf("current: %d %q", current, phoneID)
	}

	// Only one's own: an administrator's session does not reach it either.
	c.expect(c.do("DELETE", "/api/v1/me/devices/"+phoneID, ""), 404)
	phone.expect(phone.do("GET", "/api/v1/me", ""), 200)
	c.expect(c.do("DELETE", "/api/v1/me/devices/x", ""), 404)
	c.anon().expect(c.anon().do("GET", "/api/v1/me/devices", ""), 401)

	member.expect(member.do("DELETE", "/api/v1/me/devices/"+phoneID, ""), 204)
	phone.expect(phone.do("GET", "/api/v1/me", ""), 401)
	tablet.expect(tablet.do("GET", "/api/v1/me", ""), 200)

	// Everywhere else: the others end, this one goes on, and other accounts too.
	member.expect(member.do("POST", "/api/v1/me/devices/sign-out-others", ""), 204)
	tablet.expect(tablet.do("GET", "/api/v1/me", ""), 401)
	member.expect(member.do("GET", "/api/v1/me", ""), 200)
	c.expect(c.do("GET", "/api/v1/me", ""), 200)
}

func TestChangingThePasswordCanRemoveAppPasswords(t *testing.T) {
	c := newClient(t)
	c.setup()
	_, member, _ := c.addUser("member", "")
	password := "another good password"
	_, secret, _ := member.appPassword("laptop")
	dav := func() int {
		r := member.anon().do("PROPFIND", "/dav/", "", "Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("member:"+secret)), "Depth", "0")
		return r.StatusCode
	}
	if got := dav(); got != 207 {
		t.Fatalf("before: %d", got)
	}
	change := func(from, to string, remove bool) {
		t.Helper()
		member.expect(member.do("POST", "/api/v1/me/password", fmt.Sprintf(`{"current_password":%q,"new_password":%q,"remove_app_passwords":%t}`, from, to, remove)), 204)
	}
	change(password, "another long password", false)
	if got := dav(); got != 207 {
		t.Fatalf("kept unless asked: %d", got)
	}
	// A wrong password changes nothing, whatever else is asked.
	member.expect(member.do("POST", "/api/v1/me/password", `{"current_password":"wrong wrong","new_password":"a third long password","remove_app_passwords":true}`), 403)
	if got := dav(); got != 207 {
		t.Fatalf("after a refused change: %d", got)
	}
	change("another long password", "a third long password", true)
	if got := dav(); got != 401 {
		t.Fatalf("removed: %d", got)
	}
}

// The server keeps what the vault sends; rules are about whose it is, and about
// never losing the header.
func TestVaultStorage(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	_, other, _ := c.addUser("other", "")
	id := c.tusUpload(c.mkdir(root, "KeptBox Vault").ID, "x.kbv", "ciphertext")
	loose := c.tusUpload(root, "mine.txt", "an ordinary file")

	type header struct {
		Header   *string `json:"header"`
		Revision int64   `json:"revision"`
	}
	read := func(cl *client) header {
		var h header
		cl.expect(cl.do("GET", "/api/v1/me/vault", ""), 200).json(&h)
		return h
	}
	if h := read(c); h.Header != nil || h.Revision != 0 {
		t.Fatalf("no vault yet: %+v", h)
	}
	c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
	made := read(c).Revision // its revisions begin with the time it was made
	if h := read(c); *h.Header != "one" || made < 1_700_000_000_000 {
		t.Fatalf("created: %+v", h)
	}
	if h := read(other); h.Header != nil {
		t.Fatal("another account sees the vault")
	}

	// A second create, or a stale replace, must not overwrite it.
	c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"evil","revision":0}`), 412)
	c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"evil","revision":7}`), 412)
	if h := read(c); *h.Header != "one" {
		t.Fatalf("overwritten: %+v", h)
	}
	c.expect(c.do("PUT", "/api/v1/me/vault", fmt.Sprintf(`{"header":"two","revision":%d}`, made)), 200)
	if h := read(c); *h.Header != "two" || h.Revision != made+1 {
		t.Fatalf("replaced: %+v", h)
	}
	c.expect(c.do("PUT", "/api/v1/me/vault", fmt.Sprintf(`{"header":"","revision":%d}`, made+1)), 400)
	c.expect(c.do("PUT", "/api/v1/me/vault", fmt.Sprintf(`{"header":%q,"revision":%d}`, strings.Repeat("a", 9000), made+1)), 400)

	// Items: only for one's own files; gone from the list with the file.
	other.expect(other.do("PUT", "/api/v1/me/vault/items/"+id, `{"meta":"sealed"}`), 404)
	c.expect(c.do("PUT", "/api/v1/me/vault/items/"+root, `{"meta":"sealed"}`), 400)
	// Not one outside the vault's folder: marking would hide it from My files (review F7).
	c.expect(c.do("PUT", "/api/v1/me/vault/items/"+loose, `{"meta":"sealed"}`), 422)
	c.expect(c.do("PUT", "/api/v1/me/vault/items/"+id, `{"meta":""}`), 400)
	c.expect(c.do("PUT", "/api/v1/me/vault/items/"+id, `{"meta":"sealed"}`), 204)
	c.expect(c.do("PUT", "/api/v1/me/vault/items/"+id, `{"meta":"renamed"}`), 204)
	if got := string(c.expect(c.do("GET", "/api/v1/me/vault/items", ""), 200).body); !strings.Contains(got, "renamed") {
		t.Fatalf("items: %s", got)
	}
	if got := string(other.expect(other.do("GET", "/api/v1/me/vault/items", ""), 200).body); strings.Contains(got, "renamed") {
		t.Fatalf("another account's list: %s", got)
	}
	var n node
	c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
	c.expect(c.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", fmt.Sprintf(`"%d"`, n.Rev)), 204)
	if got := string(c.expect(c.do("GET", "/api/v1/me/vault/items", ""), 200).body); strings.Contains(got, "renamed") {
		t.Fatalf("a trashed item is listed: %s", got)
	}
	c.expect(c.do("POST", "/api/v1/auth/logout", ""), 204)
	c.expect(c.do("GET", "/api/v1/me/vault", ""), 401)
}

// Turning backup on, running it, and getting the files back with nothing but
// the target and the passphrase.
func placeOf(s backup.Status, name string) backup.Place {
	for _, p := range s.Places {
		if p.Name == name {
			return p
		}
	}
	return backup.Place{}
}

func waitForBackup(t *testing.T, c *client, place string) backup.Place {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var s backup.Status
		c.expect(c.do("GET", "/api/v1/me/backup", ""), 200).json(&s)
		p := placeOf(s, place)
		if p.Progress == nil && p.Backup != nil && (p.Backup.LastOkAt != nil || p.Backup.LastError != nil) {
			return p
		}
		if time.Now().After(deadline) {
			t.Fatalf("still going: %+v", p)
		}
	}
}

func TestBackupThroughTheAPI(t *testing.T) {
	dir := t.TempDir()
	srv := newServerWith(t, func(c *config.Config) { c.BackupTargets = []config.BackupTarget{{Name: "disk", Spec: dir}} })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	_, other, _ := c.addUser("other", "")
	c.tusUpload(root, "keep-me.txt", "very important")

	status := func(cl *client) backup.Status {
		var s backup.Status
		cl.expect(cl.do("GET", "/api/v1/me/backup", ""), 200).json(&s)
		return s
	}
	if s := status(c); len(s.Places) != 1 || s.Places[0].Backup != nil || s.Places[0].FreeBytes == nil {
		t.Fatalf("off: %+v", s)
	}
	c.expect(c.do("POST", "/api/v1/me/backup/run", `{"target":"disk"}`), 409)
	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"nowhere","passphrase":"a long passphrase"}`), 400)
	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"disk","passphrase":"short"}`), 400)
	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"disk","passphrase":"a long passphrase"}`), 204)
	c.expect(c.do("POST", "/api/v1/me/backup/run", `{"target":"disk"}`), 202)
	p := waitForBackup(t, c, "disk")
	if p.Backup.LastError != nil || p.Backup.Files == nil || *p.Backup.Files != 1 {
		t.Fatalf("done: %+v", p.Backup)
	}
	if s := status(other); s.Places[0].Backup != nil {
		t.Fatal("another account's backup shows")
	}
	if got := string(c.do("GET", "/api/v1/me/backup", "").body); strings.Contains(got, `"key"`) || strings.Contains(got, "repo") {
		t.Fatalf("status gives away: %s", got)
	}

	target := &backup.Folder{Dir: dir}
	repo, keys, err := backup.FindRepo(context.Background(), target, "a long passphrase")
	if err != nil {
		t.Fatal(err)
	}
	e := &backup.Engine{Target: target, Repo: repo, Keys: keys, NewHash: func() hash.Hash { return blake3.New() }, Now: time.Now}
	dest := t.TempDir()
	if _, err := e.Restore(context.Background(), "", dest); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dest, "keep-me.txt")); string(got) != "very important" {
		t.Fatalf("restored %q", got)
	}

	c.expect(c.do("POST", "/api/v1/me/backup/off", `{"target":"disk"}`), 204)
	if s := status(c); s.Places[0].Backup != nil {
		t.Fatalf("still on: %+v", s)
	}
	if entries, _ := target.List(context.Background(), repo); len(entries) == 0 {
		t.Fatal("turning it off must not delete the backup")
	}
}

// On a disk of one's own a backup is a plain copy, unless asked otherwise; a cloud
// never gets one.
func TestPlainCopyThroughTheAPI(t *testing.T) {
	dir := t.TempDir()
	srv := newServerWith(t, func(c *config.Config) {
		c.BackupTargets = []config.BackupTarget{{Name: "disk", Spec: dir}, {Name: "cloud", Spec: "rclone:remote:path"}}
	})
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	c.tusUpload(root, "readable.txt", "no KeptBox needed")

	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"cloud","passphrase":""}`), 400)
	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"disk","passphrase":""}`), 204)
	c.expect(c.do("POST", "/api/v1/me/backup/run", `{"target":"disk"}`), 202)
	p := waitForBackup(t, c, "disk")
	if p.Backup.LastOkAt == nil || !p.Backup.Plain || p.Kind != "folder" {
		t.Fatalf("%+v", p)
	}
	other, _ := func() (*client, error) { _, o, _ := c.addUser("other", ""); return o, nil }()
	notMine := c.mkdir(root, "Mine")
	other.expect(other.do("PUT", "/api/v1/me/backup", `{"target":"disk","passphrase":""}`), 204)
	other.expect(other.do("PUT", "/api/v1/me/backup/folders", `{"target":"disk","folders":["`+notMine.ID+`"]}`), 404)
	c.expect(c.do("PUT", "/api/v1/me/backup/folders", `{"target":"disk","folders":["`+notMine.ID+`"]}`), 204)
	// Each one is looked for: a list without end would keep the server looking.
	c.expect(c.do("PUT", "/api/v1/me/backup/folders", `{"target":"disk","folders":["`+strings.Repeat(notMine.ID+`","`, 1000)+notMine.ID+`"]}`), 400)
	var s backup.Status
	c.expect(c.do("GET", "/api/v1/me/backup", ""), 200).json(&s)
	if f := placeOf(s, "disk").Backup.Folders; len(f) != 1 || f[0] != notMine.ID {
		t.Fatalf("folders: %+v", f)
	}
	found, _ := filepath.Glob(filepath.Join(dir, "*", "files", "readable.txt"))
	if len(found) != 1 {
		t.Fatalf("not in the copy: %v", found)
	}
	if got, _ := os.ReadFile(found[0]); string(got) != "no KeptBox needed" {
		t.Fatalf("copy: %q", got)
	}
}

func backupServer(t *testing.T) (*client, string, string, string) {
	t.Helper()
	one, two := t.TempDir(), t.TempDir()
	var cfg config.Config
	srv := newServerWith(t, func(c *config.Config) {
		c.BackupTargets = []config.BackupTarget{{Name: "first", Spec: one}, {Name: "second", Spec: two}}
		cfg = *c
	})
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	return c, c.setup(), one, cfg.FilesDir()
}

func TestTwoPlacesEachHaveTheirOwnBackup(t *testing.T) {
	c, root, _, _ := backupServer(t)
	c.tusUpload(root, "a.txt", "one")
	family := c.mkdir(root, "Family")
	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"first","passphrase":""}`), 204)
	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"second","passphrase":"a long passphrase"}`), 204)
	c.expect(c.do("PUT", "/api/v1/me/backup/folders", `{"target":"second","folders":["`+family.ID+`"]}`), 204)
	c.expect(c.do("POST", "/api/v1/me/backup/run", `{"target":"first"}`), 202)
	c.expect(c.do("POST", "/api/v1/me/backup/run", `{"target":"second"}`), 202)
	first, second := waitForBackup(t, c, "first"), waitForBackup(t, c, "second")
	if !first.Backup.Plain || second.Backup.Plain || len(first.Backup.Folders) != 0 || len(second.Backup.Folders) != 1 {
		t.Fatalf("%+v %+v", first.Backup, second.Backup)
	}
	c.expect(c.do("POST", "/api/v1/me/backup/off", `{"target":"first"}`), 204)
	var s backup.Status
	c.expect(c.do("GET", "/api/v1/me/backup", ""), 200).json(&s)
	if placeOf(s, "first").Backup != nil || placeOf(s, "second").Backup == nil {
		t.Fatalf("%+v", s)
	}
}

func waitForNote(t *testing.T, c *client, place string) string {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var s backup.Status
		c.expect(c.do("GET", "/api/v1/me/backup", ""), 200).json(&s)
		if p := placeOf(s, place); p.Progress == nil && p.Note != "" {
			return p.Note
		}
		if time.Now().After(deadline) {
			t.Fatal("no end")
		}
	}
}

func snapshotsOf(t *testing.T, c *client, body string) []backup.SnapshotInfo {
	t.Helper()
	var got struct{ Items []backup.SnapshotInfo }
	c.expect(c.do("POST", "/api/v1/me/backup/snapshots", body), 200).json(&got)
	return got.Items
}

// Bringing files back must never touch what is there: they arrive in a new folder.
func TestRestoreComesBackAsANewFolder(t *testing.T) {
	c, root, _, files := backupServer(t)
	c.tusUpload(root, "a.txt", "as it was")
	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"first","passphrase":"a long passphrase"}`), 204)
	c.expect(c.do("POST", "/api/v1/me/backup/run", `{"target":"first"}`), 202)
	waitForBackup(t, c, "first")
	items := snapshotsOf(t, c, `{"target":"first"}`)
	if len(items) != 1 || items[0].Time == 0 {
		t.Fatalf("%+v", items)
	}
	if err := os.WriteFile(filepath.Join(files, "alice", "a.txt"), []byte("changed since"), 0o640); err != nil {
		t.Fatal(err)
	}
	c.expect(c.do("POST", "/api/v1/me/backup/restore", `{"target":"first","snapshot":"`+items[0].Name+`"}`), 202)
	note := waitForNote(t, c, "first")
	if !strings.Contains(note, "Restored ") {
		t.Fatalf("%q", note)
	}
	found, _ := filepath.Glob(filepath.Join(files, "alice", "Restored *", "a.txt"))
	if len(found) != 1 {
		t.Fatalf("%v", found)
	}
	if got, _ := os.ReadFile(found[0]); string(got) != "as it was" {
		t.Fatalf("%q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(files, "alice", "a.txt")); string(got) != "changed since" {
		t.Fatalf("the file of now was touched: %q", got)
	}
}

func TestAPlainCopyComesBackToo(t *testing.T) {
	c, root, _, files := backupServer(t)
	c.tusUpload(root, "a.txt", "plain")
	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"first","passphrase":""}`), 204)
	c.expect(c.do("POST", "/api/v1/me/backup/run", `{"target":"first"}`), 202)
	waitForBackup(t, c, "first")
	items := snapshotsOf(t, c, `{"target":"first"}`)
	if len(items) != 1 {
		t.Fatalf("%+v", items)
	}
	c.expect(c.do("POST", "/api/v1/me/backup/restore", `{"target":"first","snapshot":"`+items[0].Name+`"}`), 202)
	waitForNote(t, c, "first")
	if found, _ := filepath.Glob(filepath.Join(files, "alice", "Restored *", "a.txt")); len(found) != 1 {
		t.Fatalf("%v", found)
	}
}

// One file the backup place spoilt: the others come back, and the person reads which one did not.
func TestARestoreSaysWhatIsMissing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	for _, passphrase := range []string{"", "a long passphrase"} {
		c, root, places, files := backupServer(t)
		for i := range 5 {
			c.tusUpload(root, fmt.Sprintf("f%d.txt", i), fmt.Sprintf("this is file number %d%s", i, strings.Repeat("!", i)))
		}
		c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"first","passphrase":"`+passphrase+`"}`), 204)
		c.expect(c.do("POST", "/api/v1/me/backup/run", `{"target":"first"}`), 202)
		waitForBackup(t, c, "first")
		spoilt := ""
		filepath.WalkDir(places, func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if fi, _ := d.Info(); filepath.Base(p) == "f1.txt" || strings.Contains(p, "/blobs/") && fi.Size() == backup.SealedSize(22) {
				spoilt = p
			}
			return nil
		})
		if spoilt == "" {
			t.Fatal("nothing to spoil")
		}
		if err := os.Chmod(spoilt, 0); err != nil {
			t.Fatal(err)
		}
		items := snapshotsOf(t, c, `{"target":"first"}`)
		c.expect(c.do("POST", "/api/v1/me/backup/restore", `{"target":"first","snapshot":"`+items[0].Name+`"}`), 202)
		note := waitForNote(t, c, "first")
		if !strings.Contains(note, "Brought back") || !strings.Contains(note, "not brought back: 1.") || !strings.Contains(note, "Not brought back.txt") {
			t.Errorf("%q", note)
		}
		found, _ := filepath.Glob(filepath.Join(files, "alice", "Restored *", "f*.txt"))
		if len(found) != 4 {
			t.Errorf("came back: %v", found)
		}
		lists, _ := filepath.Glob(filepath.Join(files, "alice", "Restored *", "Not brought back.txt"))
		if len(lists) != 1 {
			t.Fatalf("lists: %v", lists)
		}
		if b, _ := os.ReadFile(lists[0]); !strings.Contains(string(b), "\nf1.txt\n") {
			t.Errorf("the list says %q", b)
		}
	}
}

// What comes back is one more copy: it keeps to the person's limit as an upload does, and says why it did not come.
func TestARestoreKeepsToTheLimitOfTheAccount(t *testing.T) {
	for _, passphrase := range []string{"", "a long passphrase"} {
		admin, _, _, files := backupServer(t)
		u, bob, root := admin.addUser("bob", `,"quota_bytes":50000`)
		bob.tusUpload(root, "a.txt", strings.Repeat("a", 30_000))
		bob.expect(bob.do("PUT", "/api/v1/me/backup", `{"target":"first","passphrase":"`+passphrase+`"}`), 204)
		bob.expect(bob.do("POST", "/api/v1/me/backup/run", `{"target":"first"}`), 202)
		waitForBackup(t, bob, "first")
		restore := func() string {
			t.Helper()
			items := snapshotsOf(t, bob, `{"target":"first"}`)
			bob.expect(bob.do("POST", "/api/v1/me/backup/restore", `{"target":"first","snapshot":"`+items[0].Name+`"}`), 202)
			return waitForNote(t, bob, "first")
		}
		if note := restore(); !strings.Contains(note, "your storage quota") || strings.Contains(note, "backup place") {
			t.Errorf("%q", note)
		}
		if found, _ := filepath.Glob(filepath.Join(files, "bob", "Restored *")); len(found) != 0 {
			t.Errorf("made: %v", found)
		}
		admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+u.ID, `{"quota_bytes":70000}`), 200)
		if note := restore(); !strings.Contains(note, "Brought back") {
			t.Errorf("%q", note)
		}
		if found, _ := filepath.Glob(filepath.Join(files, "bob", "Restored *", "a.txt")); len(found) != 1 {
			t.Errorf("came back: %v", found)
		}
	}
}

// A new server, or a new disk: nothing but the place and the passphrase.
func TestABackupFromBeforeOpensWithItsPassphrase(t *testing.T) {
	c, root, _, files := backupServer(t)
	c.tusUpload(root, "a.txt", "from before")
	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"first","passphrase":"a long passphrase"}`), 204)
	c.expect(c.do("POST", "/api/v1/me/backup/run", `{"target":"first"}`), 202)
	waitForBackup(t, c, "first")
	c.expect(c.do("POST", "/api/v1/me/backup/off", `{"target":"first"}`), 204)

	c.expect(c.do("POST", "/api/v1/me/backup/snapshots", `{"target":"first"}`), 409)
	c.expect(c.do("POST", "/api/v1/me/backup/snapshots", `{"target":"first","passphrase":"not the passphrase"}`), 403)
	items := snapshotsOf(t, c, `{"target":"first","passphrase":"a long passphrase"}`)
	if len(items) != 1 {
		t.Fatalf("%+v", items)
	}
	c.expect(c.do("POST", "/api/v1/me/backup/restore", `{"target":"first","snapshot":"`+items[0].Name+`","passphrase":"a long passphrase"}`), 202)
	waitForNote(t, c, "first")
	if found, _ := filepath.Glob(filepath.Join(files, "alice", "Restored *", "a.txt")); len(found) != 1 {
		t.Fatalf("%v", found)
	}
}

func TestSomeoneElsesBackupStaysClosed(t *testing.T) {
	c, root, _, _ := backupServer(t)
	_, other, _ := c.addUser("other", "")
	c.tusUpload(root, "a.txt", "mine")
	c.expect(c.do("PUT", "/api/v1/me/backup", `{"target":"first","passphrase":"a long passphrase"}`), 204)
	c.expect(c.do("POST", "/api/v1/me/backup/run", `{"target":"first"}`), 202)
	waitForBackup(t, c, "first")
	other.expect(other.do("POST", "/api/v1/me/backup/snapshots", `{"target":"first"}`), 409)
	other.expect(other.do("POST", "/api/v1/me/backup/snapshots", `{"target":"first","passphrase":"guessing at it"}`), 403)
}

func TestGuessingAPassphraseIsLimited(t *testing.T) {
	c, _, _, _ := backupServer(t)
	limited := false
	for range 30 {
		r := c.do("POST", "/api/v1/me/backup/snapshots", `{"target":"first","passphrase":"guessing at it"}`)
		if r.StatusCode == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("no limit")
	}
}

func TestAFailedRunComesBackWithinTheHourAndAStoppedOneDoesNot(t *testing.T) {
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := migrate.Run(context.Background(), d, migrate.Embedded(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO users (id, username, email, display_name, password_hash, created_at, updated_at) VALUES ('u', 'u', 'u@example.com', 'U', 'x', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.Local) // the night's run was at 03:00 (K1040)
	ago := func(x time.Duration) int64 { return now.Add(-x).UnixMilli() }
	for _, row := range []struct {
		target string
		ran    int64
		last   any
	}{
		{"failed-long-ago", ago(2 * time.Hour), "the place is away"},
		{"failed-just-now", ago(10 * time.Minute), "the place is away"},
		{"stopped", ago(2 * time.Hour), backup.Stopped},
		{"stopped-yesterday", ago(25 * time.Hour), backup.Stopped},
		{"fine", ago(2 * time.Hour), nil},
		{"fine-last-night", ago(8*time.Hour + 30*time.Minute), nil},      // 03:30, after the night's hour
		{"fine-before-the-hour", ago(9*time.Hour + 30*time.Minute), nil}, // 02:30, before it: due
	} {
		if _, err := d.Exec(`INSERT INTO backup_jobs (user_id, target, repo, key, last_run_at, last_error) VALUES ('u', ?, 'plain:u', '', ?, ?)`, row.target, row.ran, row.last); err != nil {
			t.Fatal(err)
		}
	}
	m := &backup.Manager{DB: d, Specs: map[string]string{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }}
	m.StartDue(context.Background())
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var n int
		d.QueryRow(`SELECT count(*) FROM backup_jobs WHERE last_run_at = ?`, now.UnixMilli()).Scan(&n)
		if n == 3 {
			break
		}
	}
	rows, err := d.Query(`SELECT target FROM backup_jobs WHERE last_run_at = ? ORDER BY target`, now.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ran []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		ran = append(ran, n)
	}
	if strings.Join(ran, " ") != "failed-long-ago fine-before-the-hour stopped-yesterday" {
		t.Fatalf("%v", ran)
	}
}

func codeFor(t *testing.T, secret string, offset int64) string {
	t.Helper()
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(time.Now().Unix()/30+offset))
	m := hmac.New(sha1.New, raw)
	m.Write(msg[:])
	sum := m.Sum(nil)
	o := sum[19] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[o:o+4])&0x7fffffff)%1_000_000)
}

func enableTOTP(t *testing.T, c *client, password string) (string, []string) {
	t.Helper()
	var start struct {
		Secret string `json:"secret"`
		URI    string `json:"uri"`
	}
	c.expect(c.do("POST", "/api/v1/me/totp/start", fmt.Sprintf(`{"password":%q}`, password)), 200).json(&start)
	if !strings.HasPrefix(start.URI, "otpauth://totp/KeptBox:") {
		t.Fatalf("uri: %s", start.URI)
	}
	var done struct {
		Codes []string `json:"recovery_codes"`
	}
	c.expect(c.do("POST", "/api/v1/me/totp/confirm", fmt.Sprintf(`{"code":%q}`, codeFor(t, start.Secret, -1))), 200).json(&done)
	if len(done.Codes) != 10 {
		t.Fatalf("codes: %v", done.Codes)
	}
	return start.Secret, done.Codes
}

func signIn(c *client, body string) resp {
	return c.anon().do("POST", "/api/v1/auth/login", body)
}

func TestTwoFactorSignIn(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, c, _ := admin.addUser("member", "")
	pw := "another good password"
	cred := func(code string) string {
		return fmt.Sprintf(`{"login":"member","password":%q,"code":%q}`, pw, code)
	}

	// Nothing changes until it is turned on, and a wrong first code keeps it off.
	c.expect(c.do("POST", "/api/v1/me/totp/start", `{"password":"wrong password"}`), 403)
	var start struct {
		Secret string `json:"secret"`
	}
	c.expect(c.do("POST", "/api/v1/me/totp/start", fmt.Sprintf(`{"password":%q}`, pw)), 200).json(&start)
	c.expect(c.do("POST", "/api/v1/me/totp/confirm", `{"code":"000000"}`), 401)
	admin.expect(signIn(admin, cred("")), 200)

	secret, recovery := enableTOTP(t, c, pw)
	c.expect(c.do("POST", "/api/v1/me/totp/start", fmt.Sprintf(`{"password":%q}`, pw)), 409)

	// The password alone is not enough, and says what is missing.
	r := admin.expect(signIn(admin, cred("")), 401)
	if !strings.Contains(string(r.body), "totp_required") {
		t.Fatalf("%s", r.body)
	}
	admin.expect(signIn(admin, cred("123456")), 401)
	// A right code with a wrong password gives nothing away.
	admin.expect(signIn(admin, fmt.Sprintf(`{"login":"member","password":"wrong","code":%q}`, codeFor(t, secret, 0))), 401)

	good := codeFor(t, secret, 0)
	admin.expect(signIn(admin, cred(good)), 200)
	admin.expect(signIn(admin, cred(good)), 401)                   // used once, not again
	admin.expect(signIn(admin, cred(codeFor(t, secret, -1))), 401) // nor an older one

	c.expect(c.do("POST", "/api/v1/me/totp/disable", `{"password":"wrong password"}`), 403)
	c.expect(c.do("POST", "/api/v1/me/totp/disable", fmt.Sprintf(`{"password":%q}`, pw)), 401) // a code too
	c.expect(c.do("POST", "/api/v1/me/totp/disable", fmt.Sprintf(`{"password":%q,"code":%q}`, pw, recovery[0])), 204)
	admin.expect(signIn(admin, cred("")), 200)
}

// A recovery code works once, also typed differently, and for one account only.
func TestRecoveryCodes(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, c, _ := admin.addUser("member", "")
	admin.addUser("second", "")
	_, codes := enableTOTP(t, c, "another good password")
	cred := func(who, code string) string {
		return fmt.Sprintf(`{"login":%q,"password":"another good password","code":%q}`, who, code)
	}
	admin.expect(signIn(admin, cred("member", strings.ToUpper(strings.ReplaceAll(codes[0], "-", " ")))), 200)
	admin.expect(signIn(admin, cred("member", codes[0])), 401)
	admin.expect(signIn(admin, cred("member", codes[1])), 200)
}

// Six digits must not be guessed, from one address or from many.
func TestTwoFactorGuessingIsLimited(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, c, _ := admin.addUser("member", "")
	pw := "another good password"
	secret, _ := enableTOTP(t, c, pw)
	body := func(code string) string { return fmt.Sprintf(`{"login":"member","password":%q,"code":%q}`, pw, code) }
	limited := false
	for i := range 8 {
		r := signIn(admin, body(fmt.Sprintf("00000%d", i)))
		limited = limited || r.StatusCode == 429
	}
	if !limited {
		t.Fatal("no limit on guessing")
	}
	if r := signIn(admin, body(codeFor(t, secret, 1))); r.StatusCode != 429 {
		t.Fatalf("a right code during the limit: %d", r.StatusCode)
	}
}

// WebDAV keeps working: an app password is a random secret of its own.
func TestAppPasswordsNeedNoCode(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("laptop")
	enableTOTP(t, c, "correct horse battery")
	davClient{t: t, url: c.url, user: user, pass: secret}.expect(207, "PROPFIND", "/", "", "Depth", "0")
}

// The vault only in the app: a browser session gets no header to try passwords against, and can
// neither write one, seal a name, start the vault over, nor turn the setting off. The app can.
func TestVaultOnlyInTheApp(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	u, _ := url.Parse(c.url)
	var browserToken string
	for _, ck := range c.c.Jar.Cookies(u) {
		if ck.Name == "kept_session" {
			browserToken = ck.Value
		}
	}
	sessionOf := func(r resp) string {
		for _, v := range r.Header.Values("Set-Cookie") {
			if strings.HasPrefix(v, "kept_session=") {
				return strings.SplitN(strings.TrimPrefix(v, "kept_session="), ";", 2)[0]
			}
		}
		t.Fatalf("no session: %v", r.Header)
		return ""
	}
	app := c.anon()
	asApp := func(token, method, path, body string) resp {
		return app.do(method, path, body, "Authorization", "Bearer "+token, "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", "")
	}
	// The app's own sign-in: it names itself and sends nothing a browser sends.
	appToken := sessionOf(app.expect(app.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`, "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", ""), 200))

	c.expect(c.do("PUT", "/api/v1/me/vault/app-only", `{"on":true}`), 404) // no vault yet
	c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
	id := c.tusUpload(c.mkdir(root, "KeptBox Vault").ID, "x.kbv", "sealed")

	c.expect(c.do("PUT", "/api/v1/me/vault/app-only", `{"on":true}`), 204) // on: from anywhere
	var seen struct {
		Header  *string `json:"header"`
		AppOnly bool    `json:"app_only"`
	}
	c.expect(c.do("GET", "/api/v1/me/vault", ""), 200).json(&seen)
	if seen.Header != nil || !seen.AppOnly {
		t.Fatalf("a browser got %+v", seen)
	}
	c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"evil","revision":1}`), 403)
	c.expect(c.do("PUT", "/api/v1/me/vault/items/"+id, `{"meta":"sealed"}`), 403)
	c.expect(c.do("POST", "/api/v1/me/vault/delete", `{"password":"correct horse battery"}`), 403)
	c.expect(c.do("PUT", "/api/v1/me/vault/app-only", `{"on":false}`), 403)

	// A stolen browser cookie sent as the app's token is still a browser's session (review F1).
	seen.Header = nil
	app.expect(asApp(browserToken, "GET", "/api/v1/me/vault", ""), 200).json(&seen)
	if seen.Header != nil {
		t.Fatalf("a browser's cookie as a Bearer token got %+v", seen)
	}
	app.expect(asApp(browserToken, "PUT", "/api/v1/me/vault/app-only", `{"on":false}`), 403)
	app.expect(asApp(browserToken, "POST", "/api/v1/auth/app-confirm", `{"password":"correct horse battery"}`), 403)

	// Signed in through the server's page (the passkey way), the app is not the app's own yet: a
	// browser's session vouched for it. The account password, typed in the app, makes it so.
	linked := sessionOf(app.expect(app.do("POST", "/api/v1/auth/app-token", exchange(c.appCode(appSecret), appSecret), "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", ""), 200))
	seen.Header = nil
	app.expect(asApp(linked, "GET", "/api/v1/me/vault", ""), 200).json(&seen)
	if seen.Header != nil {
		t.Fatalf("a session got through a browser has the header: %+v", seen)
	}
	app.expect(asApp(linked, "POST", "/api/v1/auth/app-confirm", `{"password":"not it"}`), 403)
	// A page that has the token is still a page: browsers send where a request comes from.
	app.expect(app.do("POST", "/api/v1/auth/app-confirm", `{"password":"correct horse battery"}`, "Authorization", "Bearer "+linked, "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", "cross-site"), 403)
	app.expect(asApp(linked, "POST", "/api/v1/auth/app-confirm", `{"password":"correct horse battery"}`), 204)
	app.expect(asApp(linked, "GET", "/api/v1/me/vault", ""), 200).json(&seen)
	if seen.Header == nil {
		t.Fatal("confirmed, the app still has no header")
	}

	// The app: the header, writing, and turning it off.
	seen.Header = nil
	app.expect(asApp(appToken, "GET", "/api/v1/me/vault", ""), 200).json(&seen)
	if seen.Header == nil || *seen.Header != "one" {
		t.Fatalf("the app got %+v", seen)
	}
	app.expect(asApp(appToken, "PUT", "/api/v1/me/vault/items/"+id, `{"meta":"sealed"}`), 204)
	// The app's token sent as a cookie (as for a link's page) is not the app speaking.
	seen.Header = nil
	app.expect(app.do("GET", "/api/v1/me/vault", "", "Cookie", "kept_session="+appToken, "User-Agent", "KeptBox Android (test)"), 200).json(&seen)
	if seen.Header != nil {
		t.Fatalf("the app's session as a cookie got %+v", seen)
	}
	app.expect(asApp(appToken, "PUT", "/api/v1/me/vault/app-only", `{"on":false}`), 204)
	c.expect(c.do("GET", "/api/v1/me/vault", ""), 200).json(&seen)
	if seen.Header == nil {
		t.Fatal("off again, the browser has the header back")
	}
}

// Signing out in the app ends its session on the server, not only on the phone (review A1).
func TestAppSignOutEndsTheSession(t *testing.T) {
	c := newClient(t)
	c.setup()
	app := c.anon()
	r := app.expect(app.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`, "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", ""), 200)
	var token string
	for _, v := range r.Header.Values("Set-Cookie") {
		if strings.HasPrefix(v, "kept_session=") {
			token = strings.SplitN(strings.TrimPrefix(v, "kept_session="), ";", 2)[0]
		}
	}
	phone := c.anon() // no cookies: only the token, as the app sends it
	bearer := func(method, path string) resp {
		return phone.do(method, path, "", "Authorization", "Bearer "+token, "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", "")
	}
	app.expect(bearer("GET", "/api/v1/me"), 200)
	app.expect(bearer("POST", "/api/v1/auth/logout"), 204)
	app.expect(bearer("GET", "/api/v1/me"), 401)
	c.expect(c.do("GET", "/api/v1/me", ""), 200) // the browser's own session is another one
}

// Making a session the app's stands in for signing in there, so it asks what a sign-in asks: the
// second factor too, when it is on (review A2).
func TestAppConfirmAsksForTheSecondFactor(t *testing.T) {
	c := newClient(t)
	c.setup()
	secret, _ := enableTOTP(t, c, "correct horse battery")
	phone := c.anon()
	r := phone.expect(phone.do("POST", "/api/v1/auth/app-token", exchange(c.appCode(appSecret), appSecret), "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", ""), 200)
	var token string
	for _, v := range r.Header.Values("Set-Cookie") {
		if strings.HasPrefix(v, "kept_session=") {
			token = strings.SplitN(strings.TrimPrefix(v, "kept_session="), ";", 2)[0]
		}
	}
	fresh := c.anon()
	confirm := func(body string) resp {
		return fresh.do("POST", "/api/v1/auth/app-confirm", body, "Authorization", "Bearer "+token, "User-Agent", "KeptBox Android (test)", "Sec-Fetch-Site", "")
	}
	if r := confirm(`{"password":"correct horse battery"}`); r.StatusCode != 401 || !strings.Contains(string(r.body), "totp_required") {
		t.Fatalf("without the code: %d %s", r.StatusCode, r.body)
	}
	if r := confirm(`{"password":"correct horse battery","code":"000000"}`); r.StatusCode < 400 {
		t.Fatalf("a wrong code: %d", r.StatusCode)
	}
	fresh.expect(confirm(fmt.Sprintf(`{"password":"correct horse battery","code":%q}`, codeFor(t, secret, 0))), 204)
}

func TestAnUnexpectedStopIsShownToTheAdministratorUntilCleared(t *testing.T) {
	var dataDir string
	srv := newServerWith(t, func(c *config.Config) { dataDir = c.DataDir })
	jar, _ := cookiejar.New(nil)
	admin := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	admin.setup()
	file := api.CrashFile(config.Config{DataDir: dataDir})
	if err := os.WriteFile(file, []byte("panic: runtime error: index out of range\n\ngoroutine 7 [running]:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var ov struct {
		Crash   string `json:"crash"`
		CrashAt int64  `json:"crash_at"`
	}
	admin.expect(admin.do("GET", "/api/v1/admin/overview", ""), 200).json(&ov)
	if !strings.Contains(ov.Crash, "index out of range") || ov.CrashAt == 0 {
		t.Fatalf("%+v", ov)
	}
	admin.expect(admin.do("DELETE", "/api/v1/admin/crash", ""), 204)
	ov.Crash = ""
	admin.expect(admin.do("GET", "/api/v1/admin/overview", ""), 200).json(&ov)
	if ov.Crash != "" {
		t.Fatalf("still there: %q", ov.Crash)
	}
}
