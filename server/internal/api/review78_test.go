package api_test

// What the third part of the review before the release found (docs/reviews/2026-12-before-release.md):
// each test fails on the code as it was.

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
)

// atOnce does n of something at the same moment and counts the answers by status.
func atOnce(n int, do func(i int) int) map[int]int {
	var mu sync.Mutex
	var all sync.WaitGroup
	got, start := map[int]int{}, make(chan struct{})
	for i := range n {
		all.Add(1)
		go func() {
			defer all.Done()
			<-start
			code := do(i)
			mu.Lock()
			got[code]++
			mu.Unlock()
		}()
	}
	close(start)
	all.Wait()
	return got
}

// A wrong password counted only once it was found wrong: a hundred sent at the same moment were all tested.
func TestGuessesAtOnceAreCountedToo(t *testing.T) {
	const many = 120
	c := behindProxy(t)
	c.setup()
	from := func(i int) string { return fmt.Sprintf("203.0.113.%d", i+1) }
	got := atOnce(many, func(i int) int {
		return c.anon().do("POST", "/api/v1/auth/login", `{"login":"alice","password":"a guess"}`, "X-Forwarded-For", from(i)).StatusCode
	})
	if got[401] > 31 { // one a minute comes back
		t.Errorf("signing in: %v", got)
	}
	got = atOnce(many, func(i int) int {
		return c.do("POST", "/api/v1/me/totp/start", `{"password":"a guess"}`, "X-Forwarded-For", from(i)).StatusCode
	})
	if got[403] > 31 {
		t.Errorf("asked again: %v", got)
	}
}

// Right passwords use up none of the tries.
func TestRightPasswordsAreNotCounted(t *testing.T) {
	c := behindProxy(t)
	c.setup()
	for i := range 40 {
		ip := fmt.Sprintf("203.0.113.%d", i+1)
		c.expect(c.anon().do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`, "X-Forwarded-For", ip), 200)
		c.expect(c.do("POST", "/api/v1/me/app-passwords", fmt.Sprintf(`{"name":"n%d","password":"correct horse battery"}`, i), "X-Forwarded-For", ip), 201)
	}
}

// Whoever has the password and sends wrong codes without end keeps its owner out neither at home nor with a
// recovery code.
func TestWrongCodesElsewhereDoNotShutTheOwnerOut(t *testing.T) {
	c := behindProxy(t)
	c.setup()
	secret, recovery := enableTOTP(t, c, "correct horse battery")
	in := func(ip, code string) int {
		return c.anon().do("POST", "/api/v1/auth/login", fmt.Sprintf(`{"login":"alice","password":"correct horse battery","code":%q}`, code), "X-Forwarded-For", ip).StatusCode
	}
	const home = "192.0.2.10"
	if got := in(home, recovery[0]); got != 200 {
		t.Fatalf("at home: %d", got)
	}
	for i := range 10 {
		in(fmt.Sprintf("203.0.113.%d", i+1), "x")
		in(fmt.Sprintf("203.0.113.%d", i+1), "000000")
	}
	if got := in(home, codeFor(t, secret, 1)); got != 200 {
		t.Errorf("the right code at home: %d", got)
	}
	if got := in("198.51.100.7", recovery[1]); got != 200 {
		t.Errorf("a recovery code from a new address: %d", got)
	}
}

// Nor do wrong passwords through a stolen session keep the owner from changing theirs, at home.
func TestAStolenSessionDoesNotShutTheOwnerOut(t *testing.T) {
	c := behindProxy(t)
	c.setup()
	const home = "192.0.2.10"
	own := c.anon()
	own.expect(own.do("POST", "/api/v1/auth/login", `{"login":"alice","password":"correct horse battery"}`, "X-Forwarded-For", home), 200)
	for i := range 40 {
		c.do("POST", "/api/v1/me/totp/start", `{"password":"a guess"}`, "X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+1))
	}
	own.expect(own.do("POST", "/api/v1/me/password", `{"current_password":"correct horse battery","new_password":"a brand new long password"}`, "X-Forwarded-For", home), 204)
}

// A zip holds each thing once, however often and however deep it was named; and a HEAD reads no file.
func TestAZipHoldsEachThingOnce(t *testing.T) {
	c := newClient(t)
	tr := makeTree(c)
	names := func(path string) map[string]int {
		r := c.expect(c.do("GET", path, ""), 200)
		z, err := zip.NewReader(bytes.NewReader(r.body), int64(len(r.body)))
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int{}
		for _, f := range z.File {
			got[f.Name]++
		}
		return got
	}
	ids := "?id=" + tr.sub + "&id=" + tr.shared + "&id=" + tr.shared + "&id=" + tr.deep
	l := c.link(tr.shared, `{"allow_download":true}`)
	for _, path := range []string{"/api/v1/zip" + ids, pub(l.Token, "/zip?id="+tr.sub+"&id="+tr.sub+"&id="+tr.inside)} {
		got := names(path)
		if len(got) < 2 {
			t.Errorf("%s: %v", path, got)
		}
		for name, n := range got {
			if n != 1 {
				t.Errorf("%s: %q is in it %d times", path, name, n)
			}
		}
	}
	r := c.expect(c.do("HEAD", "/api/v1/zip"+ids, ""), 200)
	if r.Header.Get("Content-Type") != "application/zip" || len(r.body) != 0 {
		t.Errorf("HEAD: %v", r.Header)
	}
}

// Each password of a link is hashed, in the few places signing in needs too.
func TestLinksWithPasswordsAreLimited(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	dir := c.mkdir(root, "Holiday").ID
	l := c.link(dir, `{"allow_download":true}`)
	got := atOnce(60, func(i int) int {
		if i%2 == 0 {
			return c.do("PATCH", "/api/v1/links/"+l.ID, `{"password":"secret"}`).StatusCode
		}
		return c.do("POST", "/api/v1/nodes/"+dir+"/links", `{"allow_download":true,"password":"secret"}`).StatusCode
	})
	if got[200]+got[201] > 32 || got[429] == 0 {
		t.Errorf("%v", got)
	}
	c.link(dir, `{"allow_download":true}`) // without one, nothing is in the way
}

// The codes for the app that wait are a few per account; the newest are the ones that work.
func TestFewCodesForTheAppWait(t *testing.T) {
	c := newClient(t)
	c.setup()
	var codes []string
	for range 11 {
		codes = append(codes, c.appCode(appSecret))
	}
	app := c.anon()
	app.expect(app.do("POST", "/api/v1/auth/app-token", exchange(codes[0], appSecret)), 400)
	app.expect(app.do("POST", "/api/v1/auth/app-token", exchange(codes[1], appSecret)), 200)
	app.expect(app.do("POST", "/api/v1/auth/app-token", exchange(codes[10], appSecret)), 200)
}

// An account opens so many streams and no more; one closed makes room.
func TestStreamsOfOneAccountHaveAnEnd(t *testing.T) {
	c := newClient(t)
	c.setup()
	_, bob, _ := c.addUser("bob", "")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	open := func(c *client) int {
		req, _ := http.NewRequestWithContext(ctx, "GET", c.url+"/api/v1/events", nil)
		res, err := c.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res.StatusCode
	}
	for i := range 32 {
		if got := open(c); got != 200 {
			t.Fatalf("stream %d: %d", i+1, got)
		}
	}
	if got := open(c); got != 429 {
		t.Errorf("one more: %d", got)
	}
	if got := open(bob); got != 200 {
		t.Errorf("somebody else's: %d", got)
	}
}

const lockBody = `<?xml version="1.0"?><d:lockinfo xmlns:d="DAV:"><d:lockscope><d:exclusive/></d:lockscope><d:locktype><d:write/></d:locktype><d:owner>%s</d:owner></d:lockinfo>`

// A client that locks and never unlocks fills no memory: its locks end, have a most, and say little.
func TestLocksHaveAnEnd(t *testing.T) {
	c := newClient(t)
	c.setup()
	user, secret, _ := c.appPassword("laptop")
	d := davClient{t: t, url: c.url, user: user, pass: secret}
	res, body := d.do("LOCK", "/first.txt", fmt.Sprintf(lockBody, "me"), "Timeout", "Infinite, Second-4100000000")
	if res.StatusCode != 201 || !strings.Contains(body, "Second-86400") {
		t.Fatalf("a lock for good: %d %s", res.StatusCode, body)
	}
	token := res.Header.Get("Lock-Token")
	if res, _ := d.do("LOCK", "/long.txt", fmt.Sprintf(lockBody, strings.Repeat("x", 100<<10))); res.StatusCode < 400 {
		t.Errorf("a lock with 100 KB of owner: %d", res.StatusCode)
	}
	refused := 0
	for i := range 520 {
		if res, _ := d.do("LOCK", fmt.Sprintf("/f%d.txt", i), fmt.Sprintf(lockBody, "me"), "Timeout", "Second-3600"); res.StatusCode == 423 {
			refused++
		}
	}
	if refused != 9 { // 512 in all, the first among them
		t.Errorf("%d of 520 refused", refused)
	}
	// What a lock does still works with so many: a write without one, and the lock's own end.
	d.expect(201, "PUT", "/another.txt", "words")
	d.expect(423, "PUT", "/first.txt", "words")
	d.expect(204, "UNLOCK", "/first.txt", "", "Lock-Token", token)
	d.expect(201, "LOCK", "/room.txt", fmt.Sprintf(lockBody, "me"))
}

// Sharing with an account says whether there is one of that name: asked as often as the search, no more. And
// twice at once makes one link.
func TestSharingWithAnAccountIsLimitedAndOnce(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	c.addUser("bob", "")
	dir := c.mkdir(root, "Holiday").ID
	var ids sync.Map
	atOnce(20, func(int) int {
		r := c.do("POST", "/api/v1/nodes/"+dir+"/shares", `{"username":"bob"}`)
		var l linkResp
		if r.StatusCode < 300 {
			r.json(&l)
			ids.Store(l.ID, true)
		}
		return r.StatusCode
	})
	n := 0
	ids.Range(func(any, any) bool { n++; return true })
	if n != 1 {
		t.Errorf("%d links for one account", n)
	}
	var album struct {
		ID string `json:"id"`
	}
	c.expect(c.do("POST", "/api/v1/albums", `{"name":"Summer"}`), 201).json(&album)
	var asked atomic.Int32
	for i := range 80 {
		path := "/api/v1/nodes/" + dir + "/shares"
		if i%2 == 0 {
			path = "/api/v1/albums/" + album.ID + "/members"
		}
		if r := c.do("POST", path, fmt.Sprintf(`{"username":"nobody%d"}`, i)); r.StatusCode != 429 {
			asked.Add(1)
		}
	}
	if asked.Load() > 40 {
		t.Errorf("%d of 80 names asked for", asked.Load())
	}
}

// Every encrypted backup turned on is one more at the place, and takes 64 MB while it is made.
func TestTurningBackupsOnIsLimited(t *testing.T) {
	dir := t.TempDir()
	srv := newServerWith(t, func(c *config.Config) { c.BackupTargets = []config.BackupTarget{{Name: "disk", Spec: dir}} })
	c := (&client{t: t, url: srv.URL}).anon()
	c.setup()
	c.expect(c.do("PUT", "/api/v1/me/backup", fmt.Sprintf(`{"target":"disk","passphrase":%q}`, strings.Repeat("x", 2000))), 400)
	got := map[int]int{}
	for range 25 {
		got[c.do("PUT", "/api/v1/me/backup", `{"target":"disk","passphrase":"a long passphrase"}`).StatusCode]++
	}
	if got[204] < 10 || got[429] < 5 {
		t.Errorf("%v", got)
	}
}

// One copy named twice is compared, and goes, once.
func TestACopyNamedTwiceGoesOnce(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	keep, extra := c.tusUpload(root, "a.txt", "the same"), c.tusUpload(root, "b.txt", "the same")
	item := fmt.Sprintf(`{"id":%q,"rev":%s}`, extra, strings.Trim(c.rev(extra), `"`))
	var out struct {
		Trashed []string `json:"trashed"`
		Refused []any    `json:"refused"`
	}
	c.expect(c.do("POST", "/api/v1/me/duplicates/clean", fmt.Sprintf(`{"groups":[{"keep":%q,"remove":[%s,%s]}]}`, keep, item, item)), 200).json(&out)
	if len(out.Trashed) != 1 || len(out.Refused) != 0 {
		t.Errorf("%+v", out)
	}
}

func (c *client) trash(id string) {
	c.t.Helper()
	c.expect(c.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", c.rev(id)), 204)
}

func (c *client) says(path, word string) bool {
	c.t.Helper()
	return strings.Contains(string(c.expect(c.do("GET", path, ""), 200).body), word)
}

// What its owner deleted from a folder before it was shared, or before it was moved into a shared one, is not
// for the people in it: not its name, not its picture, and they do not bring it back.
func TestWhatWasDeletedBeforeSharingStaysTheOwners(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	_, m, _ := owner.addUser("member", "")
	work := owner.mkdir(root, "Work")
	deep := owner.mkdir(work.ID, "Deep")
	before, beforeDeep := owner.tusUpload(work.ID, "salary.txt", "private"), owner.tusUpload(deep.ID, "wages.txt", "private")
	inFolder := owner.mkdir(work.ID, "Old")
	inside := owner.tusUpload(inFolder.ID, "bonus.txt", "private")
	later := owner.tusUpload(work.ID, "plan.txt", "for all")
	owner.trash(before)
	owner.trash(beforeDeep)
	owner.trash(inFolder.ID)
	time.Sleep(5 * time.Millisecond)
	owner.expect(owner.do("POST", "/api/v1/nodes/"+work.ID+"/members", `{"username":"member"}`), 204)
	time.Sleep(5 * time.Millisecond)
	owner.trash(later)

	list := "/api/v1/nodes/" + work.ID + "/trash"
	if !m.says(list, "plan.txt") || !owner.says(list, "salary.txt") {
		t.Error("what there was to see is not there")
	}
	hidden := func(name, id string) {
		t.Helper()
		if m.says(list, name) {
			t.Errorf("%s is in the list", name)
		}
		m.expect(m.do("POST", "/api/v1/trash/"+id+"/restore", ""), 404)
		m.expect(m.do("GET", "/api/v1/trash/"+id+"/thumbnail", ""), 404)
		m.expect(m.do("POST", "/api/v1/trash/restore", `{"ids":["`+id+`"]}`), 200)
		m.expect(m.do("GET", "/api/v1/nodes/"+id+"/content", ""), 404)
	}
	hidden("salary.txt", before)
	hidden("wages.txt", beforeDeep)
	hidden("Old", inFolder.ID)
	hidden("bonus.txt", inside)

	// A folder of the owner's that comes into the shared one later, with what was deleted from it.
	mine := owner.mkdir(root, "Mine")
	diary := owner.tusUpload(mine.ID, "diary.txt", "private")
	owner.trash(diary)
	time.Sleep(5 * time.Millisecond)
	owner.expect(owner.do("PATCH", "/api/v1/nodes/"+mine.ID, `{"parent_id":"`+deep.ID+`"}`, "If-Match", owner.rev(mine.ID)), 200)
	hidden("diary.txt", diary)
	time.Sleep(5 * time.Millisecond)
	// From then on it is one of the shared folders, under another name too.
	note := owner.tusUpload(mine.ID, "note.txt", "for all")
	owner.trash(note)
	owner.expect(owner.do("PATCH", "/api/v1/nodes/"+mine.ID, `{"name":"Ours"}`, "If-Match", owner.rev(mine.ID)), 200)
	if !m.says(list, "note.txt") {
		t.Error("what was deleted there since is not in the list")
	}
	m.expect(m.do("POST", "/api/v1/trash/"+note+"/restore", ""), 200)
	// And the owner brings back what is theirs.
	owner.expect(owner.do("POST", "/api/v1/trash/"+before+"/restore", ""), 200)
}

func TestWhoMayNotDeleteSeesNothingDeleted(t *testing.T) {
	e := newShared(t)
	e.owner.expect(e.owner.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":true,"can_change":true,"can_delete":false}`), 204)
	e.owner.trash(e.inside)
	e.member.expect(e.member.do("GET", "/api/v1/nodes/"+e.folder.ID+"/trash", ""), 403)
	e.member.expect(e.member.do("GET", "/api/v1/trash/"+e.inside+"/thumbnail", ""), 403)
	if !e.owner.says("/api/v1/nodes/"+e.folder.ID+"/trash", "plan.txt") {
		t.Error("nor does the owner")
	}
}

func TestALinkThatRanOutIsNotListedForThePerson(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	_, m, _ := owner.addUser("member", "")
	id := owner.tusUpload(root, "report.txt", "text")
	var l struct{ ID, Token string }
	owner.expect(owner.do("POST", "/api/v1/nodes/"+id+"/shares", `{"username":"member"}`), 201).json(&l)
	if !m.says("/api/v1/shared-with-me", "report.txt") {
		t.Fatal("not listed")
	}
	// A password says nothing before it, and this list would: there is none for a person who signs in.
	owner.expect(owner.do("PATCH", "/api/v1/links/"+l.ID, `{"password":"correct horse"}`), 400)
	owner.expect(owner.do("PATCH", "/api/v1/links/"+l.ID, `{"password":""}`), 200)
	owner.expect(owner.do("PATCH", "/api/v1/links/"+l.ID, `{"max_downloads":1}`), 200)
	if !m.says("/api/v1/shared-with-me", "report.txt") {
		t.Error("not listed with a download left")
	}
	m.expect(m.do("GET", "/api/v1/public/"+l.Token+"/nodes/"+id+"/content", ""), 200)
	if m.says("/api/v1/shared-with-me", "report.txt") {
		t.Error("listed with no download left")
	}
	soon := time.Now().Add(50 * time.Millisecond).UnixMilli()
	owner.expect(owner.do("PATCH", "/api/v1/links/"+l.ID, fmt.Sprintf(`{"max_downloads":null,"expires_at":%d}`, soon)), 200)
	time.Sleep(80 * time.Millisecond)
	if m.says("/api/v1/shared-with-me", "report.txt") {
		t.Error("listed after its time")
	}
}

func TestAChoiceAboutAFolderInTheTrashTellsNothing(t *testing.T) {
	e := newShared(t)
	m := e.member
	choose := func(want int) {
		t.Helper()
		for _, of := range []string{"in-my-files", "in-photos"} {
			m.expect(m.do("PUT", "/api/v1/shared/"+e.folder.ID+"/"+of, `{"on":true}`), want)
		}
	}
	choose(204)
	e.owner.trash(e.folder.ID)
	choose(404)
}
