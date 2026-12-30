package api_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

type sharedEnv struct {
	owner, member, stranger *client
	memberID                string
	folder, sub             node
	inside, private         string
	privateFolder           node
}

func newShared(t *testing.T) *sharedEnv {
	t.Helper()
	owner := newClient(t)
	root := owner.setup()
	u, member, _ := owner.addUser("member", "")
	_, stranger, _ := owner.addUser("stranger", "")
	e := &sharedEnv{owner: owner, member: member, stranger: stranger, memberID: u.ID}
	e.folder = owner.mkdir(root, "Team")
	e.sub = owner.mkdir(e.folder.ID, "Plans")
	e.inside = owner.tusUpload(e.sub.ID, "plan.txt", "the plan")
	e.privateFolder = owner.mkdir(root, "Private")
	e.private = owner.tusUpload(e.privateFolder.ID, "diary.txt", "secret diary")
	owner.expect(owner.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member"}`), 204)
	return e
}

func (c *client) rev(id string) string {
	c.t.Helper()
	var n node
	c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
	return fmt.Sprintf(`"%d"`, n.Rev)
}

// Everything inside works for a member, as for the owner.
func TestMemberWorksInsideTheFolder(t *testing.T) {
	e := newShared(t)
	m := e.member

	if got := string(m.expect(m.do("GET", "/api/v1/nodes/"+e.sub.ID+"/children", ""), 200).body); !strings.Contains(got, "plan.txt") {
		t.Fatalf("children: %s", got)
	}
	if got := string(m.expect(m.do("GET", "/api/v1/nodes/"+e.inside+"/content", ""), 200).body); got != "the plan" {
		t.Fatalf("content: %q", got)
	}
	// Its sum, for a phone that backs up into the folder and asks whether it is there already; not a stranger.
	if got := string(m.expect(m.do("GET", "/api/v1/nodes/"+e.inside+"/sha256", ""), 200).body); !strings.Contains(got, fmt.Sprintf("%x", sha256.Sum256([]byte("the plan")))) {
		t.Fatalf("sha256: %s", got)
	}
	e.stranger.expect(e.stranger.do("GET", "/api/v1/nodes/"+e.inside+"/sha256", ""), 404)
	// A new file, by the usual upload.
	added := m.tusUpload(e.sub.ID, "from-member.txt", "hello from the member")
	if got := string(e.owner.expect(e.owner.do("GET", "/api/v1/nodes/"+added+"/content", ""), 200).body); got != "hello from the member" {
		t.Fatalf("the owner reads: %q", got)
	}
	created := m.mkdir(e.folder.ID, "By member")
	m.expect(m.do("PATCH", "/api/v1/nodes/"+added, `{"name":"renamed.txt"}`, "If-Match", m.rev(added)), 200)
	m.expect(m.do("PATCH", "/api/v1/nodes/"+added, `{"parent_id":"`+created.ID+`"}`, "If-Match", m.rev(added)), 200)

	// The owner's file too: that is what shared means. It goes to the trash.
	m.expect(m.do("DELETE", "/api/v1/nodes/"+e.inside, "", "If-Match", m.rev(e.inside)), 204)
	if got := string(m.expect(m.do("GET", "/api/v1/nodes/"+e.folder.ID+"/trash", ""), 200).body); !strings.Contains(got, "plan.txt") {
		t.Fatalf("folder trash: %s", got)
	}
	// Anyone in it can bring it back; nobody but the owner deletes for good.
	m.expect(m.do("DELETE", "/api/v1/trash/"+e.inside, ""), 404)
	m.expect(m.do("POST", "/api/v1/trash/"+e.inside+"/restore", ""), 200)
	if got := string(e.owner.expect(e.owner.do("GET", "/api/v1/nodes/"+e.inside+"/content", ""), 200).body); got != "the plan" {
		t.Fatalf("restored: %q", got)
	}

	// The path stops at the shared folder.
	if got := string(m.expect(m.do("GET", "/api/v1/nodes/"+e.sub.ID+"/path", ""), 200).body); !strings.Contains(got, "Team") || strings.Count(got, `"id"`) != 2 {
		t.Fatalf("path: %s", got)
	}
	if got := string(m.expect(m.do("GET", "/api/v1/shared-with-me", ""), 200).body); !strings.Contains(got, `"folders":[{`) || !strings.Contains(got, "Team") {
		t.Fatalf("list: %s", got)
	}
}

// The folder itself stays the owner's.
func TestOnlyTheOwnerChangesTheFolderItself(t *testing.T) {
	e := newShared(t)
	m := e.member
	id := e.folder.ID
	m.expect(m.do("PATCH", "/api/v1/nodes/"+id, `{"name":"Mine"}`, "If-Match", m.rev(id)), 403)
	m.expect(m.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", m.rev(id)), 403)
	m.expect(m.do("POST", "/api/v1/nodes/"+id+"/members", `{"username":"stranger"}`), 404)
	m.expect(m.do("GET", "/api/v1/nodes/"+id+"/members", ""), 404)
	m.expect(m.do("DELETE", "/api/v1/nodes/"+id+"/members/"+e.memberID+"x", ""), 404)
	m.expect(m.do("POST", "/api/v1/nodes/"+id+"/links", `{"allow_download":true}`), 404)
	m.expect(m.do("POST", "/api/v1/nodes/"+e.sub.ID+"/links", `{"allow_download":true}`), 404)
	m.expect(m.do("POST", "/api/v1/nodes/"+e.sub.ID+"/shares", `{"username":"stranger"}`), 404)
	m.expect(m.do("POST", "/api/v1/nodes/"+e.sub.ID+"/rollback", `{"at":1}`), 404)
}

// Every way a request can name a second node must stay inside the folder.
func TestMemberCannotGetOutOfTheFolder(t *testing.T) {
	e := newShared(t)
	m, priv := e.member, e.private
	for _, path := range []string{"", "/content", "/sha256", "/thumbnail", "/text", "/archive", "/versions", "/path", "/trash"} {
		if r := m.do("GET", "/api/v1/nodes/"+priv+path, ""); r.StatusCode != 404 {
			t.Errorf("GET %s: %d", path, r.StatusCode)
		}
	}
	m.expect(m.do("GET", "/api/v1/nodes/"+e.privateFolder.ID+"/children", ""), 404)
	m.expect(m.do("POST", "/api/v1/nodes/"+e.privateFolder.ID+"/children", `{"name":"x","kind":"dir"}`), 404)

	// A move out of the folder, or of something in.
	if r := m.do("PATCH", "/api/v1/nodes/"+e.inside, `{"parent_id":"`+e.privateFolder.ID+`"}`, "If-Match", m.rev(e.inside)); r.StatusCode != 404 {
		t.Errorf("move out: %d", r.StatusCode)
	}
	if r := m.do("PATCH", "/api/v1/nodes/"+priv, `{"parent_id":"`+e.folder.ID+`"}`, "If-Match", `"1"`); r.StatusCode != 404 {
		t.Errorf("move in: %d", r.StatusCode)
	}
	// Another ID in the body or the query, next to one that is allowed.
	m.expect(m.do("POST", "/api/v1/nodes/"+e.folder.ID+"/compress", `{"name":"x.zip","ids":["`+e.inside+`","`+priv+`"]}`), 404)
	m.expect(m.do("GET", "/api/v1/zip?id="+e.inside+"&id="+priv, ""), 404)
	m.expect(m.do("GET", "/api/v1/zip?id="+priv+"&id="+e.inside, ""), 404)
	// Uploading elsewhere, and the owner's trash.
	if code, _ := m.startUpload(e.privateFolder.ID, "x.txt", 1); code != 404 {
		t.Errorf("upload: %d", code)
	}
	if got := string(m.expect(m.do("GET", "/api/v1/trash", ""), 200).body); strings.Contains(got, "diary") {
		t.Fatalf("trash: %s", got)
	}
	e.owner.expect(e.owner.do("DELETE", "/api/v1/nodes/"+priv, "", "If-Match", e.owner.rev(priv)), 204)
	m.expect(m.do("POST", "/api/v1/trash/"+priv+"/restore", ""), 404)
	m.expect(m.do("GET", "/api/v1/trash/"+priv+"/thumbnail", ""), 404)
	if got := string(m.expect(m.do("GET", "/api/v1/nodes/"+e.folder.ID+"/trash", ""), 200).body); strings.Contains(got, "diary") {
		t.Fatalf("folder trash shows the owner's: %s", got)
	}
}

func TestStrangerGetsNothing(t *testing.T) {
	e := newShared(t)
	s := e.stranger
	for _, id := range []string{e.folder.ID, e.sub.ID, e.inside} {
		s.expect(s.do("GET", "/api/v1/nodes/"+id, ""), 404)
		s.expect(s.do("GET", "/api/v1/nodes/"+id+"/trash", ""), 404)
	}
	s.expect(s.do("GET", "/api/v1/nodes/"+e.inside+"/content", ""), 404)
	s.expect(s.do("GET", "/api/v1/zip?id="+e.inside, ""), 404)
	if code, _ := s.startUpload(e.folder.ID, "x.txt", 1); code != 404 {
		t.Errorf("upload: %d", code)
	}
	// Someone else's upload in progress.
	r := e.member.expect(e.member.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "5", "Upload-Metadata", meta("filename", "busy.txt", "parent_id", e.folder.ID)), 201)
	loc := r.Header.Get("Location")
	s.expect(s.do("PATCH", loc, "hello", "Tus-Resumable", "1.0.0", "Upload-Offset", "0", "Content-Type", "application/offset+octet-stream"), 404)
	e.member.expect(e.member.do("PATCH", loc, "hello", "Tus-Resumable", "1.0.0", "Upload-Offset", "0", "Content-Type", "application/offset+octet-stream"), 204)
}

func TestMembershipEnds(t *testing.T) {
	check := func(t *testing.T, e *sharedEnv, want int) {
		t.Helper()
		e.member.expect(e.member.do("GET", "/api/v1/nodes/"+e.inside+"/content", ""), want)
	}
	t.Run("removed by the owner", func(t *testing.T) {
		e := newShared(t)
		check(t, e, 200)
		e.owner.expect(e.owner.do("DELETE", "/api/v1/nodes/"+e.folder.ID+"/members/"+e.memberID, ""), 204)
		check(t, e, 404)
	})
	t.Run("left by the member", func(t *testing.T) {
		e := newShared(t)
		e.member.expect(e.member.do("DELETE", "/api/v1/nodes/"+e.folder.ID+"/members/"+e.memberID, ""), 204)
		check(t, e, 404)
	})
	t.Run("the folder in the trash", func(t *testing.T) {
		e := newShared(t)
		e.owner.expect(e.owner.do("DELETE", "/api/v1/nodes/"+e.folder.ID, "", "If-Match", e.owner.rev(e.folder.ID)), 204)
		check(t, e, 404)
		if got := string(e.member.expect(e.member.do("GET", "/api/v1/shared-with-me", ""), 200).body); strings.Contains(got, "Team") {
			t.Fatalf("still listed: %s", got)
		}
	})
	t.Run("moved out of the folder by the owner", func(t *testing.T) {
		e := newShared(t)
		e.owner.expect(e.owner.do("PATCH", "/api/v1/nodes/"+e.inside, `{"parent_id":"`+e.privateFolder.ID+`"}`, "If-Match", e.owner.rev(e.inside)), 200)
		check(t, e, 404)
	})
}

func TestAddingMembersIsChecked(t *testing.T) {
	e := newShared(t)
	o := e.owner
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"nobody"}`), 404)
	o.expect(o.do("POST", "/api/v1/nodes/"+e.inside+"/members", `{"username":"stranger"}`), 400) // a file
	if got := string(o.expect(o.do("GET", "/api/v1/nodes/"+e.folder.ID+"/members", ""), 200).body); !strings.Contains(got, "member") || strings.Contains(got, "stranger") {
		t.Fatalf("members: %s", got)
	}
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member"}`), 204) // again: no harm

	// A member can leave, but not put someone else out.
	var list struct {
		Items []struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"items"`
	}
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"stranger"}`), 204)
	o.expect(o.do("GET", "/api/v1/nodes/"+e.folder.ID+"/members", ""), 200).json(&list)
	for _, m := range list.Items {
		if m.Username == "stranger" {
			e.member.expect(e.member.do("DELETE", "/api/v1/nodes/"+e.folder.ID+"/members/"+m.ID, ""), 404)
		}
	}
	e.stranger.expect(e.stranger.do("GET", "/api/v1/nodes/"+e.inside+"/content", ""), 200)
}

// Trimming a file's history is the owner's: a member can read it and restore from it, not wipe it.
func TestTrimVersionsIsTheOwners(t *testing.T) {
	e := newShared(t)
	o := e.owner
	replace := func(parent, name, content string) string {
		t.Helper()
		r := o.expect(o.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(len(content)),
			"Upload-Metadata", meta("filename", name, "parent_id", parent, "on_conflict", "replace")), 201)
		return o.expect(o.do("PATCH", r.Header.Get("Location"), content, "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204).Header.Get("Kept-Node-Id")
	}
	var id string
	for _, content := range []string{"one", "two", "three", "four", "five"} {
		id = replace(e.sub.ID, "daily.backup", content)
	}
	other := replace(e.sub.ID, "other.backup", "a")
	replace(e.sub.ID, "other.backup", "b")
	contents := func(file string) []string {
		t.Helper()
		var list struct{ Items []struct{ ID string } }
		o.expect(o.do("GET", "/api/v1/nodes/"+file+"/versions", ""), 200).json(&list)
		out := []string{}
		for _, v := range list.Items {
			out = append(out, string(o.expect(o.do("GET", "/api/v1/nodes/"+file+"/versions/"+v.ID+"/content", ""), 200).body))
		}
		return out
	}
	if got := contents(id); !slices.Equal(got, []string{"four", "three", "two", "one"}) {
		t.Fatalf("to start with: %q", got)
	}
	trim := "/api/v1/nodes/" + id + "/versions"
	// Saying nothing, or nonsense, wipes nothing.
	for _, q := range []string{"", "?keep=", "?keep=-1", "?keep=lots", "?keep=1.5"} {
		o.expect(o.do("DELETE", trim+q, ""), 400)
	}
	e.member.expect(e.member.do("DELETE", trim+"?keep=0", ""), 404)
	e.stranger.expect(e.stranger.do("DELETE", trim+"?keep=0", ""), 404)
	o.anon().expect(o.anon().do("DELETE", trim+"?keep=0", ""), 401)
	if got := contents(id); len(got) != 4 {
		t.Fatalf("after refusals: %q", got)
	}
	// More than there are is nothing to do; then the newest stay.
	var res struct{ Deleted int }
	o.expect(o.do("DELETE", trim+"?keep=9", ""), 200).json(&res)
	if res.Deleted != 0 {
		t.Fatalf("keep 9: %+v", res)
	}
	o.expect(o.do("DELETE", trim+"?keep=2", ""), 200).json(&res)
	if got := contents(id); res.Deleted != 2 || !slices.Equal(got, []string{"four", "three"}) {
		t.Fatalf("keep 2: %+v %q", res, got)
	}
	o.expect(o.do("DELETE", trim+"?keep=0", ""), 200).json(&res)
	if got := contents(id); res.Deleted != 2 || len(got) != 0 {
		t.Fatalf("keep 0: %+v %q", res, got)
	}
	// The file itself stays as it is, and so does the history of another.
	if got := string(o.expect(o.do("GET", "/api/v1/nodes/"+id+"/content", ""), 200).body); got != "five" {
		t.Fatalf("the file: %q", got)
	}
	if got := contents(other); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("another file: %q", got)
	}
	o.expect(o.do("DELETE", "/api/v1/nodes/"+e.folder.ID+"/versions?keep=0", ""), 400) // a folder has none
	o.expect(o.do("DELETE", "/api/v1/nodes/nothing/versions?keep=0", ""), 404)
}

// A heart is the person's own, also in a shared folder, and reaches nothing they cannot see.
func TestFavoritesArePersonal(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	put := func(c *client, id string, want int) {
		t.Helper()
		c.expect(c.do("PUT", "/api/v1/nodes/"+id+"/favorite", ""), want)
	}
	listed := func(c *client) []string {
		t.Helper()
		var list struct {
			Items []struct {
				Name     string
				Favorite bool
			}
		}
		c.expect(c.do("GET", "/api/v1/me/favorites", ""), 200).json(&list)
		out := []string{}
		for _, n := range list.Items {
			if !n.Favorite {
				t.Fatalf("not marked: %+v", n)
			}
			out = append(out, n.Name)
		}
		return out
	}
	// Someone else's, and things one cannot have a heart on.
	put(m, e.private, 404)
	put(e.stranger, e.inside, 404)
	put(o, "nothing", 404)
	var me struct {
		RootID string `json:"root_id"`
	}
	o.expect(o.do("GET", "/api/v1/me", ""), 200).json(&me)
	put(o, me.RootID, 400)
	o.anon().expect(o.anon().do("PUT", "/api/v1/nodes/"+e.inside+"/favorite", ""), 401)
	o.anon().expect(o.anon().do("GET", "/api/v1/me/favorites", ""), 401)
	vault := o.mkdir(me.RootID, "KeptBox Vault").ID
	sealed := o.tusUpload(vault, "a.kbv", "ciphertext")
	o.expect(o.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
	o.expect(o.do("PUT", "/api/v1/me/vault/items/"+sealed, `{"meta":"m"}`), 204)
	put(o, sealed, 400)
	put(o, vault, 400)

	// Each person's own, in the same folder.
	put(m, e.inside, 204)
	put(m, e.inside, 204) // twice is once
	if got := listed(m); !slices.Equal(got, []string{"plan.txt"}) {
		t.Fatalf("member: %q", got)
	}
	if got := listed(o); len(got) != 0 {
		t.Fatalf("the owner sees the member's: %q", got)
	}
	flag := func(c *client) bool {
		t.Helper()
		var n struct{ Favorite bool }
		c.expect(c.do("GET", "/api/v1/nodes/"+e.inside, ""), 200).json(&n)
		return n.Favorite
	}
	if !flag(m) || flag(o) {
		t.Fatalf("the mark: member %v owner %v", flag(m), flag(o))
	}
	var children struct{ Items []struct{ Favorite bool } }
	m.expect(m.do("GET", "/api/v1/nodes/"+e.sub.ID+"/children", ""), 200).json(&children)
	if len(children.Items) != 1 || !children.Items[0].Favorite {
		t.Fatalf("in the member's list: %+v", children.Items)
	}
	children.Items = nil // a field left out of the answer would otherwise keep its old value
	o.expect(o.do("GET", "/api/v1/nodes/"+e.sub.ID+"/children", ""), 200).json(&children)
	if children.Items[0].Favorite {
		t.Fatalf("in the owner's list: %+v", children.Items)
	}

	// The trash hides it, restoring brings it back with its heart.
	put(o, e.private, 204)
	o.expect(o.do("DELETE", "/api/v1/nodes/"+e.private, "", "If-Match", o.rev(e.private)), 204)
	if got := listed(o); len(got) != 0 {
		t.Fatalf("from the trash: %q", got)
	}
	o.expect(o.do("POST", "/api/v1/trash/"+e.private+"/restore", ""), 200)
	if got := listed(o); !slices.Equal(got, []string{"diary.txt"}) {
		t.Fatalf("restored: %q", got)
	}
	// Inside a folder in the trash too.
	o.expect(o.do("DELETE", "/api/v1/nodes/"+e.privateFolder.ID, "", "If-Match", o.rev(e.privateFolder.ID)), 204)
	if got := listed(o); len(got) != 0 {
		t.Fatalf("in a trashed folder: %q", got)
	}

	// Out of the shared folder, out of the list; and the heart can still be taken off.
	o.expect(o.do("DELETE", "/api/v1/nodes/"+e.folder.ID+"/members/"+e.memberID, ""), 204)
	if got := listed(m); len(got) != 0 {
		t.Fatalf("after leaving: %q", got)
	}
	m.expect(m.do("DELETE", "/api/v1/nodes/"+e.inside+"/favorite", ""), 204)
}

// Finding people: two letters, five names, nothing but the name, and not the whole list by trying.
func TestFindingPeopleByName(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	for _, name := range []string{"berk", "berna", "bertan", "berat", "bera", "berfin", "ber_x", "cem"} {
		admin.addUser(name, "")
	}
	gone, _, _ := admin.addUser("berkay", "")
	admin.expect(admin.do("PATCH", "/api/v1/admin/users/"+gone.ID, `{"disabled":true}`), 200)
	_, bob, _ := admin.addUser("bob", "")
	find := func(q string) []string {
		t.Helper()
		var list struct {
			Items []map[string]any
		}
		bob.expect(bob.do("GET", "/api/v1/users/search?q="+url.QueryEscape(q), ""), 200).json(&list)
		out := []string{}
		for _, u := range list.Items {
			if _, leaked := u["email"]; leaked || len(u) != 3 {
				t.Fatalf("says too much: %v", u)
			}
			out = append(out, u["username"].(string))
		}
		return out
	}
	for _, q := range []string{"", "b", " b ", strings.Repeat("ber", 20_000), strings.Repeat("%", 60_000)} { // a pasted page is nobody's name
		if got := find(q); len(got) != 0 {
			t.Fatalf("%q: %q", q, got)
		}
	}
	if got := find("ber"); len(got) != 5 {
		t.Fatalf("at most five: %q", got)
	}
	if got := find("cem"); !slices.Equal(got, []string{"cem"}) {
		t.Fatalf("cem: %q", got)
	}
	if got := find("BERN"); !slices.Equal(got, []string{"berna"}) {
		t.Fatalf("not case sensitive: %q", got)
	}
	if got := find("berkay"); len(got) != 0 {
		t.Fatalf("a disabled account: %q", got)
	}
	if got := find("bob"); len(got) != 0 {
		t.Fatalf("oneself: %q", got)
	}
	for _, q := range []string{"%%", "__", "b%", "b_b", "ber_"} {
		got := find(q)
		if q == "ber_" {
			if !slices.Equal(got, []string{"ber_x"}) {
				t.Fatalf("an underscore is an underscore: %q", got)
			}
		} else if len(got) != 0 {
			t.Fatalf("a wildcard: %q gives %q", q, got)
		}
	}
	if got := find("erna"); len(got) != 0 {
		t.Fatalf("only the start of a name: %q", got)
	}
	admin.anon().expect(admin.anon().do("GET", "/api/v1/users/search?q=ber", ""), 401)
	// Not the whole list by trying every pair of letters.
	limited := false
	for i := 0; i < 120 && !limited; i++ {
		limited = bob.do("GET", "/api/v1/users/search?q=zz", "").StatusCode == 429
	}
	if !limited {
		t.Fatal("no limit on searches")
	}
}

// A big library comes in pages, each file once, and nothing is cut off at a thousand.
func TestBrowsingInPages(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	for i := range 7 {
		c.tusUpload(root, fmt.Sprintf("p%d.txt", i), strings.Repeat("x", 10+i))
	}
	c.tusUpload(root, "other.zip", "not a document")
	seen := []string{}
	type page struct {
		Items []struct{ Name string }
		More  bool
	}
	for offset := 0; ; offset += 3 {
		var p page
		c.expect(c.do("GET", fmt.Sprintf("/api/v1/files?type=documents&sort=size&limit=3&offset=%d", offset), ""), 200).json(&p)
		for _, n := range p.Items {
			seen = append(seen, n.Name)
		}
		if !p.More {
			break
		}
		if len(p.Items) != 3 {
			t.Fatalf("a short page with more to come: %+v", p)
		}
	}
	if !slices.Equal(seen, []string{"p6.txt", "p5.txt", "p4.txt", "p3.txt", "p2.txt", "p1.txt", "p0.txt"}) {
		t.Fatalf("pages: %q", seen)
	}
	var past page
	c.expect(c.do("GET", "/api/v1/files?type=documents&limit=3&offset=70", ""), 200).json(&past)
	if len(past.Items) != 0 || past.More {
		t.Fatalf("past the end: %+v", past)
	}
	// Exactly a full last page says there is no more.
	var full page
	c.expect(c.do("GET", "/api/v1/files?type=documents&limit=7", ""), 200).json(&full)
	if len(full.Items) != 7 || full.More {
		t.Fatalf("exactly full: %d %v", len(full.Items), full.More)
	}
	for _, q := range []string{"limit=-1", "limit=1001", "limit=x", "offset=-1", "offset=x"} {
		c.expect(c.do("GET", "/api/v1/files?"+q, ""), 400)
	}
	// Without asking, as older apps do: the first thousand, as before.
	var old page
	c.expect(c.do("GET", "/api/v1/files", ""), 200).json(&old)
	if len(old.Items) != 8 {
		t.Fatalf("no paging asked: %d", len(old.Items))
	}
}

// A member who adds only: new files and folders, never a change or a delete of what is there (K603).
func TestMemberWhoAddsOnly(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_change":false}`), 204)
	if got := string(o.expect(o.do("GET", "/api/v1/nodes/"+e.folder.ID+"/members", ""), 200).body); !strings.Contains(got, `"can_change":false`) {
		t.Fatalf("members: %s", got)
	}
	// Adding works: a file, a folder, a file of a name that is there (kept beside it).
	added := m.tusUpload(e.sub.ID, "from-member.txt", "hello")
	m.mkdir(e.folder.ID, "By member")
	m.tusUpload(e.sub.ID, "plan.txt", "another plan")
	if got := string(o.expect(o.do("GET", "/api/v1/nodes/"+e.inside+"/content", ""), 200).body); got != "the plan" {
		t.Fatalf("the owner's file changed: %q", got)
	}
	// Nothing that is there changes or goes, the member's own additions included.
	for _, id := range []string{e.inside, added} {
		m.expect(m.do("PATCH", "/api/v1/nodes/"+id, `{"name":"renamed.txt"}`, "If-Match", m.rev(id)), 403)
		m.expect(m.do("PATCH", "/api/v1/nodes/"+id, `{"parent_id":"`+e.folder.ID+`"}`, "If-Match", m.rev(id)), 403)
		m.expect(m.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", m.rev(id)), 403)
	}
	// Writing over a file by uploading under its name with "replace" is a change.
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	r := m.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "3", "Upload-Metadata", "filename "+b64("plan.txt")+",parent_id "+b64(e.sub.ID)+",on_conflict "+b64("replace"))
	if r.StatusCode != 403 {
		t.Fatalf("replace: %d %s", r.StatusCode, r.body)
	}
	// An older version brought back is a change too.
	o.tusUploadReplace(e.sub.ID, "plan.txt", "the plan, second")
	var versions struct{ Items []struct{ ID string } }
	m.expect(m.do("GET", "/api/v1/nodes/"+e.inside+"/versions", ""), 200).json(&versions)
	if len(versions.Items) == 0 {
		t.Fatal("no older version to try")
	}
	m.expect(m.do("POST", "/api/v1/nodes/"+e.inside+"/versions/"+versions.Items[0].ID+"/restore", ""), 403)
	// The trash: what the owner deleted stays deleted for an adder.
	o.expect(o.do("DELETE", "/api/v1/nodes/"+e.inside, "", "If-Match", o.rev(e.inside)), 204)
	m.expect(m.do("POST", "/api/v1/trash/"+e.inside+"/restore", ""), 403)

	// Made able to change again: the same call with can_change.
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_change":true}`), 204)
	m.expect(m.do("PATCH", "/api/v1/nodes/"+added, `{"name":"renamed.txt"}`, "If-Match", m.rev(added)), 200)
}

// Keeping a shared folder among one's own files is the member's choice, for themselves (K603).
func TestSharedFolderInMyFiles(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	if got := string(m.expect(m.do("GET", "/api/v1/shared-with-me", ""), 200).body); !strings.Contains(got, `"in_my_files":false`) || !strings.Contains(got, `"can_change":true`) {
		t.Fatalf("before: %s", got)
	}
	m.expect(m.do("PUT", "/api/v1/shared/"+e.folder.ID+"/in-my-files", `{"on":true}`), 204)
	if got := string(m.expect(m.do("GET", "/api/v1/shared-with-me", ""), 200).body); !strings.Contains(got, `"in_my_files":true`) {
		t.Fatalf("after: %s", got)
	}
	// Not the owner's to set for the member, nor a stranger's; nor a folder one is not in.
	o.expect(o.do("PUT", "/api/v1/shared/"+e.folder.ID+"/in-my-files", `{"on":false}`), 404)
	e.stranger.expect(e.stranger.do("PUT", "/api/v1/shared/"+e.folder.ID+"/in-my-files", `{"on":true}`), 404)
	m.expect(m.do("PUT", "/api/v1/shared/"+e.privateFolder.ID+"/in-my-files", `{"on":true}`), 404)
	// A change of role keeps the member's choice; leaving ends it, and coming back starts without it.
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_change":false}`), 204)
	if got := string(m.expect(m.do("GET", "/api/v1/shared-with-me", ""), 200).body); !strings.Contains(got, `"in_my_files":true`) {
		t.Fatalf("after the role changed: %s", got)
	}
	m.expect(m.do("DELETE", "/api/v1/nodes/"+e.folder.ID+"/members/"+e.memberID, ""), 204)
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member"}`), 204)
	if got := string(m.expect(m.do("GET", "/api/v1/shared-with-me", ""), 200).body); !strings.Contains(got, `"in_my_files":false`) {
		t.Fatalf("back again: %s", got)
	}
}

// tusUploadReplace uploads over a file of that name, keeping the old content as a version.
func (c *client) tusUploadReplace(parent, name, content string) string {
	c.t.Helper()
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	r := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(len(content)),
		"Upload-Metadata", "filename "+b64(name)+",parent_id "+b64(parent)+",on_conflict "+b64("replace")), 201)
	return c.expect(c.do("PATCH", r.Header.Get("Location"), content, "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204).Header.Get("Kept-Node-Id")
}

// A member who only adds may give a picture to a video that has none, not replace one (review S1).
func TestAdderDoesNotReplacePreviews(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_change":false}`), 204)
	clip := o.tusUpload(e.sub.ID, "clip.mp4", "not really a video")
	url := "/api/v1/nodes/" + clip + "/thumbnail?rev=" + strings.Trim(o.rev(clip), `"`)
	m.expect(m.do("PUT", url, jpegBytes(50, 50)), 204) // none yet: the member's picture is the first
	m.expect(m.do("PUT", url, jpegBytes(60, 60)), 403) // there is one now: only who may change replaces it
	o.expect(o.do("PUT", url, jpegBytes(60, 60)), 204)
}

// Two shares of nested folders to one person: the most permissive counts, always the same (review S2).
func TestNestedSharesTakeTheWiderRole(t *testing.T) {
	e := newShared(t) // Team, as one who may change
	o, m := e.owner, e.member
	o.expect(o.do("POST", "/api/v1/nodes/"+e.sub.ID+"/members", `{"username":"member","can_change":false}`), 204)
	for range 5 {
		m.expect(m.do("PATCH", "/api/v1/nodes/"+e.inside, `{"name":"plan.txt"}`, "If-Match", m.rev(e.inside)), 200)
	}
	// The other way round: the outer one adds only, the inner one may change.
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_change":false}`), 204)
	o.expect(o.do("POST", "/api/v1/nodes/"+e.sub.ID+"/members", `{"username":"member","can_change":true}`), 204)
	for range 5 {
		m.expect(m.do("PATCH", "/api/v1/nodes/"+e.inside, `{"name":"plan.txt"}`, "If-Match", m.rev(e.inside)), 200)
	}
	outside := o.tusUpload(e.folder.ID, "top.txt", "top")
	m.expect(m.do("PATCH", "/api/v1/nodes/"+outside, `{"name":"x.txt"}`, "If-Match", m.rev(outside)), 403) // only the outer share covers it
}

// An upload in progress in a shared folder is its starter's: nobody else in the folder can write into
// it or cancel it, the owner's own included; nor can anyone touch a stranger's through a link (review S3).
func TestUploadsInProgressStayWithWhoStartedThem(t *testing.T) {
	e := newShared(t)
	o, m, other := e.owner, e.member, e.stranger
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"stranger"}`), 204) // a second member
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	start := func(c *client, name string) string {
		r := c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "4", "Upload-Metadata", "filename "+b64(name)+",parent_id "+b64(e.sub.ID)), 201)
		return r.Header.Get("Location")
	}
	write := func(c *client, at string) resp {
		return c.do("PATCH", at, "abcd", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0")
	}
	mine := start(m, "mine.txt")
	owners := start(o, "owners.txt")
	for _, at := range []string{mine, owners} {
		for _, c := range []*client{other} {
			c.expect(c.do("HEAD", at, "", "Tus-Resumable", "1.0.0"), 404)
			c.expect(write(c, at), 404)
			c.expect(c.do("DELETE", at, "", "Tus-Resumable", "1.0.0"), 404)
		}
	}
	m.expect(m.do("HEAD", owners, "", "Tus-Resumable", "1.0.0"), 404) // the owner's: not the member's either
	m.expect(write(m, mine), 204)                                     // the member's own goes on
	o.expect(write(o, owners), 204)
}

// What a member may do, one right at a time (K712): looking always; adding, editing and deleting each
// on its own, checked on every request.
func TestMemberRightsOneByOne(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	set := func(rights string) {
		t.Helper()
		o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member",`+rights+`}`), 204)
	}
	mkdir := func(name string) int {
		return m.do("POST", "/api/v1/nodes/"+e.sub.ID+"/children", `{"name":"`+name+`","kind":"dir"}`).StatusCode
	}
	rename := func(to string) int {
		return m.do("PATCH", "/api/v1/nodes/"+e.inside, `{"name":"`+to+`"}`, "If-Match", m.rev(e.inside)).StatusCode
	}

	// Looking only.
	set(`"can_add":false,"can_change":false,"can_delete":false`)
	m.expect(m.do("GET", "/api/v1/nodes/"+e.inside+"/content", ""), 200)
	if got := mkdir("A"); got != 403 {
		t.Fatalf("a folder, looking only: %d", got)
	}
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	if r := m.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "1", "Upload-Metadata", "filename "+b64("x.txt")+",parent_id "+b64(e.sub.ID)); r.StatusCode != 403 {
		t.Fatalf("an upload, looking only: %d", r.StatusCode)
	}
	if got := rename("x.txt"); got != 403 {
		t.Fatalf("a rename, looking only: %d", got)
	}

	// Editing only: rename yes, add and delete no.
	set(`"can_add":false,"can_change":true,"can_delete":false`)
	if got := rename("edited.txt"); got != 200 {
		t.Fatalf("a rename with the right to edit: %d", got)
	}
	m.expect(m.do("DELETE", "/api/v1/nodes/"+e.inside, "", "If-Match", m.rev(e.inside)), 403)
	if got := mkdir("B"); got != 403 {
		t.Fatalf("a folder with the right to edit only: %d", got)
	}

	// Deleting only: to the trash and back, but no rename.
	set(`"can_add":false,"can_change":false,"can_delete":true`)
	if got := rename("again.txt"); got != 403 {
		t.Fatalf("a rename with the right to delete only: %d", got)
	}
	m.expect(m.do("DELETE", "/api/v1/nodes/"+e.inside, "", "If-Match", m.rev(e.inside)), 204)
	m.expect(m.do("POST", "/api/v1/trash/"+e.inside+"/restore", ""), 200)

	// Adding only: a folder yes.
	set(`"can_add":true,"can_change":false,"can_delete":false`)
	if got := mkdir("C"); got != 201 {
		t.Fatalf("a folder with the right to add: %d", got)
	}
	var list struct {
		Items []struct {
			Username  string `json:"username"`
			CanAdd    bool   `json:"can_add"`
			CanChange bool   `json:"can_change"`
			CanDelete bool   `json:"can_delete"`
		}
	}
	o.expect(o.do("GET", "/api/v1/nodes/"+e.folder.ID+"/members", ""), 200).json(&list)
	if len(list.Items) != 1 || !list.Items[0].CanAdd || list.Items[0].CanChange || list.Items[0].CanDelete {
		t.Fatalf("the owner sees: %+v", list.Items)
	}

	// An older client that sends only can_change=false meant "adds only": it still does.
	set(`"can_change":false`)
	o.expect(o.do("GET", "/api/v1/nodes/"+e.folder.ID+"/members", ""), 200).json(&list)
	if !list.Items[0].CanAdd || list.Items[0].CanChange || list.Items[0].CanDelete {
		t.Fatalf("can_change false alone: %+v", list.Items)
	}
}

// Copying out of a shared folder into one's own files, and into it with the right to add (K713). A
// stranger copies nothing of it, and nothing lands outside what the person may reach.
func TestCopyAcrossASharedFolder(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	var me struct {
		RootID string `json:"root_id"`
	}
	m.expect(m.do("GET", "/api/v1/me", ""), 200).json(&me)
	set := func(rights string) {
		o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member",`+rights+`}`), 204)
	}
	set(`"can_add":false,"can_change":false,"can_delete":false`) // looking only: still copies out
	var got node
	m.expect(m.do("POST", "/api/v1/nodes/"+e.inside+"/copy", `{"parent_id":"`+me.RootID+`"}`), 201).json(&got)
	if got.Name != "plan.txt" {
		t.Fatalf("copied: %+v", got)
	}
	if body := string(m.expect(m.do("GET", "/api/v1/nodes/"+got.ID+"/content", ""), 200).body); body != "the plan" {
		t.Fatalf("content: %q", body)
	}
	m.expect(m.do("POST", "/api/v1/nodes/"+e.sub.ID+"/copy", `{"parent_id":"`+me.RootID+`"}`), 201) // a folder, with what is in it

	own := m.tusUpload(me.RootID, "mine.txt", "mine")
	m.expect(m.do("POST", "/api/v1/nodes/"+own+"/copy", `{"parent_id":"`+e.sub.ID+`"}`), 403) // no right to add
	set(`"can_add":true,"can_change":false,"can_delete":false`)
	m.expect(m.do("POST", "/api/v1/nodes/"+own+"/copy", `{"parent_id":"`+e.sub.ID+`"}`), 201)
	if body := string(o.expect(o.do("GET", "/api/v1/nodes/"+e.sub.ID+"/children", ""), 200).body); !strings.Contains(body, "mine.txt") {
		t.Fatalf("the owner does not see it: %s", body)
	}

	// Nothing of anyone else's.
	e.stranger.expect(e.stranger.do("POST", "/api/v1/nodes/"+e.inside+"/copy", `{"parent_id":"`+me.RootID+`"}`), 404)
	m.expect(m.do("POST", "/api/v1/nodes/"+e.private+"/copy", `{"parent_id":"`+me.RootID+`"}`), 404)
	m.expect(m.do("POST", "/api/v1/nodes/"+own+"/copy", `{"parent_id":"`+e.privateFolder.ID+`"}`), 404)
}

// Any word of a display name finds a person, and more than five come a page at a time, never past
// fifty (K714).
func TestFindingPeopleByAnyWordAndPage(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	admin.addUser("aylin", `,"display_name":"Aylin Kaya"`)
	for i := range 12 {
		admin.addUser(fmt.Sprintf("deniz%02d", i), "")
	}
	_, bob, _ := admin.addUser("bob", "")
	type page struct {
		Items []struct{ Username string }
		More  bool
	}
	find := func(q string, offset int) page {
		t.Helper()
		var p page
		bob.expect(bob.do("GET", fmt.Sprintf("/api/v1/users/search?q=%s&offset=%d", url.QueryEscape(q), offset), ""), 200).json(&p)
		return p
	}
	if got := find("kay", 0); len(got.Items) != 1 || got.Items[0].Username != "aylin" {
		t.Fatalf("the second word of a name: %+v", got)
	}
	if got := find("ylin", 0); len(got.Items) != 0 {
		t.Fatalf("only the start of a word: %+v", got)
	}
	seen := map[string]bool{}
	offset := 0
	for {
		p := find("deniz", offset)
		for _, u := range p.Items {
			if seen[u.Username] {
				t.Fatalf("%s twice", u.Username)
			}
			seen[u.Username] = true
		}
		if !p.More {
			break
		}
		offset += len(p.Items)
	}
	if len(seen) != 12 {
		t.Fatalf("all twelve, a page at a time: %d", len(seen))
	}
	if got := find("deniz", 9999); got.More {
		t.Fatalf("nothing past the fiftieth: %+v", got)
	}
}

// What I share with people, in one place (K715): my folders with who is in them and what each may do,
// and the files shared with one account. Nobody else's, and not what is in the trash.
func TestSharedByMe(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	shareWith(o, e.private, "member", 201)
	o.link(e.sub.ID, `{"allow_download":true}`) // a link anyone may use: not under People
	var got struct {
		Folders []struct {
			Node    struct{ ID string }
			Members []struct {
				Username  string `json:"username"`
				CanDelete bool   `json:"can_delete"`
			}
		}
		Items []struct {
			Recipient *string `json:"recipient"`
			Node      *struct{ ID string }
		}
	}
	o.expect(o.do("GET", "/api/v1/shared-by-me", ""), 200).json(&got)
	if len(got.Folders) != 1 || got.Folders[0].Node.ID != e.folder.ID || len(got.Folders[0].Members) != 1 || got.Folders[0].Members[0].Username != "member" {
		t.Fatalf("folders: %+v", got.Folders)
	}
	if len(got.Items) != 1 || got.Items[0].Recipient == nil || *got.Items[0].Recipient != "member" || got.Items[0].Node == nil || got.Items[0].Node.ID != e.private {
		t.Fatalf("items: %+v", got.Items)
	}
	var theirs struct{ Folders, Items []any }
	m.expect(m.do("GET", "/api/v1/shared-by-me", ""), 200).json(&theirs)
	if len(theirs.Folders) != 0 || len(theirs.Items) != 0 {
		t.Fatalf("the member shares nothing: %+v", theirs)
	}
	o.expect(o.do("DELETE", "/api/v1/nodes/"+e.folder.ID, "", "If-Match", o.rev(e.folder.ID)), 204)
	o.expect(o.do("GET", "/api/v1/shared-by-me", ""), 200).json(&got)
	if len(got.Folders) != 0 {
		t.Fatalf("a folder in the trash: %+v", got.Folders)
	}
}

// A shared folder's photos show in a member's Photos only when they chose so, and stop with leaving
// (K718).
func TestSharedPhotosInPhotos(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	photo := o.tusUpload(e.sub.ID, "beach.jpg", jpegBytes(40, 30))
	inPhotos := func() bool {
		t.Helper()
		var list struct{ Items []node }
		m.expect(m.do("GET", "/api/v1/files?type=images", ""), 200).json(&list)
		for _, n := range list.Items {
			if n.ID == photo {
				return true
			}
		}
		return false
	}
	if inPhotos() {
		t.Fatal("before the member chose it")
	}
	m.expect(m.do("PUT", "/api/v1/shared/"+e.folder.ID+"/in-photos", `{"on":true}`), 204)
	if !inPhotos() {
		t.Fatal("after the member chose it")
	}
	if r := m.do("GET", "/api/v1/nodes/"+photo+"/thumbnail", ""); r.StatusCode == 403 || r.StatusCode == 404 {
		t.Fatalf("its picture through the share: %d", r.StatusCode)
	}
	var list struct{ Items []node }
	o.expect(o.do("GET", "/api/v1/files?type=images", ""), 200).json(&list)
	if len(list.Items) != 1 {
		t.Fatalf("the owner sees it once, as before: %d", len(list.Items))
	}
	o.expect(o.do("PUT", "/api/v1/shared/"+e.folder.ID+"/in-photos", `{"on":true}`), 404) // not the owner's to set
	m.expect(m.do("DELETE", "/api/v1/nodes/"+e.folder.ID+"/members/"+e.memberID, ""), 204)
	if inPhotos() {
		t.Fatal("after leaving")
	}
}

// A folder shared with me shows its size, as one's own folders do (K1602: it said 0 B).
func TestAFolderSharedWithMeHasItsSize(t *testing.T) {
	e := newShared(t)
	var out struct {
		Folders []struct {
			Node struct {
				Name string `json:"name"`
				Size int64  `json:"size"`
			} `json:"node"`
		} `json:"folders"`
	}
	e.member.expect(e.member.do("GET", "/api/v1/shared-with-me", ""), 200).json(&out)
	if len(out.Folders) != 1 || out.Folders[0].Node.Size != int64(len("the plan")) {
		t.Fatalf("the size of what is in it: %+v", out.Folders)
	}
}

// K1770: many to the trash in one request. A member's in a shared folder go as the owner's where they may
// delete, and are refused, each said, where they may not; the shared folder itself never goes; one refused
// stops nothing else.
func TestTrashManyAcrossOwnAndShared(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	var me struct {
		RootID string `json:"root_id"`
	}
	m.expect(m.do("GET", "/api/v1/me", ""), 200).json(&me)
	mine := m.tusUpload(me.RootID, "mine.txt", "mine")
	revOf := func(c *client, id string) string { return strings.Trim(c.rev(id), `"`) }
	body := func(ids ...string) string {
		var items []string
		for _, id := range ids {
			items = append(items, fmt.Sprintf(`{"id":"%s","rev":%s}`, id, revOf(m, id)))
		}
		return `{"items":[` + strings.Join(items, ",") + `]}`
	}
	type answer struct {
		Trashed []string
		Refused []struct{ ID, Code, Message string }
	}
	// Looking only: the shared file is refused in words the apps translate, and the member's own goes.
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":false,"can_change":false,"can_delete":false}`), 204)
	var a answer
	m.expect(m.do("POST", "/api/v1/nodes/trash", body(mine, e.inside, e.folder.ID)), 200).json(&a)
	if len(a.Trashed) != 1 || a.Trashed[0] != mine {
		t.Fatalf("trashed %v", a.Trashed)
	}
	codes := map[string]string{}
	for _, r := range a.Refused {
		codes[r.ID] = r.Code + ": " + r.Message
	}
	if codes[e.inside] != "not_allowed: you may not delete in this folder" || !strings.HasPrefix(codes[e.folder.ID], "not_owner") {
		t.Fatalf("refused %v", codes)
	}
	// Allowed to delete: it goes, as the owner's, into the owner's trash.
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member"}`), 204)
	a = answer{}
	m.expect(m.do("POST", "/api/v1/nodes/trash", body(e.inside)), 200).json(&a)
	if len(a.Trashed) != 1 || len(a.Refused) != 0 {
		t.Fatalf("%+v", a)
	}
	var trash struct{ Items []struct{ ID string } }
	o.expect(o.do("GET", "/api/v1/trash", ""), 200).json(&trash)
	if !slices.ContainsFunc(trash.Items, func(n struct{ ID string }) bool { return n.ID == e.inside }) {
		t.Fatal("not in the owner's trash")
	}
	// A stranger's request reaches nothing of theirs.
	a = answer{}
	s := e.stranger
	s.expect(s.do("POST", "/api/v1/nodes/trash", `{"items":[{"id":"`+e.private+`","rev":1}]}`), 200).json(&a)
	if len(a.Trashed) != 0 || len(a.Refused) != 1 || a.Refused[0].Code != "not_found" {
		t.Fatalf("stranger: %+v", a)
	}
	o.expect(o.do("GET", "/api/v1/nodes/"+e.private, ""), 200)
}

// The vault's folder never goes to the trash in a many either (review D1), and what is beside it does.
func TestTrashManyLeavesTheVaultFolder(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	vault := c.mkdir(root, "KeptBox Vault")
	other := c.tusUpload(root, "other.txt", "other")
	var a struct {
		Trashed []string
		Refused []struct{ ID, Code string }
	}
	c.expect(c.do("POST", "/api/v1/nodes/trash", fmt.Sprintf(`{"items":[{"id":"%s","rev":%d},{"id":"%s","rev":%s}]}`,
		vault.ID, vault.Rev, other, strings.Trim(c.rev(other), `"`))), 200).json(&a)
	if len(a.Trashed) != 1 || a.Trashed[0] != other || len(a.Refused) != 1 || a.Refused[0].Code != "vault_folder" {
		t.Fatalf("%+v", a)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+vault.ID, ""), 200)
	c.expect(c.do("POST", "/api/v1/nodes/trash", `{"items":[]}`), 200)
}

// Nor is it moved among many, and what is beside it is.
func TestMoveManyLeavesTheVaultFolder(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	vault, into := c.mkdir(root, "KeptBox Vault"), c.mkdir(root, "into")
	other := c.tusUpload(root, "other.txt", "other")
	body := func() string {
		return fmt.Sprintf(`{"parent_id":"%s","items":[{"id":"%s","rev":%s},{"id":"%s","rev":%s}]}`, into.ID, vault.ID, strings.Trim(c.rev(vault.ID), `"`), other, strings.Trim(c.rev(other), `"`))
	}
	var a struct {
		Moved   []struct{ ID string }
		Refused []struct{ ID, Code string }
	}
	c.expect(c.do("POST", "/api/v1/nodes/move", body()), 200).json(&a)
	if len(a.Moved) != 1 || a.Moved[0].ID != other || len(a.Refused) != 1 || a.Refused[0].ID != vault.ID || a.Refused[0].Code != "vault_folder" {
		t.Fatalf("%+v", a)
	}
	if got := string(c.expect(c.do("GET", "/api/v1/nodes/"+vault.ID, ""), 200).body); !strings.Contains(got, `"parent_id":"`+root+`"`) {
		t.Fatalf("the vault's folder: %s", got)
	}
}

// K1783 (audit A6): an upload a member started goes on only while their rights still let it. Taken away
// meanwhile, what they send is refused and the owner's file stays as it was; cancelling stays possible.
func TestAMembersUploadStopsWhenTheirRightsGo(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	start := func(name, onConflict string) string {
		r := m.expect(m.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "5",
			"Upload-Metadata", meta("filename", name, "parent_id", e.sub.ID, "on_conflict", onConflict)), 201)
		return r.Header.Get("Location")
	}
	send := func(loc string) resp {
		return m.do("PATCH", loc, "hello", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0")
	}
	replace, add := start("plan.txt", "replace"), start("new.txt", "rename")
	// Changing taken away: the replace stops, the new file still goes.
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":true,"can_change":false,"can_delete":false}`), 204)
	m.expect(send(replace), 403)
	if got := string(o.expect(o.do("GET", "/api/v1/nodes/"+e.inside+"/content", ""), 200).body); got != "the plan" {
		t.Fatalf("replaced anyway: %q", got)
	}
	// Adding taken away too: the new file stops.
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":false,"can_change":false,"can_delete":false}`), 204)
	m.expect(send(add), 403)
	if got := string(o.expect(o.do("GET", "/api/v1/nodes/"+e.sub.ID+"/children", ""), 200).body); strings.Contains(got, "new.txt") {
		t.Fatalf("added anyway: %s", got)
	}
	m.expect(m.do("DELETE", add, "", "Tus-Resumable", "1.0.0"), 204)
	// Given back, it goes on.
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member"}`), 204)
	m.expect(send(replace), 204)
}

// What a file held before somebody was let in is not theirs to see: a photo is cut or a line taken out of a letter, and only
// then the folder is shared. As with what went to the trash before (SharedScopeRole).
func TestAMemberSeesNoVersionFromBeforeTheyWereLetIn(t *testing.T) {
	o := newClient(t)
	root := o.setup()
	_, m, _ := o.addUser("member", "")
	versions := func(c *client, id string) []string {
		t.Helper()
		var got struct{ Items []struct{ ID string } }
		c.expect(c.do("GET", "/api/v1/nodes/"+id+"/versions", ""), 200).json(&got)
		var out []string
		for _, v := range got.Items {
			out = append(out, v.ID)
		}
		return out
	}
	folder := o.mkdir(root, "Team")
	id := o.tusUpload(folder.ID, "letter.txt", "with the secret line")
	o.tusUploadReplace(folder.ID, "letter.txt", "without it")
	before := versions(o, id)
	if len(before) != 1 {
		t.Fatalf("the owner has %d versions", len(before))
	}
	time.Sleep(3 * time.Millisecond)
	o.expect(o.do("POST", "/api/v1/nodes/"+folder.ID+"/members", `{"username":"member"}`), 204)
	if got := versions(m, id); len(got) != 0 {
		t.Errorf("the member is shown %d versions from before", len(got))
	}
	for _, path := range []string{"/content", "/thumbnail"} {
		if r := m.do("GET", "/api/v1/nodes/"+id+"/versions/"+before[0]+path, ""); r.StatusCode != 404 {
			t.Errorf("%s of a version from before: %d %q", path, r.StatusCode, r.body)
		}
	}
	if r := m.do("POST", "/api/v1/nodes/"+id+"/versions/"+before[0]+"/restore", "", "If-Match", m.rev(id)); r.StatusCode != 404 {
		t.Errorf("bringing back a version from before: %d %s", r.StatusCode, r.body)
	}
	// What was replaced since then they saw as it was, and may look at and bring back.
	time.Sleep(3 * time.Millisecond)
	o.tusUploadReplace(folder.ID, "letter.txt", "a third time")
	since := versions(m, id)
	if len(since) != 1 {
		t.Fatalf("the member is shown %d versions, not the one since", len(since))
	}
	if got := string(m.expect(m.do("GET", "/api/v1/nodes/"+id+"/versions/"+since[0]+"/content", ""), 200).body); got != "without it" {
		t.Fatalf("the version since: %q", got)
	}
	m.expect(m.do("POST", "/api/v1/nodes/"+id+"/versions/"+since[0]+"/restore", "", "If-Match", m.rev(id)), 200)
	if got := versions(o, id); len(got) != 3 {
		t.Fatalf("the owner has %d versions, not all three", len(got))
	}

	// Nor of a file, or a folder of files, that came into the shared folder with its history.
	private := o.mkdir(root, "Private")
	late := o.tusUpload(private.ID, "plan.txt", "what nobody was to know")
	o.tusUploadReplace(private.ID, "plan.txt", "what they may")
	time.Sleep(3 * time.Millisecond)
	o.expect(o.do("PATCH", "/api/v1/nodes/"+private.ID, `{"parent_id":"`+folder.ID+`"}`, "If-Match", o.rev(private.ID)), 200)
	if got := versions(m, late); len(got) != 0 {
		t.Errorf("a file moved in shows the member %d versions from before", len(got))
	}
	if got := versions(o, late); len(got) != 1 {
		t.Errorf("its owner sees %d", len(got))
	}

	// A phone deletes its copy of what is still here as an earlier version. It must be one its owner can get back.
	compare := func(c *client, content string) string {
		t.Helper()
		return string(c.expect(c.do("POST", "/api/v1/files/compare", fmt.Sprintf(`{"items":[{"id":"%s","sha256":"%x","size":%d}]}`, late, sha256.Sum256([]byte(content)), len(content))), 200).body)
	}
	if got := compare(m, "what nobody was to know"); !strings.Contains(got, `"other"`) {
		t.Errorf("a phone is told that a version its owner cannot see is a copy: %s", got)
	}
	if got := compare(o, "what nobody was to know"); !strings.Contains(got, `"edited"`) {
		t.Errorf("the owner's phone: %s", got)
	}
	o.tusUploadReplace(private.ID, "plan.txt", "and since then")
	if got := compare(m, "what they may"); !strings.Contains(got, `"edited"`) {
		t.Errorf("a version since then: %s", got)
	}
}
