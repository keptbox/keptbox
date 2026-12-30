package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
)

// Albums (ADR 0034): a member reaches exactly the album's items, through the album's routes.

type albumEnv struct {
	owner, member, viewer, stranger *client
	memberID, viewerID              string
	album                           string
	photo, video, doc               string // the owner's
	private                         string // the owner's, not in the album
	memberPhoto                     string // the member's
	ownerRoot, memberRoot           string
}

type albumJSON struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Mine    bool    `json:"mine"`
	CanAdd  bool    `json:"can_add"`
	Count   int     `json:"count"`
	CoverID *string `json:"cover_id"`
	Members int     `json:"members"`
}

type albumItemJSON struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	ParentID    *string `json:"parent_id"`
	ContentHash *string `json:"content_hash"`
	AddedBy     string  `json:"added_by"`
	Mine        bool    `json:"mine"`
}

func newAlbum(t *testing.T) *albumEnv {
	t.Helper()
	owner := newClient(t)
	root := owner.setup()
	m, member, _ := owner.addUser("member", "")
	v, viewer, _ := owner.addUser("viewer", "")
	_, stranger, _ := owner.addUser("stranger", "")
	e := &albumEnv{owner: owner, member: member, viewer: viewer, stranger: stranger, memberID: m.ID, viewerID: v.ID, ownerRoot: root}
	pics := owner.mkdir(root, "Pictures")
	e.photo = owner.tusUpload(pics.ID, "beach.jpg", "a photo of the beach")
	e.video = owner.tusUpload(pics.ID, "waves.mp4", "a film of the waves")
	e.doc = owner.tusUpload(pics.ID, "notes.txt", "not a photo")
	e.private = owner.tusUpload(pics.ID, "private.jpg", "not for the album")
	var a albumJSON
	owner.expect(owner.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"Holiday","items":[%q,%q,%q]}`, e.photo, e.video, e.doc)), 201).json(&a)
	e.album = a.ID
	if a.Count != 2 || !a.Mine {
		t.Fatalf("created: %+v (the document must not go in)", a)
	}
	owner.expect(owner.do("POST", "/api/v1/albums/"+e.album+"/members", `{"username":"member"}`), 204)
	owner.expect(owner.do("POST", "/api/v1/albums/"+e.album+"/members", `{"username":"viewer","can_add":false}`), 204)
	var me struct {
		Root string `json:"root_id"`
	}
	member.expect(member.do("GET", "/api/v1/me", ""), 200).json(&me)
	e.memberRoot = me.Root
	e.memberPhoto = member.tusUpload(me.Root, "sunset.jpg", "the member's sunset")
	return e
}

func (e *albumEnv) items(c *client) []albumItemJSON {
	c.t.Helper()
	var out struct {
		Items []albumItemJSON `json:"items"`
	}
	c.expect(c.do("GET", "/api/v1/albums/"+e.album+"/items", ""), 200).json(&out)
	return out.Items
}

func ids(items []albumItemJSON) string {
	var out []string
	for _, it := range items {
		out = append(out, it.Name)
	}
	return strings.Join(out, ",")
}

func TestAlbumMembersSeeAndAddTheirOwn(t *testing.T) {
	e := newAlbum(t)
	m, v := e.member, e.viewer

	// Both see it, as theirs to see, not to own.
	for _, c := range []*client{m, v} {
		var list struct {
			Items []albumJSON `json:"items"`
		}
		c.expect(c.do("GET", "/api/v1/albums", ""), 200).json(&list)
		if len(list.Items) != 1 || list.Items[0].Mine || list.Items[0].Count != 2 || list.Items[0].Members != 2 {
			t.Fatalf("list: %+v", list.Items)
		}
	}
	// The items, without where they are on the owner's side.
	for _, it := range e.items(m) {
		if it.ParentID != nil || it.ContentHash != nil || it.Mine {
			t.Fatalf("someone else's item says too much: %+v", it)
		}
	}
	if got := string(m.expect(m.do("GET", "/api/v1/albums/"+e.album+"/items/"+e.photo+"/content", ""), 200).body); got != "a photo of the beach" {
		t.Fatalf("content: %q", got)
	}

	// The member adds their own photo, and only that: the owner's private one, the viewer's, a
	// document and nonsense are skipped.
	var res struct{ Added, Skipped int }
	m.expect(m.do("POST", "/api/v1/albums/"+e.album+"/items", fmt.Sprintf(`{"items":[%q,%q,%q,"nonsense"]}`, e.memberPhoto, e.private, e.memberRoot)), 200).json(&res)
	if res.Added != 1 || res.Skipped != 3 {
		t.Fatalf("added %+v", res)
	}
	if got := ids(e.items(e.owner)); !strings.Contains(got, "sunset.jpg") || strings.Contains(got, "private.jpg") {
		t.Fatalf("after adding: %s", got)
	}
	if got := string(v.expect(v.do("GET", "/api/v1/albums/"+e.album+"/items/"+e.memberPhoto+"/content", ""), 200).body); got != "the member's sunset" {
		t.Fatalf("the viewer sees the member's: %q", got)
	}

	// The viewer may look, not add.
	viewerPhoto := v.tusUpload(rootOf(v), "mine.jpg", "the viewer's")
	v.expect(v.do("POST", "/api/v1/albums/"+e.album+"/items", fmt.Sprintf(`{"items":[%q]}`, viewerPhoto)), 403)

	// A member takes out only what they put in; the owner anything. The files stay.
	m.expect(m.do("DELETE", "/api/v1/albums/"+e.album+"/items/"+e.photo, ""), 404)
	m.expect(m.do("DELETE", "/api/v1/albums/"+e.album+"/items/"+e.memberPhoto, ""), 204)
	e.owner.expect(e.owner.do("DELETE", "/api/v1/albums/"+e.album+"/items/"+e.video, ""), 204)
	e.owner.expect(e.owner.do("GET", "/api/v1/nodes/"+e.video+"/content", ""), 200)
	m.expect(m.do("GET", "/api/v1/nodes/"+e.memberPhoto+"/content", ""), 200)
	if got := ids(e.items(m)); got != "beach.jpg" {
		t.Fatalf("left: %s", got)
	}
}

func rootOf(c *client) string {
	c.t.Helper()
	var me struct {
		Root string `json:"root_id"`
	}
	c.expect(c.do("GET", "/api/v1/me", ""), 200).json(&me)
	return me.Root
}

// Nobody outside reaches anything, by any route, also holding the ids.
func TestAlbumIsClosedToOthers(t *testing.T) {
	e := newAlbum(t)
	s := e.stranger
	a := "/api/v1/albums/" + e.album
	s.expect(s.do("GET", a, ""), 404)
	s.expect(s.do("GET", a+"/items", ""), 404)
	s.expect(s.do("GET", a+"/items/"+e.photo+"/content", ""), 404)
	s.expect(s.do("GET", a+"/items/"+e.photo+"/thumbnail", ""), 404)
	s.expect(s.do("POST", a+"/items", fmt.Sprintf(`{"items":[%q]}`, e.photo)), 404)
	s.expect(s.do("DELETE", a+"/items/"+e.photo, ""), 404)
	s.expect(s.do("PATCH", a, `{"name":"Mine"}`), 404)
	s.expect(s.do("DELETE", a, ""), 404)
	s.expect(s.do("POST", a+"/members", `{"username":"stranger"}`), 404)
	s.expect(s.do("DELETE", a+"/members/"+e.memberID, ""), 404)
	if got := string(s.expect(s.do("GET", "/api/v1/albums", ""), 200).body); strings.Contains(got, "Holiday") {
		t.Fatalf("listed to a stranger: %s", got)
	}
	// Being in the album opens the album's items, not the files' own routes, nor anything else.
	m := e.member
	m.expect(m.do("GET", "/api/v1/nodes/"+e.photo+"/content", ""), 404)
	m.expect(m.do("GET", "/api/v1/nodes/"+e.photo, ""), 404)
	m.expect(m.do("GET", a+"/items/"+e.private+"/content", ""), 404)
	m.expect(m.do("GET", a+"/items/"+e.doc+"/content", ""), 404)
	// An album of the member's own cannot be made to open the owner's file either.
	var mine albumJSON
	m.expect(m.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"Trick","items":[%q]}`, e.private)), 201).json(&mine)
	if mine.Count != 0 {
		t.Fatalf("someone else's photo went into an album: %+v", mine)
	}
	m.expect(m.do("GET", "/api/v1/albums/"+mine.ID+"/items/"+e.private+"/content", ""), 404)
}

// What only the owner may do.
func TestOnlyTheOwnerChangesTheAlbum(t *testing.T) {
	e := newAlbum(t)
	a := "/api/v1/albums/" + e.album
	for c, other := range map[*client]string{e.member: e.viewerID, e.viewer: e.memberID} {
		c.expect(c.do("PATCH", a, `{"name":"Mine"}`), 403)
		c.expect(c.do("PATCH", a, fmt.Sprintf(`{"cover_id":%q}`, e.photo)), 403)
		c.expect(c.do("DELETE", a, ""), 403)
		c.expect(c.do("POST", a+"/members", `{"username":"stranger"}`), 403)
		c.expect(c.do("DELETE", a+"/members/"+other, ""), 403) // someone else; leaving is their own
	}
	// Trying names as a member tells nothing either.
	e.member.expect(e.member.do("POST", a+"/members", `{"username":"nobody-at-all"}`), 403)

	o := e.owner
	o.expect(o.do("PATCH", a, `{"name":"  "}`), 400)
	o.expect(o.do("PATCH", a, fmt.Sprintf(`{"name":%q}`, strings.Repeat("x", 201))), 400)
	o.expect(o.do("PATCH", a, fmt.Sprintf(`{"cover_id":%q}`, e.private)), 404) // not in it
	var got albumJSON
	o.expect(o.do("PATCH", a, fmt.Sprintf(`{"name":"Summer","cover_id":%q}`, e.video)), 200).json(&got)
	if got.Name != "Summer" || got.CoverID == nil || *got.CoverID != e.video {
		t.Fatalf("updated: %+v", got)
	}
	o.expect(o.do("POST", a+"/members", `{"username":"alice"}`), 400) // the owner's own account
	o.expect(o.do("POST", a+"/members", `{"username":"nobody-at-all"}`), 404)

	// Deleting the album deletes no file.
	o.expect(o.do("DELETE", a, ""), 204)
	o.expect(o.do("GET", "/api/v1/nodes/"+e.photo+"/content", ""), 200)
	e.member.expect(e.member.do("GET", a+"/items", ""), 404)
}

// Access ends in each of the ways it can, and what a member added leaves with them.
func TestAlbumAccessEnds(t *testing.T) {
	t.Run("a member leaves", func(t *testing.T) {
		e := newAlbum(t)
		m := e.member
		m.expect(m.do("POST", "/api/v1/albums/"+e.album+"/items", fmt.Sprintf(`{"items":[%q]}`, e.memberPhoto)), 200)
		m.expect(m.do("DELETE", "/api/v1/albums/"+e.album+"/members/"+e.memberID, ""), 204)
		m.expect(m.do("GET", "/api/v1/albums/"+e.album+"/items/"+e.photo+"/content", ""), 404)
		if got := ids(e.items(e.viewer)); strings.Contains(got, "sunset") {
			t.Fatalf("the member's photo stayed shared after they left: %s", got)
		}
	})
	t.Run("the owner removes a member", func(t *testing.T) {
		e := newAlbum(t)
		e.owner.expect(e.owner.do("DELETE", "/api/v1/albums/"+e.album+"/members/"+e.viewerID, ""), 204)
		e.viewer.expect(e.viewer.do("GET", "/api/v1/albums/"+e.album+"/items", ""), 404)
	})
	t.Run("a member may no longer add", func(t *testing.T) {
		e := newAlbum(t)
		m := e.member
		m.expect(m.do("POST", "/api/v1/albums/"+e.album+"/items", fmt.Sprintf(`{"items":[%q]}`, e.memberPhoto)), 200)
		e.owner.expect(e.owner.do("POST", "/api/v1/albums/"+e.album+"/members", `{"username":"member","can_add":false}`), 204)
		if got := ids(e.items(e.viewer)); strings.Contains(got, "sunset") {
			t.Fatalf("their photo stayed: %s", got)
		}
		m.expect(m.do("POST", "/api/v1/albums/"+e.album+"/items", fmt.Sprintf(`{"items":[%q]}`, e.memberPhoto)), 403)
	})
	t.Run("a photo goes to the trash, or its folder does", func(t *testing.T) {
		e := newAlbum(t)
		o := e.owner
		o.expect(o.do("DELETE", "/api/v1/nodes/"+e.photo, "", "If-Match", o.rev(e.photo)), 204)
		e.member.expect(e.member.do("GET", "/api/v1/albums/"+e.album+"/items/"+e.photo+"/content", ""), 404)
		if got := ids(e.items(e.member)); strings.Contains(got, "beach") {
			t.Fatalf("a trashed photo is shown: %s", got)
		}
		o.expect(o.do("POST", "/api/v1/trash/"+e.photo+"/restore", ""), 200)
		if got := ids(e.items(e.member)); !strings.Contains(got, "beach") {
			t.Fatalf("restored, it comes back: %s", got)
		}
		var parent struct {
			ParentID string `json:"parent_id"`
		}
		o.expect(o.do("GET", "/api/v1/nodes/"+e.photo, ""), 200).json(&parent)
		o.expect(o.do("DELETE", "/api/v1/nodes/"+parent.ParentID, "", "If-Match", o.rev(parent.ParentID)), 204)
		e.member.expect(e.member.do("GET", "/api/v1/albums/"+e.album+"/items/"+e.photo+"/content", ""), 404)
		if got := ids(e.items(e.member)); got != "" {
			t.Fatalf("its folder is in the trash: %s", got)
		}
	})
	t.Run("the owner is disabled", func(t *testing.T) {
		e := newAlbum(t)
		// The owner is the administrator here: another admin must disable them. Instead, disable
		// the member who added a photo, and look from the viewer; then an album of the member's.
		m := e.member
		m.expect(m.do("POST", "/api/v1/albums/"+e.album+"/items", fmt.Sprintf(`{"items":[%q]}`, e.memberPhoto)), 200)
		var theirs albumJSON
		m.expect(m.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"Member's","items":[%q]}`, e.memberPhoto)), 201).json(&theirs)
		m.expect(m.do("POST", "/api/v1/albums/"+theirs.ID+"/members", `{"username":"viewer"}`), 204)
		e.owner.expect(e.owner.do("PATCH", "/api/v1/admin/users/"+e.memberID, `{"disabled":true}`), 200)
		if got := ids(e.items(e.viewer)); strings.Contains(got, "sunset") {
			t.Fatalf("a disabled account's photo is shown: %s", got)
		}
		e.viewer.expect(e.viewer.do("GET", "/api/v1/albums/"+e.album+"/items/"+e.memberPhoto+"/content", ""), 404)
		e.viewer.expect(e.viewer.do("GET", "/api/v1/albums/"+theirs.ID+"/items", ""), 404)
	})
}

// The vault's files never go in, nor folders.
func TestAlbumRefusesTheVaultAndFolders(t *testing.T) {
	e := newAlbum(t)
	o := e.owner
	vault := o.mkdir(e.ownerRoot, "KeptBox Vault")
	sealed := o.tusUpload(vault.ID, "sealed.jpg", "sealed bytes")
	o.expect(o.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
	o.expect(o.do("PUT", "/api/v1/me/vault/items/"+sealed, `{"meta":"sealed"}`), 204)
	folder := o.mkdir(e.ownerRoot, "Folder.jpg")
	var res struct{ Added, Skipped int }
	o.expect(o.do("POST", "/api/v1/albums/"+e.album+"/items", fmt.Sprintf(`{"items":[%q,%q]}`, sealed, folder.ID)), 200).json(&res)
	if res.Added != 0 || res.Skipped != 2 {
		t.Fatalf("vault or folder added: %+v", res)
	}
	// One already in that becomes the vault's leaves the album's sight: moved into its folder and
	// marked there (only a file in the vault's folder can be marked).
	var photo struct{ Rev int64 }
	o.expect(o.do("GET", "/api/v1/nodes/"+e.photo, ""), 200).json(&photo)
	o.expect(o.do("PATCH", "/api/v1/nodes/"+e.photo, fmt.Sprintf(`{"parent_id":%q}`, vault.ID), "If-Match", fmt.Sprint(photo.Rev)), 200)
	o.expect(o.do("PUT", "/api/v1/me/vault/items/"+e.photo, `{"meta":"sealed"}`), 204)
	if got := ids(e.items(e.member)); strings.Contains(got, "beach") {
		t.Fatalf("a vault item is shown: %s", got)
	}
	e.member.expect(e.member.do("GET", "/api/v1/albums/"+e.album+"/items/"+e.photo+"/content", ""), 404)
	o.expect(o.do("POST", "/api/v1/albums/"+e.album+"/items", `{"items":[]}`), 400)
	many, _ := json.Marshal(map[string]any{"items": make([]string, 1001)})
	o.expect(o.do("POST", "/api/v1/albums/"+e.album+"/items", string(many)), 400)
}

// Somebody put out of an album, or a film taken out of it, while a big one is still being fetched from it.
func TestAnAlbumsFilmStopsOnceItMayNotGoOn(t *testing.T) {
	api.StillEvery(t, 20*time.Millisecond)
	for name, end := range map[string]func(e *albumEnv, film string){
		"put out": func(e *albumEnv, film string) {
			e.owner.expect(e.owner.do("DELETE", "/api/v1/albums/"+e.album+"/members/"+e.memberID, ""), 204)
		},
		"taken out": func(e *albumEnv, film string) {
			e.owner.expect(e.owner.do("DELETE", "/api/v1/albums/"+e.album+"/items/"+film, ""), 204)
		},
		"nothing": nil,
	} {
		t.Run(name, func(t *testing.T) {
			e := newAlbum(t)
			film := e.owner.tusUpload(e.ownerRoot, "long.mp4", strings.Repeat("0123456789abcdef", 3<<20))
			e.owner.expect(e.owner.do("POST", "/api/v1/albums/"+e.album+"/items", `{"items":["`+film+`"]}`), 200)
			res, err := e.member.c.Get(e.member.url + "/api/v1/albums/" + e.album + "/items/" + film + "/content")
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if _, err := io.ReadFull(res.Body, make([]byte, 1024)); err != nil || res.StatusCode != 200 {
				t.Fatalf("%d %v", res.StatusCode, err)
			}
			if end != nil {
				end(e, film)
			}
			time.Sleep(100 * time.Millisecond)
			if _, err := io.Copy(io.Discard, res.Body); (err != nil) != (end != nil) {
				t.Fatalf("the rest of it: %v", err)
			}
		})
	}
}
