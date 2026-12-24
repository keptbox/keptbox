package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
)

// The review of December 2026, second subject: who may see whose files.

// With a folder above it in the owner's trash, a shared folder is as gone for its members as with itself there:
// no photo in their Photos, no preview, nothing brought back by them.
func TestAFolderAboveInTheTrashEndsTheShare(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	_, m, _ := owner.addUser("member", "")
	above := owner.mkdir(root, "Projects")
	team := owner.mkdir(above.ID, "Team")
	plans := owner.mkdir(team.ID, "Plans")
	photo := owner.tusUpload(plans.ID, "beach.jpg", jpegBytes(64, 48))
	plan := owner.tusUpload(plans.ID, "plan.txt", "the plan")
	gone := owner.tusUpload(plans.ID, "gone.txt", "in the trash before")
	owner.expect(owner.do("POST", "/api/v1/nodes/"+team.ID+"/members", `{"username":"member"}`), 204)
	m.expect(m.do("PUT", "/api/v1/shared/"+team.ID+"/in-photos", `{"on":true}`), 204)
	images := func() string { return string(m.expect(m.do("GET", "/api/v1/files?type=images", ""), 200).body) }
	if got := images(); !strings.Contains(got, "beach.jpg") {
		t.Fatalf("the share shows nothing to begin with: %s", got)
	}
	m.expect(m.do("DELETE", "/api/v1/nodes/"+gone, "", "If-Match", m.rev(gone)), 204)

	owner.expect(owner.do("DELETE", "/api/v1/nodes/"+above.ID, "", "If-Match", owner.rev(above.ID)), 204)
	if got := images(); strings.Contains(got, "beach.jpg") {
		t.Errorf("Photos still lists it: %s", got)
	}
	if r := m.do("GET", "/api/v1/trash/"+photo+"/thumbnail?size=2048", ""); r.StatusCode != 404 {
		t.Errorf("its preview: %d", r.StatusCode)
	}
	for _, id := range []string{plan, gone} {
		if r := m.do("POST", "/api/v1/trash/"+id+"/restore", ""); r.StatusCode != 404 {
			t.Errorf("a member brought %s back: %d %s", id, r.StatusCode, r.body)
		}
		if r := m.do("POST", "/api/v1/trash/restore", `{"ids":["`+id+`"]}`); strings.Contains(string(r.body), `"restored":[{`) {
			t.Errorf("a member brought %s back among many: %s", id, r.body)
		}
	}
	// The owner sees and brings back as ever, and then the share is there again.
	owner.expect(owner.do("GET", "/api/v1/trash/"+photo+"/thumbnail", ""), 200)
	owner.expect(owner.do("POST", "/api/v1/trash/"+above.ID+"/restore", ""), 200)
	if got := images(); !strings.Contains(got, "beach.jpg") {
		t.Errorf("back from the trash, the share does not show: %s", got)
	}
	m.expect(m.do("POST", "/api/v1/trash/"+gone+"/restore", ""), 200)
}

// A member brings back into the shared folder only: where the file's own folder is gone too, the way back is to
// the top of the owner's files, which is a move out of the folder.
func TestAMemberBringsNothingBackOutsideTheFolder(t *testing.T) {
	for _, many := range []bool{false, true} {
		e := newShared(t)
		m := e.member
		e.owner.expect(e.owner.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":false,"can_change":false,"can_delete":true}`), 204)
		m.expect(m.do("DELETE", "/api/v1/nodes/"+e.inside, "", "If-Match", m.rev(e.inside)), 204)
		m.expect(m.do("DELETE", "/api/v1/nodes/"+e.sub.ID, "", "If-Match", m.rev(e.sub.ID)), 204)
		if many {
			if got := string(m.expect(m.do("POST", "/api/v1/trash/restore", `{"ids":["`+e.inside+`"]}`), 200).body); strings.Contains(got, `"restored":[{`) {
				t.Fatalf("brought back outside: %s", got)
			}
		} else if r := m.do("POST", "/api/v1/trash/"+e.inside+"/restore", ""); r.StatusCode != 403 {
			t.Fatalf("brought back outside: %d %s", r.StatusCode, r.body)
		}
		// Once its folder is back, it goes there.
		m.expect(m.do("POST", "/api/v1/trash/"+e.sub.ID+"/restore", ""), 200)
		m.expect(m.do("POST", "/api/v1/trash/"+e.inside+"/restore", ""), 200)
		if got := string(m.expect(m.do("GET", "/api/v1/nodes/"+e.sub.ID+"/children", ""), 200).body); !strings.Contains(got, "plan.txt") {
			t.Fatalf("not back in its folder: %s", got)
		}
	}
}

// pings counts the changes a client's open stream hears of.
func (c *client) pings(t *testing.T) (count func() int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", c.url+"/api/v1/events", nil)
	res, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	heard := make(chan struct{}, 100)
	first := make(chan struct{})
	go func() {
		defer res.Body.Close()
		buf := make([]byte, 4096)
		opened := false
		for {
			n, err := res.Body.Read(buf)
			if !opened {
				opened = true
				close(first)
			}
			for range strings.Count(string(buf[:n]), "event: change") {
				heard <- struct{}{}
			}
			if err != nil {
				return
			}
		}
	}()
	<-first
	return func() int {
		time.Sleep(400 * time.Millisecond)
		n := 0
		for {
			select {
			case <-heard:
				n++
			default:
				return n
			}
		}
	}
}

// What the owner does is not told to a member any more once the share has ended, also on a stream opened before.
func TestTheLiveUpdatesEndWithTheShare(t *testing.T) {
	e := newShared(t)
	change := func() { e.owner.mkdir(e.privateFolder.ID, fmt.Sprintf("n%d", time.Now().UnixNano())) }
	open := e.member.pings(t)
	change()
	if open() == 0 {
		t.Fatal("a member hears nothing to begin with")
	}
	e.owner.expect(e.owner.do("DELETE", "/api/v1/nodes/"+e.folder.ID+"/members/"+e.memberID, ""), 204)
	open()
	change()
	if n := open(); n != 0 {
		t.Errorf("removed, the open stream still tells of %d changes", n)
	}
	// In the trash it is not shared either: a stream opened then hears nothing.
	e.owner.expect(e.owner.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member"}`), 204)
	e.owner.expect(e.owner.do("DELETE", "/api/v1/nodes/"+e.folder.ID, "", "If-Match", e.owner.rev(e.folder.ID)), 204)
	late := e.member.pings(t)
	change()
	if n := late(); n != 0 {
		t.Errorf("with the folder in the trash, a stream tells of %d changes", n)
	}
}

// Only the vault's own folder, at the top, is the vault's: one of that name elsewhere is a folder like others.
func TestAFolderNamedLikeTheVaultIsNotHidden(t *testing.T) {
	e := newShared(t)
	e.owner.expect(e.owner.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":true,"can_change":false,"can_delete":false}`), 204)
	f := e.member.mkdir(e.folder.ID, "KeptBox Vault")
	if got := string(e.owner.expect(e.owner.do("GET", "/api/v1/nodes/"+e.folder.ID+"/children", ""), 200).body); !strings.Contains(got, f.ID) {
		t.Errorf("the owner does not see it: %s", got)
	}
	if got := string(e.owner.expect(e.owner.do("GET", "/api/v1/search?q=keptbox", ""), 200).body); !strings.Contains(got, f.ID) {
		t.Errorf("search does not find it: %s", got)
	}
	e.owner.expect(e.owner.do("PUT", "/api/v1/nodes/"+f.ID+"/favorite", ""), 204)
}

// The vault's folder goes to nobody: not by a link, not to an account, not as a shared folder.
func TestTheVaultsFolderIsNotShared(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	c.addUser("member", "")
	vault := c.mkdir(root, "KeptBox Vault")
	sub := c.mkdir(vault.ID, "inside")
	for _, id := range []string{vault.ID, sub.ID} {
		for _, ask := range [][2]string{
			{"/links", `{"allow_download":true}`}, {"/links", `{"allow_upload":true}`},
			{"/shares", `{"username":"member"}`}, {"/members", `{"username":"member"}`},
		} {
			if r := c.do("POST", "/api/v1/nodes/"+id+ask[0], ask[1]); r.StatusCode != 400 && r.StatusCode != 403 {
				t.Errorf("%s %s: %d", ask[0], ask[1], r.StatusCode)
			}
		}
	}
}

// What an upload link holds back of the quota ends when its owner takes uploading off it.
func TestTakingUploadsOffALinkFreesWhatItHeld(t *testing.T) {
	admin := newClient(t)
	admin.setup()
	_, bob, root := admin.addUser("bob", `,"quota_bytes":1000`)
	inbox := bob.mkdir(root, "Inbox")
	l := bob.link(inbox.ID, `{"allow_upload":true}`)
	if code, body := bob.anon().linkUpload(l.Token, "big.bin", 1000); code != 201 {
		t.Fatalf("a stranger's upload: %d %s", code, body)
	}
	if code, _ := bob.startUpload(root, "own.txt", 10); code != 413 {
		t.Fatalf("with the space held: %d", code)
	}
	bob.expect(bob.do("PATCH", "/api/v1/links/"+l.ID, `{"allow_upload":false,"allow_download":true}`), 200)
	if code, body := bob.startUpload(root, "own.txt", 10); code != 201 {
		t.Fatalf("after uploads were taken off: %d %s", code, body)
	}
}

// A link for one account is not there for anybody else, also when it is used up or over (ADR 0015).
func TestAnEndedLinkForOneAccountIsNotThereForOthers(t *testing.T) {
	e := newShared(t)
	var l linkResp
	e.owner.expect(e.owner.do("POST", "/api/v1/nodes/"+e.private+"/shares", `{"username":"member"}`), 201).json(&l)
	soon := time.Now().Add(1200 * time.Millisecond).UnixMilli()
	e.owner.expect(e.owner.do("PATCH", "/api/v1/links/"+l.ID, fmt.Sprintf(`{"expires_at":%d}`, soon)), 200)
	time.Sleep(1300 * time.Millisecond)
	e.member.expect(e.member.do("GET", "/api/v1/public/"+l.Token, ""), 410)
	e.stranger.expect(e.stranger.do("GET", "/api/v1/public/"+l.Token, ""), 404)
	e.stranger.expect(e.stranger.do("POST", "/api/v1/public/"+l.Token+"/unlock", `{"password":"x"}`), 404)
}

// Of two shares, one inside the other, the wider one ends at its own folder: that folder itself is its owner's,
// and nothing goes from it to where the member may put nothing (B1).
func TestAWiderInnerShareEndsAtItsFolder(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":false,"can_change":false,"can_delete":false}`), 204)
	o.expect(o.do("POST", "/api/v1/nodes/"+e.sub.ID+"/members", `{"username":"member","can_add":true,"can_change":true,"can_delete":true}`), 204)
	below := m.mkdir(e.sub.ID, "Mine")

	m.expect(m.do("PATCH", "/api/v1/nodes/"+e.sub.ID, `{"name":"Theirs"}`, "If-Match", m.rev(e.sub.ID)), 403)
	m.expect(m.do("DELETE", "/api/v1/nodes/"+e.sub.ID, "", "If-Match", m.rev(e.sub.ID)), 403)
	m.expect(m.do("PATCH", "/api/v1/nodes/"+e.inside, `{"parent_id":"`+e.folder.ID+`"}`, "If-Match", m.rev(e.inside)), 403)
	many := func(id string) string {
		return `{"items":[{"id":"` + id + `","rev":` + strings.Trim(m.rev(id), `"`) + `}]`
	}
	if got := string(m.expect(m.do("POST", "/api/v1/nodes/move", many(e.inside)+`,"parent_id":"`+e.folder.ID+`"}`), 200).body); !strings.Contains(got, "not_allowed") {
		t.Errorf("moved out among many: %s", got)
	}
	for path, body := range map[string]string{"/api/v1/nodes/move": many(e.sub.ID) + `,"parent_id":"` + below.ID + `"}`, "/api/v1/nodes/trash": many(e.sub.ID) + "}"} {
		if got := string(m.expect(m.do("POST", path, body), 200).body); !strings.Contains(got, "not_owner") {
			t.Errorf("%s on the shared folder: %s", path, got)
		}
	}
	if got := string(o.expect(o.do("GET", "/api/v1/nodes/"+e.folder.ID+"/children", ""), 200).body); !strings.Contains(got, `"Plans"`) || strings.Contains(got, "plan.txt") {
		t.Errorf("the outer folder: %s", got)
	}
	// Inside it, all that was allowed.
	m.expect(m.do("PATCH", "/api/v1/nodes/"+e.inside, `{"parent_id":"`+below.ID+`"}`, "If-Match", m.rev(e.inside)), 200)
	m.expect(m.do("DELETE", "/api/v1/nodes/"+e.inside, "", "If-Match", m.rev(e.inside)), 204)
}

// A link tells no hash of what a file holds, which would say whose copy it is (B2, ADR 0007).
func TestALinkTellsNoContentHash(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	folder := c.mkdir(root, "Holiday")
	id := c.tusUpload(folder.ID, "a.txt", "what it holds")
	var n struct {
		Hash string `json:"content_hash"`
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 200).json(&n)
	l := c.link(folder.ID, `{"allow_download":true}`)
	s := c.anon()
	url := "/api/v1/public/" + l.Token + "/nodes/" + id + "/content"
	head := s.expect(s.do("HEAD", url, ""), 200)
	if tag := head.Header.Get("ETag"); n.Hash == "" || tag == "" || strings.Contains(fmt.Sprint(head.Header), n.Hash) {
		t.Errorf("hash %q, headers %v", n.Hash, head.Header)
	}
	s.expect(s.do("GET", url, "", "If-None-Match", head.Header.Get("ETag")), 304)
}

// The old versions of a file stay out of a shared computer's cache, as the file does (04 #3).
func TestAnOldVersionIsNotKeptByTheBrowser(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	c.tusUpload(root, "a.txt", "one")
	id := c.tusUploadReplace(root, "a.txt", "two")
	var versions struct{ Items []struct{ ID string } }
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/versions", ""), 200).json(&versions)
	if len(versions.Items) != 1 {
		t.Fatalf("%+v", versions)
	}
	r := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/versions/"+versions.Items[0].ID+"/content", ""), 200)
	if got := r.Header.Get("Cache-Control"); got != "private, no-cache" || string(r.body) != "one" {
		t.Errorf("%q %q", got, r.body)
	}
}

// Who may share a folder finds people by name; anyone else learns nothing from trying names (N6).
func TestNamesAreNotTriedThroughAForeignFolder(t *testing.T) {
	e := newShared(t)
	for _, name := range []string{"member", "nobody"} {
		if r := e.stranger.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"`+name+`"}`); r.StatusCode != 404 || strings.Contains(string(r.body), "account") {
			t.Errorf("%s: %d %s", name, r.StatusCode, r.body)
		}
	}
	held := 0
	for range 100 {
		if e.owner.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"nobody"}`).StatusCode == 429 {
			held++
		}
	}
	if held < 60 {
		t.Errorf("%d of 100 held back", held)
	}
}

// The stream of changes ends with the session that opened it (N7).
func TestTheStreamEndsWithItsSession(t *testing.T) {
	api.KeepaliveEvery(t, 50*time.Millisecond)
	c := newClient(t)
	root := c.setup()
	d := c.secondDevice("alice", "correct horse battery")
	mine, theirs := c.pings(t), d.pings(t)
	c.mkdir(root, "Before")
	if mine() == 0 || theirs() == 0 {
		t.Fatal("no changes heard to begin with")
	}
	c.expect(c.do("POST", "/api/v1/me/devices/sign-out-others", ""), 204)
	time.Sleep(200 * time.Millisecond)
	c.mkdir(root, "After")
	if theirs() != 0 || mine() == 0 {
		t.Error("the device signed out still hears of changes, or this one does not")
	}
}

// Turning a photo changes the file: in a shared folder only for those who may change files.
func TestOnlyWhoMayChangeFilesEditsAPhoto(t *testing.T) {
	e := newShared(t)
	photo := e.owner.tusUpload(e.folder.ID, "beach.jpg", jpegBytes(64, 48))
	at := "/api/v1/nodes/" + photo + "/edit"
	for _, may := range []bool{false, true} {
		e.owner.expect(e.owner.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", fmt.Sprintf(`{"username":"member","can_add":true,"can_change":%t,"can_delete":true}`, may)), 204)
		want := 403
		if may {
			want = 200
		}
		e.member.expect(e.member.do("POST", at, `{"turns":1}`, "If-Match", e.member.rev(photo)), want)
	}
	e.stranger.expect(e.stranger.do("POST", at, `{"turns":1}`, "If-Match", `"1"`), 404)
}
