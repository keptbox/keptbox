package api_test

import (
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
)

// K1774: many at once in one request, each refusal said; a member's in a shared folder as one at a time.

type manyAnswer struct {
	Purged   []string
	Restored []struct{ ID, Name string }
	Moved    []struct{ ID, Name string }
	Done     []string
	Removed  int
	Refused  []struct{ ID, Code, Message string }
}

func (a manyAnswer) codes() map[string]string {
	out := map[string]string{}
	for _, r := range a.Refused {
		out[r.ID] = r.Code
	}
	return out
}

func idsJSON(ids ...string) string { return `{"ids":["` + strings.Join(ids, `","`) + `"]}` }

func TestManyAtOnceAcrossOwnAndShared(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	var me struct {
		RootID string `json:"root_id"`
	}
	m.expect(m.do("GET", "/api/v1/me", ""), 200).json(&me)
	a1 := m.tusUpload(me.RootID, "a1.txt", "a1")
	a2 := m.tusUpload(me.RootID, "a2.txt", "a2")
	rev := func(c *client, id string) string { return strings.Trim(c.rev(id), `"`) }
	items := func(c *client, ids ...string) string {
		var parts []string
		for _, id := range ids {
			parts = append(parts, fmt.Sprintf(`{"id":%q,"rev":%s}`, id, rev(c, id)))
		}
		return "[" + strings.Join(parts, ",") + "]"
	}

	// Moving: the member's own into their folder; in the share, within it; the share itself only its owner.
	dest := m.mkdir(me.RootID, "Dest")
	var a manyAnswer
	m.expect(m.do("POST", "/api/v1/nodes/move", `{"parent_id":"`+dest.ID+`","items":`+items(m, a1, a2)+`}`), 200).json(&a)
	if len(a.Moved) != 2 || len(a.Refused) != 0 {
		t.Fatalf("own: %+v", a)
	}
	a = manyAnswer{}
	m.expect(m.do("POST", "/api/v1/nodes/move", `{"parent_id":"`+e.folder.ID+`","items":`+items(m, e.inside, e.folder.ID)+`}`), 200).json(&a)
	if len(a.Moved) != 1 || a.Moved[0].ID != e.inside || a.codes()[e.folder.ID] != "not_owner" {
		t.Fatalf("shared: %+v", a)
	}
	// Not out of the share into one's own: the parent is not in it.
	a = manyAnswer{}
	m.expect(m.do("POST", "/api/v1/nodes/move", `{"parent_id":"`+dest.ID+`","items":`+items(m, e.inside)+`}`), 200).json(&a)
	if len(a.Moved) != 0 || a.codes()[e.inside] != "not_found" {
		t.Fatalf("out of the share: %+v", a)
	}
	// Nor into another folder of the owner's, outside the share.
	a = manyAnswer{}
	m.expect(m.do("POST", "/api/v1/nodes/move", `{"parent_id":"`+e.privateFolder.ID+`","items":`+items(m, e.inside)+`}`), 200).json(&a)
	if len(a.Moved) != 0 || a.codes()[e.inside] != "not_found" {
		t.Fatalf("into the owner's private folder: %+v", a)
	}
	// Looking only: refused in words the apps translate.
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":false,"can_change":false,"can_delete":false}`), 204)
	a = manyAnswer{}
	m.expect(m.do("POST", "/api/v1/nodes/move", `{"parent_id":"`+e.sub.ID+`","items":`+items(m, e.inside)+`}`), 200).json(&a)
	if len(a.Refused) != 1 || a.Refused[0].Message != "you may not rename or move in this folder" {
		t.Fatalf("looking only: %+v", a)
	}
	// A stranger reaches nothing.
	a = manyAnswer{}
	s := e.stranger
	s.expect(s.do("POST", "/api/v1/nodes/move", `{"parent_id":"`+e.privateFolder.ID+`","items":[{"id":"`+e.private+`","rev":1}]}`), 200).json(&a)
	if a.codes()[e.private] != "not_found" {
		t.Fatalf("stranger: %+v", a)
	}

	// Bringing back: the member's own; in the share only with the right to delete.
	m.expect(m.do("POST", "/api/v1/nodes/trash", `{"items":`+items(m, a1, a2)+`}`), 200)
	a = manyAnswer{}
	m.expect(m.do("POST", "/api/v1/trash/restore", idsJSON(a1, a2)), 200).json(&a)
	if len(a.Restored) != 2 {
		t.Fatalf("restore own: %+v", a)
	}
	o.expect(o.do("POST", "/api/v1/nodes/trash", `{"items":`+items(o, e.inside)+`}`), 200)
	a = manyAnswer{}
	m.expect(m.do("POST", "/api/v1/trash/restore", idsJSON(e.inside)), 200).json(&a)
	if len(a.Restored) != 0 || a.Refused[0].Message != "you may not bring back from the trash in this folder" {
		t.Fatalf("restore without the right: %+v", a)
	}
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member"}`), 204)
	a = manyAnswer{}
	m.expect(m.do("POST", "/api/v1/trash/restore", idsJSON(e.inside)), 200).json(&a)
	if len(a.Restored) != 1 {
		t.Fatalf("restore with the right: %+v", a)
	}

	// For good: only one's own trash; what is not in it is said.
	m.expect(m.do("POST", "/api/v1/nodes/trash", `{"items":`+items(m, a1)+`}`), 200)
	a = manyAnswer{}
	m.expect(m.do("POST", "/api/v1/trash/purge", idsJSON(a1, a2, e.inside)), 200).json(&a)
	if len(a.Purged) != 1 || a.Purged[0] != a1 || a.codes()[a2] != "not_in_trash" || a.codes()[e.inside] != "not_found" {
		t.Fatalf("purge: %+v", a)
	}
	o.expect(o.do("GET", "/api/v1/nodes/"+e.inside, ""), 200)

	// Hearts, many at once.
	a = manyAnswer{}
	m.expect(m.do("POST", "/api/v1/me/favorites", `{"on":true,"ids":["`+a2+`","`+me.RootID+`"]}`), 200).json(&a)
	if len(a.Done) != 1 || a.codes()[me.RootID] != "not_favorable" {
		t.Fatalf("favorites: %+v", a)
	}
}

func TestManyOutOfAnAlbum(t *testing.T) {
	e := newAlbum(t)
	m := e.member
	m.expect(m.do("POST", "/api/v1/albums/"+e.album+"/items", `{"items":["`+e.memberPhoto+`"]}`), 200)
	// A member takes out only what they put in.
	var a manyAnswer
	m.expect(m.do("POST", "/api/v1/albums/"+e.album+"/items/remove", idsJSON(e.memberPhoto, e.photo)), 200).json(&a)
	if a.Removed != 1 {
		t.Fatalf("member: %+v", a)
	}
	o := e.owner
	o.expect(o.do("POST", "/api/v1/albums/"+e.album+"/items/remove", idsJSON(e.photo, e.video)), 200).json(&a)
	if a.Removed != 2 {
		t.Fatalf("owner: %+v", a)
	}
	e.stranger.expect(e.stranger.do("POST", "/api/v1/albums/"+e.album+"/items/remove", idsJSON(e.photo)), 404)
}

// K1775: cleaning up same files compares each copy with the one kept, byte for byte, first.
func TestCleaningDuplicatesKeepsWhatDiffers(t *testing.T) {
	var data string
	srv, _ := newServerDrive(t, func(c *config.Config) { data = c.DataDir })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	keep := c.tusUpload(root, "a.db", "same content here")
	same := c.tusUpload(root, "b.db", "same content here")
	differs := c.tusUpload(root, "c.db", "same content here")
	// c.db changed on the disk behind KeptBox's back, still the same size.
	var groups struct {
		Groups []struct {
			Copies []struct{ Node struct{ ID string } }
		}
	}
	c.expect(c.do("GET", "/api/v1/me/duplicates", ""), 200).json(&groups)
	if len(groups.Groups) != 1 || len(groups.Groups[0].Copies) != 3 {
		t.Fatalf("%+v", groups)
	}
	if err := os.WriteFile(filepath.Join(data, "files", "alice", "c.db"), []byte("SAME content here"), 0o600); err != nil {
		t.Fatal(err)
	}
	var a manyAnswer
	c.expect(c.do("POST", "/api/v1/me/duplicates/clean", fmt.Sprintf(`{"groups":[{"keep":%q,"remove":[{"id":%q,"rev":%s},{"id":%q,"rev":%s}]}]}`,
		keep, same, strings.Trim(c.rev(same), `"`), differs, strings.Trim(c.rev(differs), `"`))), 200).json(&a)
	if a.codes()[differs] != "not_same" || len(a.Refused) != 1 {
		t.Fatalf("%+v", a)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+differs, ""), 200)
	c.expect(c.do("GET", "/api/v1/nodes/"+keep, ""), 200)
	if got := string(c.expect(c.do("GET", "/api/v1/trash", ""), 200).body); !strings.Contains(got, same) || strings.Contains(got, differs) {
		t.Fatalf("the trash: %s", got)
	}
}

// K1786 (audit A4): many first set-ups at once make one account, on either database.
func TestSetUpAtOnceMakesOneOwner(t *testing.T) {
	srv, _ := newServerDrive(t, nil)
	const n = 30
	codes := make(chan int, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			body := fmt.Sprintf(`{"username":"owner%d","email":"owner%d@example.com","password":"correct horse battery"}`, i, i)
			res, err := http.Post(srv.URL+"/api/v1/setup", "application/json", strings.NewReader(body))
			if err != nil {
				codes <- 0
				return
			}
			res.Body.Close()
			codes <- res.StatusCode
		}(i)
	}
	made := 0
	for i := 0; i < n; i++ {
		if <-codes == 201 {
			made++
		}
	}
	if made != 1 {
		t.Fatalf("%d first accounts", made)
	}
}

// K1786 (audit A13): two administrators taking each other's rights at once leave one administrator.
func TestTwoDemotionsAtOnceLeaveAnAdministrator(t *testing.T) {
	for round := 0; round < 5; round++ {
		a := newClient(t)
		a.setup()
		bu, b, _ := a.addUser("bob", `,"is_admin":true,"own_password":"correct horse battery"`)
		var me struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		a.expect(a.do("GET", "/api/v1/me", ""), 200).json(&me)
		done := make(chan int, 2)
		go func() { done <- a.do("PATCH", "/api/v1/admin/users/"+bu.ID, `{"is_admin":false}`).StatusCode }()
		go func() { done <- b.do("PATCH", "/api/v1/admin/users/"+me.User.ID, `{"is_admin":false}`).StatusCode }()
		<-done
		<-done
		var list struct {
			Items []struct {
				IsAdmin bool `json:"is_admin"`
			}
		}
		// Whoever is still an administrator can say.
		for _, c := range []*client{a, b} {
			if r := c.do("GET", "/api/v1/admin/users", ""); r.StatusCode == 200 {
				r.json(&list)
				break
			}
		}
		admins := 0
		for _, u := range list.Items {
			if u.IsAdmin {
				admins++
			}
		}
		if admins < 1 {
			t.Fatalf("round %d: no administrator left", round)
		}
	}
}

// How far the deleting is, is each person's own to see; what is being deleted answers as if it were not there.
func TestDeletingIsSaidToTheirOwnerOnly(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, root := admin.addUser("bob", "")
	id := bob.tusUpload(root, "a.txt", "secret words")
	var n node
	bob.expect(bob.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
	bob.expect(bob.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", fmt.Sprint(n.Rev)), 204)
	admin.expect(admin.do("DELETE", "/api/v1/trash/"+id, ""), 404)
	bob.expect(bob.do("DELETE", "/api/v1/trash", ""), 200)
	type progress struct{ Items, Files, Done int }
	var his, hers progress
	bob.expect(bob.do("GET", "/api/v1/trash/deleting", ""), 200).json(&his)
	admin.expect(admin.do("GET", "/api/v1/trash/deleting", ""), 200).json(&hers)
	if his.Items != 1 || hers.Items != 0 {
		t.Fatalf("his %+v, the admin's %+v", his, hers)
	}
	bob.anon().expect(bob.anon().do("GET", "/api/v1/trash/deleting", ""), 401)
	for _, r := range [][2]string{{"GET", "/api/v1/nodes/" + id}, {"GET", "/api/v1/nodes/" + id + "/content"}, {"GET", "/api/v1/trash/" + id + "/thumbnail"},
		{"POST", "/api/v1/trash/" + id + "/restore"}, {"DELETE", "/api/v1/trash/" + id}} {
		bob.expect(bob.do(r[0], r[1], ""), 404)
	}
}

// A folder another program made as another user: the answer says that the disk does not allow it, whether it
// is deleted alone or among others, and not that something went wrong.
func TestWhatTheDiskDoesNotAllowIsSaid(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may do everything")
	}
	var data string
	srv := newServerWith(t, func(c *config.Config) { data = c.DataDir })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	theirs, free := c.mkdir(root, "Theirs"), c.mkdir(root, "Free")
	at := filepath.Join(data, "files", "alice", "Theirs")
	if err := os.Chmod(at, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(at, 0o755) })
	rev := func(id string) string { return strings.Trim(c.rev(id), `"`) }

	var one struct {
		Error struct{ Code, Message string }
	}
	c.expect(c.do("DELETE", "/api/v1/nodes/"+theirs.ID, "", "If-Match", c.rev(theirs.ID)), 500).json(&one)
	if one.Error.Code != "disk_permission" || !strings.Contains(one.Error.Message, "no permission") {
		t.Fatalf("alone: %+v", one)
	}
	var many struct {
		Trashed []string
		Refused []struct{ ID, Code, Message string }
	}
	c.expect(c.do("POST", "/api/v1/nodes/trash", `{"items":[{"id":"`+theirs.ID+`","rev":`+rev(theirs.ID)+`},{"id":"`+free.ID+`","rev":`+rev(free.ID)+`}]}`), 200).json(&many)
	if len(many.Trashed) != 1 || many.Trashed[0] != free.ID || len(many.Refused) != 1 || many.Refused[0].Code != "disk_permission" || strings.Contains(many.Refused[0].Message, at) {
		t.Fatalf("many: %+v", many)
	}
}
