package api_test

import (
	"database/sql"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
)

// late sends a request whose body comes only when the server has asked for it, which is after everything it asks at the beginning;
// before the first byte goes, meanwhile happens.
func (c *client) late(method, path, body string, meanwhile func(), headers ...string) resp {
	c.t.Helper()
	req, err := http.NewRequest(method, c.url+path, &lateBody{Reader: strings.NewReader(body), meanwhile: meanwhile})
	if err != nil {
		c.t.Fatal(err)
	}
	req.ContentLength = int64(len(body))
	req.Header.Set("Expect", "100-continue")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	h := http.Client{Jar: c.c.Jar, Transport: &http.Transport{ExpectContinueTimeout: time.Minute, DisableKeepAlives: true}}
	res, err := h.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{res, b}
}

type lateBody struct {
	io.Reader
	once      sync.Once
	meanwhile func()
}

func (b *lateBody) Read(p []byte) (int, error) {
	b.once.Do(b.meanwhile)
	return b.Reader.Read(p)
}

var tusBytes = []string{"Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"}

// begun is where an upload of size bytes that has begun goes on.
func (c *client) begun(size int, kv ...string) string {
	c.t.Helper()
	return c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(size), "Upload-Metadata", meta(kv...)), 201).Header.Get("Location")
}

// Signed out while what they asked for was still on its way, nobody gets it done.
func TestASessionThatEndsMeanwhileDoesNothingMore(t *testing.T) {
	const password = `{"password":"correct horse battery"}`
	for what, of := range map[string]func(root, f, same string) (method, path, body string){
		"a new password": func(_, _, _ string) (string, string, string) {
			return "POST", "/api/v1/me/password", `{"current_password":"correct horse battery","new_password":"what the thief wanted"}`
		},
		"two-factor begun":  func(_, _, _ string) (string, string, string) { return "POST", "/api/v1/me/totp/start", password },
		"two-factor off":    func(_, _, _ string) (string, string, string) { return "POST", "/api/v1/me/totp/disable", password },
		"the vault over":    func(_, _, _ string) (string, string, string) { return "POST", "/api/v1/me/vault/delete", password },
		"the locked folder": func(_, _, _ string) (string, string, string) { return "POST", "/api/v1/locked/open", password },
		"an app password": func(_, _, _ string) (string, string, string) {
			return "POST", "/api/v1/me/app-passwords", `{"name":"x","password":"correct horse battery"}`
		},
		"a folder": func(root, _, _ string) (string, string, string) {
			return "POST", "/api/v1/nodes/" + root + "/children", `{"kind":"dir","name":"by a thief"}`
		},
		"a new name": func(_, f, _ string) (string, string, string) {
			return "PATCH", "/api/v1/nodes/" + f, `{"name":"by a thief"}`
		},
		"many to the trash": func(_, f, _ string) (string, string, string) {
			return "POST", "/api/v1/nodes/trash", `{"items":[{"id":"` + f + `","rev":1}]}`
		},
		"copies cleaned up": func(_, f, same string) (string, string, string) {
			return "POST", "/api/v1/me/duplicates/clean", `{"groups":[{"keep":"` + same + `","remove":[{"id":"` + f + `","rev":1}]}]}`
		},
		"all copies cleaned up": func(_, _, _ string) (string, string, string) {
			return "POST", "/api/v1/me/duplicates/cleaning", `{"keep":[]}`
		},
		"a link": func(_, f, _ string) (string, string, string) {
			return "POST", "/api/v1/nodes/" + f + "/links", `{"allow_download":true}`
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := newClient(t)
			root := c.setup()
			method, path, body := of(root, c.tusUpload(root, "a.txt", "mine"), c.tusUpload(root, "a copy.txt", "mine"))
			r := c.secondDevice("alice", "correct horse battery").late(method, path, body, func() {
				c.expect(c.do("POST", "/api/v1/me/devices/sign-out-others", ""), 204)
			}, "If-Match", `"1"`)
			if r.StatusCode != 401 {
				t.Errorf("%d %s", r.StatusCode, r.body)
			}
			// Whoever signed them out is still there, with everything.
			got := string(c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", ""), 200).body)
			if strings.Contains(got, "thief") || !strings.Contains(got, `"a.txt"`) || !strings.Contains(got, `"a copy.txt"`) {
				t.Error("done all the same:", got)
			}
		})
	}
}

// Taken out of a shared folder, given less there, or with the folder taken out of it: what was on its way does not arrive.
func TestAMemberWhoseRightsGoMeanwhileDoesNothingMore(t *testing.T) {
	out := func(e *sharedEnv) {
		e.owner.expect(e.owner.do("DELETE", "/api/v1/nodes/"+e.folder.ID+"/members/"+e.memberID, ""), 204)
	}
	less := func(rights string) func(*sharedEnv) {
		return func(e *sharedEnv) {
			e.owner.expect(e.owner.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member",`+rights+`}`), 204)
		}
	}
	away := func(e *sharedEnv) {
		e.owner.expect(e.owner.do("PATCH", "/api/v1/nodes/"+e.sub.ID, `{"parent_id":"`+e.privateFolder.ID+`"}`, "If-Match", e.owner.rev(e.sub.ID)), 200)
	}
	upload := func(e *sharedEnv, kv ...string) (string, string, string) {
		return "PATCH", e.member.begun(9, append(kv, "parent_id", e.sub.ID)...), "sneaky in"
	}
	for what, one := range map[string]struct {
		ask       func(e *sharedEnv) (method, path, body string)
		meanwhile func(e *sharedEnv)
		status    int
	}{
		"an upload, put out":   {func(e *sharedEnv) (string, string, string) { return upload(e, "filename", "sneaky") }, out, 404},
		"an upload, less":      {func(e *sharedEnv) (string, string, string) { return upload(e, "filename", "sneaky") }, less(`"can_add":false,"can_change":true,"can_delete":true`), 403},
		"an upload, moved out": {func(e *sharedEnv) (string, string, string) { return upload(e, "filename", "sneaky") }, away, 404},
		"a replacement, less": {func(e *sharedEnv) (string, string, string) {
			return upload(e, "filename", "plan.txt", "on_conflict", "replace")
		}, less(`"can_add":true,"can_change":false,"can_delete":true`), 403},
		"a new name, put out": {func(e *sharedEnv) (string, string, string) {
			return "PATCH", "/api/v1/nodes/" + e.inside, `{"name":"sneaky"}`
		}, out, 404},
		"a new name, less": {func(e *sharedEnv) (string, string, string) {
			return "PATCH", "/api/v1/nodes/" + e.inside, `{"name":"sneaky"}`
		}, less(`"can_add":true,"can_change":false,"can_delete":true`), 403},
		"a folder, less": {func(e *sharedEnv) (string, string, string) {
			return "POST", "/api/v1/nodes/" + e.sub.ID + "/children", `{"kind":"dir","name":"sneaky"}`
		}, less(`"can_add":false,"can_change":true,"can_delete":true`), 403},
		"a zip, put out": {func(e *sharedEnv) (string, string, string) {
			return "POST", "/api/v1/nodes/" + e.sub.ID + "/compress", `{"name":"sneaky","ids":["` + e.inside + `"]}`
		}, out, 404},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			e := newShared(t)
			method, path, body := one.ask(e)
			headers := []string{"If-Match", `"1"`}
			if strings.HasPrefix(path, "/api/v1/uploads/") {
				headers = tusBytes
			}
			if r := e.member.late(method, path, body, func() { one.meanwhile(e) }, headers...); r.StatusCode != one.status {
				t.Errorf("%d %s", r.StatusCode, r.body)
			}
			if got := string(e.owner.expect(e.owner.do("GET", "/api/v1/nodes/"+e.sub.ID+"/children", ""), 200).body); strings.Contains(got, "sneaky") {
				t.Error("it is there:", got)
			}
			if got := string(e.owner.expect(e.owner.do("GET", "/api/v1/nodes/"+e.inside+"/content", ""), 200).body); got != "the plan" {
				t.Errorf("replaced by %q", got)
			}
		})
	}
	// What was not taken away goes on: no right to delete is needed for an upload.
	e := newShared(t)
	at := e.member.begun(4, "filename", "fine.txt", "parent_id", e.sub.ID)
	e.member.expect(e.member.late("PATCH", at, "fine", func() { less(`"can_add":true,"can_change":false,"can_delete":false`)(e) }, tusBytes...), 204)
}

// A picture for a file without one takes the right to add. One that came meanwhile is not replaced with it.
func TestAPictureThatCameFirstIsNotReplacedByAMemberWhoMayOnlyAdd(t *testing.T) {
	e := newShared(t)
	film := e.owner.tusUpload(e.sub.ID, "film.mp4", "a film")
	e.owner.expect(e.owner.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":true,"can_change":false,"can_delete":false}`), 204)
	first, second := jpegBytes(40, 30), jpegBytes(30, 40)
	put := "/api/v1/nodes/" + film + "/thumbnail?rev=1"
	r := e.member.late("PUT", put, second, func() { e.owner.expect(e.owner.do("PUT", put, first), 204) })
	if r.StatusCode != 403 {
		t.Errorf("%d %s", r.StatusCode, r.body)
	}
}

func TestALinkThatChangesMeanwhileGivesNothingMore(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	_, bob, bobs := c.addUser("bobby", "")
	folder := c.mkdir(root, "Shared")
	inside := c.tusUpload(folder.ID, "a.txt", "for whoever has the link")
	save := `{"ids":["` + inside + `"],"parent_id":"` + bobs + `"}`
	for what, one := range map[string]struct {
		change func(id string) resp
		status int
	}{
		"turned off":       {func(id string) resp { return c.do("DELETE", "/api/v1/links/"+id, "") }, 404},
		"no downloads":     {func(id string) resp { return c.do("PATCH", "/api/v1/links/"+id, `{"allow_download":false}`) }, 403},
		"another password": {func(id string) resp { return c.do("PATCH", "/api/v1/links/"+id, `{"password":"another"}`) }, 401},
	} {
		l := c.link(folder.ID, `{"allow_download":true,"allow_upload":true}`)
		if r := bob.late("POST", pub(l.Token, "/save"), save, func() { one.change(l.ID) }); r.StatusCode != one.status {
			t.Errorf("saving, %s: %d %s", what, r.StatusCode, r.body)
		}
	}
	if got := string(bob.expect(bob.do("GET", "/api/v1/nodes/"+bobs+"/children", ""), 200).body); strings.Contains(got, "a.txt") {
		t.Error("saved all the same:", got)
	}

	// An upload goes on without downloads, which it does not need, and not behind a password it was not told.
	guest := c.anon()
	for change, status := range map[string]int{`{"allow_download":false}`: 204, `{"password":"another"}`: 401} {
		l := c.link(folder.ID, `{"allow_download":true,"allow_upload":true}`)
		code, at := guest.linkUpload(l.Token, "from a guest.txt", 4)
		if code != 201 {
			t.Fatal(code)
		}
		r := guest.late("PATCH", at, "four", func() { c.expect(c.do("PATCH", "/api/v1/links/"+l.ID, change), 200) }, tusBytes...)
		if r.StatusCode != status {
			t.Errorf("sending, %s: %d %s", change, r.StatusCode, r.body)
		}
	}
}

func TestTheLockedFolderClosedMeanwhileStaysClosed(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "secretword.jpg", "picture")
	c.lockItems(id)
	for _, what := range []string{"restore", "purge"} {
		c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
		r := c.late("POST", "/api/v1/locked/"+what, `{"ids":["`+id+`"]}`, func() { c.expect(c.do("POST", "/api/v1/locked/close", ""), 204) })
		if r.StatusCode != 403 || !strings.Contains(string(r.body), `"locked"`) {
			t.Errorf("%s: %d %s", what, r.StatusCode, r.body)
		}
	}
	c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
	if got := c.lockedNames(); len(got) != 1 {
		t.Error("in it now:", got)
	}
}

// Whoever may not have a file any more does not get the rest of it either.
func TestADownloadEndsWithWhatAllowedIt(t *testing.T) {
	api.StillEvery(t, 20*time.Millisecond)
	const size = 48 << 20 // more than waits on its way between the two
	e := newShared(t)
	c := e.owner
	bytes := make([]byte, size)
	rand.NewChaCha8([32]byte{1}).Read(bytes) // that a zip cannot make small: else all of it is on its way before anything ends
	big := c.tusUpload(e.sub.ID, "big.bin", string(bytes))
	locked := c.tusUpload(e.privateFolder.ID, "locked.bin", string(bytes))
	c.lockItems(locked)
	c.expect(c.do("POST", "/api/v1/locked/open", goodPassword), 200)
	l := c.link(e.folder.ID, `{"allow_download":true}`)
	user, secret, app := c.appPassword("a program")
	other := c.secondDevice("alice", c.pw)
	nothing := func() {}

	for _, one := range []struct {
		what string
		who  *client
		path string
		ends func()
		cut  bool
	}{
		{"left alone", c.anon(), pub(l.Token, "/nodes/"+big+"/content"), nothing, false},
		{"a link's time over", c.anon(), pub(l.Token, "/nodes/"+big+"/content"), func() {
			c.expect(c.do("PATCH", "/api/v1/links/"+l.ID, fmt.Sprintf(`{"expires_at":%d}`, time.Now().Add(40*time.Millisecond).UnixMilli())), 200)
			time.Sleep(60 * time.Millisecond)
		}, false},
		{"a link's again", c.anon(), pub(l.Token, "/zip"), func() { c.expect(c.do("DELETE", "/api/v1/links/"+l.ID, ""), 204) }, true},
		{"locked", c, "/api/v1/locked/items/" + locked + "/content", func() { c.expect(c.do("POST", "/api/v1/locked/close", ""), 204) }, true},
		{"a program's", nil, "/dav/Team/Plans/big.bin", func() { c.expect(c.do("DELETE", "/api/v1/me/app-passwords/"+app, ""), 204) }, true},
		{"a member's", e.member, "/api/v1/nodes/" + big + "/content", func() {
			c.expect(c.do("DELETE", "/api/v1/nodes/"+e.folder.ID+"/members/"+e.memberID, ""), 204)
		}, true},
		{"another device's", other, "/api/v1/nodes/" + big + "/content", func() { c.expect(c.do("POST", "/api/v1/me/devices/sign-out-others", ""), 204) }, true},
	} {
		if one.what == "a link's again" {
			c.expect(c.do("PATCH", "/api/v1/links/"+l.ID, `{"expires_at":null}`), 200)
		}
		req, _ := http.NewRequest("GET", c.url+one.path, nil)
		h := c.anon().c
		if one.who != nil {
			h = one.who.c
		} else {
			req.SetBasicAuth(user, secret)
		}
		res, err := h.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 {
			t.Fatal(one.what, res.StatusCode)
		}
		if _, err := io.ReadFull(res.Body, make([]byte, 1024)); err != nil {
			t.Fatal(one.what, err)
		}
		one.ends()
		time.Sleep(100 * time.Millisecond) // whoever is slow to fetch it
		n, err := io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if cut := err != nil; cut != one.cut {
			t.Errorf("%s: %d bytes more, %v", one.what, n, err)
		}
	}
}

// Two changes of a link at the same moment, each right by itself, never leave one that allows nothing.
func TestTwoChangesOfALinkAtOnceLeaveItWhole(t *testing.T) {
	c := newClient(t)
	folder := c.mkdir(c.setup(), "Shared")
	for range 12 {
		l := c.link(folder.ID, `{"allow_download":true,"allow_upload":true}`)
		changes := []string{`{"allow_download":false}`, `{"allow_upload":false}`, `{"max_upload_bytes":500}`}
		atOnce(len(changes), func(i int) int { return c.do("PATCH", "/api/v1/links/"+l.ID, changes[i]).StatusCode })
		var now struct {
			AllowDownload  bool   `json:"allow_download"`
			AllowUpload    bool   `json:"allow_upload"`
			MaxUploadBytes *int64 `json:"max_upload_bytes"`
		}
		c.expect(c.do("PATCH", "/api/v1/links/"+l.ID, `{"name":"x"}`), 200).json(&now)
		if !now.AllowDownload && !now.AllowUpload || !now.AllowUpload && now.MaxUploadBytes != nil {
			t.Fatalf("%+v", now)
		}
	}
}

// A folder takes long to copy. Put out of it meanwhile, or with the link turned off, nobody gets the rest, nor keeps the first half.
func TestACopyEndsWithWhatAllowedIt(t *testing.T) {
	if dbtest.OnPostgres() {
		t.Skip("what happens meanwhile is a trigger of SQLite's; drive.TestACopyAsksAsItGoes is for both")
	}
	for what, one := range map[string]struct {
		copy      func(team, sub, token, mine string) (path, body string)
		into      bool   // into the shared folder, not out of it
		made      string // what the copy is called
		meanwhile string // as the copy's own folder is made
		status    int
		refused   string // where the answer names what was refused
	}{
		"put out": {func(team, _, _, mine string) (string, string) {
			return "/api/v1/nodes/" + team + "/copy", `{"parent_id":"` + mine + `"}`
		}, false, "Team", `DELETE FROM shared_folders`, 404, ""},
		"put out, of several": {func(team, _, _, mine string) (string, string) {
			return "/api/v1/nodes/copy", `{"parent_id":"` + mine + `","ids":["` + team + `"]}`
		}, false, "Team", `DELETE FROM shared_folders`, 200, "not_found"},
		"no right to add": {func(team, _, _, mine string) (string, string) {
			return "/api/v1/nodes/" + mine + "/copy", `{"parent_id":"` + team + `"}`
		}, true, "Mine", `UPDATE shared_folders SET can_add = 0`, 403, ""},
		"a link turned off": {func(_, sub, token, mine string) (string, string) {
			return pub(token, "/save"), `{"parent_id":"` + mine + `","ids":["` + sub + `"]}`
		}, false, "Plans", `UPDATE share_links SET revoked_at = 1`, 404, ""},
		"signed out, which ends none": {func(team, _, _, mine string) (string, string) {
			return "/api/v1/nodes/" + team + "/copy", `{"parent_id":"` + mine + `"}`
		}, false, "Team", `DELETE FROM sessions WHERE user_id = (SELECT id FROM users WHERE username = 'member')`, 201, ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var base *sql.DB
			srv, _ := newServerDeps(t, nil, func(deps *api.Deps) { base = deps.DB })
			jar, _ := cookiejar.New(nil)
			owner := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
			root := owner.setup()
			_, member, members := owner.addUser("member", "")
			team := owner.mkdir(root, "Team")
			sub := owner.mkdir(team.ID, "Plans")
			owner.tusUpload(sub.ID, "plan.txt", "the plan")
			owner.expect(owner.do("POST", "/api/v1/nodes/"+team.ID+"/members", `{"username":"member","can_add":true}`), 204)
			link := owner.link(team.ID, `{"allow_download":true}`)
			mine := member.mkdir(members, "Mine")
			member.tusUpload(mine.ID, "own.txt", "my own")

			in, by := mine.ID, member
			if one.into {
				in, by = team.ID, owner
			}
			if _, err := base.Exec(`CREATE TRIGGER meanwhile AFTER INSERT ON nodes WHEN NEW.parent_id = '` + in + `' BEGIN ` + one.meanwhile + `; END`); err != nil {
				t.Fatal(err)
			}
			path, body := one.copy(team.ID, sub.ID, link.Token, mine.ID)
			r := member.do("POST", path, body)
			if r.StatusCode != one.status || !strings.Contains(string(r.body), one.refused) {
				t.Errorf("%d %s", r.StatusCode, r.body)
			}
			if one.status == 201 {
				by = member.secondDevice("member", member.pw)
			}
			got := string(by.expect(by.do("GET", "/api/v1/nodes/"+in+"/children", ""), 200).body)
			if there := strings.Contains(got, `"name":"`+one.made+`"`); there != (one.status == 201) {
				t.Errorf("in it: %s", got)
			}
		})
	}
}
