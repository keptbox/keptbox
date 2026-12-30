package api_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/config"
)

type workNow struct {
	ID        string
	Kind      string
	State     string
	Items     int
	ParentID  string `json:"parent_id"`
	Folder    string
	Went      int
	Refused   int
	Code      string
	Files     int
	DoneFiles int `json:"done_files"`
	Bytes     int
	DoneBytes int `json:"done_bytes"`
}

type workAnswer struct {
	Work          workNow
	Moved, Copied []node
	Refused       []struct{ ID, Code string }
}

func (c *client) works() []workNow {
	c.t.Helper()
	var got struct{ Items []workNow }
	c.expect(c.do("GET", "/api/v1/me/work", ""), 200).json(&got)
	return got.Items
}

// over waits until a work is over and answers how it ended.
func (c *client) over(id string) (a workAnswer) {
	c.t.Helper()
	for range 500 {
		a = workAnswer{}
		c.expect(c.do("GET", "/api/v1/me/work/"+id, ""), 200).json(&a)
		if a.Work.State != "running" {
			return a
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.t.Fatalf("never over: %+v", a.Work)
	return a
}

func (c *client) namesIn(id string) (out []string) {
	c.t.Helper()
	var got struct{ Items []node }
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/children", ""), 200).json(&got)
	for _, n := range got.Items {
		out = append(out, n.Name)
	}
	return out
}

// held has works wait before they begin, and answers the function that lets them go on.
func held(t *testing.T) (go_ func()) {
	wait := make(chan struct{})
	api.OnWork(t, func(ctx context.Context) {
		select {
		case <-wait:
		case <-ctx.Done():
		}
	})
	api.Moment(t, 50*time.Millisecond)
	return func() { close(wait) }
}

func TestALongMoveGoesOnByItself(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	to := c.mkdir(root, "Films")
	a, b := c.tusUpload(root, "a.txt", "aaa"), c.tusUpload(root, "b.txt", "bbb")
	goOn := held(t)
	var asked workAnswer
	body := fmt.Sprintf(`{"parent_id":%q,"background":true,"items":[{"id":%q,"rev":%d},{"id":%q,"rev":99}]}`, to.ID, a, 1, b)
	c.expect(c.do("POST", "/api/v1/nodes/move", body), 202).json(&asked)
	if w := asked.Work; w.Kind != "move" || w.State != "running" || w.Items != 2 || w.Folder != "Films" || w.ParentID != to.ID {
		t.Fatalf("asked: %+v", w)
	}
	if all := c.works(); len(all) != 1 || all[0].ID != asked.Work.ID || all[0].State != "running" {
		t.Fatalf("going: %+v", all)
	}
	goOn()
	end := c.over(asked.Work.ID)
	if end.Work.State != "done" || end.Work.Went != 1 || end.Work.Refused != 1 || len(end.Moved) != 1 || end.Moved[0].ID != a {
		t.Fatalf("over: %+v", end)
	}
	if len(end.Refused) != 1 || end.Refused[0].ID != b || end.Refused[0].Code == "" {
		t.Fatalf("refused: %+v", end.Refused)
	}
	if got := c.namesIn(to.ID); len(got) != 1 || got[0] != "a.txt" {
		t.Fatalf("in the folder: %v", got)
	}
	if all := c.works(); len(all) != 1 || all[0].State != "done" {
		t.Fatalf("still told of after its end: %+v", all)
	}
}

// What is over in a moment is answered as without "background", and so is what fails.
func TestAShortWorkIsAnsweredAtOnce(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	to := c.mkdir(root, "Films")
	a := c.tusUpload(root, "a.txt", "aaa")
	for _, how := range []string{`true`, `false`} {
		var got workAnswer
		c.expect(c.do("POST", "/api/v1/nodes/copy", fmt.Sprintf(`{"parent_id":%q,"background":%s,"ids":[%q,"01J00000000000000000000000"]}`, to.ID, how, a)), 200).json(&got)
		if len(got.Copied) != 1 || got.Copied[0].ID == a || len(got.Refused) != 1 || got.Refused[0].Code != "not_found" {
			t.Fatalf("copied: %+v", got)
		}
	}
	if got := c.namesIn(to.ID); len(got) != 2 {
		t.Fatalf("in the folder: %v", got)
	}
	c.expect(c.do("POST", "/api/v1/nodes/copy", fmt.Sprintf(`{"parent_id":"01J00000000000000000000000","background":true,"ids":[%q]}`, a)), 404)
	c.expect(c.do("POST", "/api/v1/nodes/copy", fmt.Sprintf(`{"background":true,"ids":[%q]}`, a)), 400)
}

func TestACopySaysHowFarItIsAndCanBeStopped(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	box, to := c.mkdir(root, "Box"), c.mkdir(root, "Copies")
	c.tusUpload(box.ID, "a.txt", "aaaa")
	c.tusUpload(box.ID, "b.txt", "bb")
	body := fmt.Sprintf(`{"parent_id":%q,"background":true,"ids":[%q]}`, to.ID, box.ID)
	goOn := held(t)
	var asked workAnswer
	c.expect(c.do("POST", "/api/v1/nodes/copy", body), 202).json(&asked)
	c.expect(c.do("DELETE", "/api/v1/me/work/"+asked.Work.ID, ""), 204)
	if end := c.over(asked.Work.ID); end.Work.State != "stopped" || end.Work.Went != 0 || len(end.Refused) != 0 || end.Work.Code != "" {
		t.Fatalf("stopped: %+v", end)
	}
	if got := c.namesIn(to.ID); len(got) != 0 {
		t.Fatalf("copied all the same: %v", got)
	}
	c.expect(c.do("POST", "/api/v1/nodes/copy", body), 202).json(&asked)
	goOn()
	if w := c.over(asked.Work.ID).Work; w.State != "done" || w.Files != 2 || w.DoneFiles != 2 || w.Bytes != 6 || w.DoneBytes != 6 || w.Went != 1 {
		t.Fatalf("over: %+v", w)
	}
}

// A folder that could not be copied whole does not stay as if it were, nor takes room in the trash, and why is said.
func TestAHalfCopyIsNotLeftBehind(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	var data string
	srv := newServerWith(t, func(c *config.Config) { data = c.DataDir })
	c := &client{t: t, url: srv.URL, c: newClient(t).c}
	root := c.setup()
	box, to := c.mkdir(root, "Box"), c.mkdir(root, "Copies")
	c.tusUpload(box.ID, "a.txt", "aaaa")
	c.tusUpload(box.ID, "b.txt", "bb")
	if err := os.Chmod(filepath.Join(data, "files", "alice", "Box", "b.txt"), 0); err != nil {
		t.Fatal(err)
	}
	var got workAnswer
	c.expect(c.do("POST", "/api/v1/nodes/copy", fmt.Sprintf(`{"parent_id":%q,"background":true,"ids":[%q]}`, to.ID, box.ID)), 200).json(&got)
	if len(got.Copied) != 0 || len(got.Refused) != 1 || got.Refused[0].ID != box.ID {
		t.Fatalf("%+v", got)
	}
	if names := c.namesIn(to.ID); len(names) != 0 {
		t.Fatalf("left behind: %v", names)
	}
	if body := string(c.expect(c.do("GET", "/api/v1/trash", ""), 200).body); strings.Contains(body, `"Box"`) {
		t.Fatalf("the trash: %s", body)
	}
}

func TestAWorkIsItsOwnersAlone(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	u, bob, bobRoot := c.addUser("bob", "")
	f := bob.tusUpload(bobRoot, "b.txt", "bbb")
	to := bob.mkdir(bobRoot, "There")
	held(t)
	var asked workAnswer
	bob.expect(bob.do("POST", "/api/v1/nodes/copy", fmt.Sprintf(`{"parent_id":%q,"background":true,"ids":[%q]}`, to.ID, f)), 202).json(&asked)
	c.expect(c.do("GET", "/api/v1/me/work/"+asked.Work.ID, ""), 404)
	c.expect(c.do("DELETE", "/api/v1/me/work/"+asked.Work.ID, ""), 404)
	if all := c.works(); len(all) != 0 {
		t.Fatalf("%+v", all)
	}
	// Into somebody else's folder: refused, and its name is not told.
	var other workAnswer
	r := c.do("POST", "/api/v1/nodes/move", fmt.Sprintf(`{"parent_id":%q,"background":true,"items":[{"id":%q,"rev":1}]}`, to.ID, root))
	if c.expect(r, 202).json(&other); other.Work.Folder != "" {
		t.Fatalf("told the name: %+v", other.Work)
	}
	// Bob's account goes, and with it what was going on for it.
	c.expect(c.do("DELETE", "/api/v1/admin/users/"+u.ID, `{"confirm":"bob","own_password":"correct horse battery"}`), 204)
	bob.expect(bob.do("GET", "/api/v1/me/work", ""), 401)
	c.expect(c.do("DELETE", "/api/v1/me/work/"+other.Work.ID, ""), 204)
	c.over(other.Work.ID)
}

// Out of a shared folder and into it, as one copy alone.
func TestManyCopiedAcrossASharedFolder(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	var me struct {
		RootID string `json:"root_id"`
	}
	m.expect(m.do("GET", "/api/v1/me", ""), 200).json(&me)
	set := func(rights string) {
		o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member",`+rights+`}`), 204)
	}
	set(`"can_add":false,"can_change":false,"can_delete":false`)
	var got workAnswer
	m.expect(m.do("POST", "/api/v1/nodes/copy", fmt.Sprintf(`{"parent_id":%q,"ids":[%q,%q]}`, me.RootID, e.inside, e.private)), 200).json(&got)
	if len(got.Copied) != 1 || got.Copied[0].Name != "plan.txt" || len(got.Refused) != 1 || got.Refused[0].ID != e.private {
		t.Fatalf("%+v", got)
	}
	own := got.Copied[0].ID
	into := fmt.Sprintf(`{"parent_id":%q,"background":true,"ids":[%q]}`, e.sub.ID, own)
	m.expect(m.do("POST", "/api/v1/nodes/copy", into), 403)
	set(`"can_add":true,"can_change":false,"can_delete":false`)
	m.expect(m.do("POST", "/api/v1/nodes/copy", into), 200)
	e.stranger.expect(e.stranger.do("POST", "/api/v1/nodes/copy", into), 404)
}

// A fault in a work ends that work, not the server.
func TestAFaultInAWork(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	a := c.tusUpload(root, "a.txt", "aaa")
	api.Moment(t, time.Millisecond)
	api.OnWork(t, func(context.Context) { time.Sleep(50 * time.Millisecond); panic("a fault") })
	var asked workAnswer
	c.expect(c.do("POST", "/api/v1/nodes/copy", fmt.Sprintf(`{"parent_id":%q,"background":true,"ids":[%q]}`, root, a)), 202).json(&asked)
	if end := c.over(asked.Work.ID).Work; end.State != "failed" || end.Code != "internal" {
		t.Fatalf("%+v", end)
	}
}

// Between asking and the turn of a copy the right to add there can be taken back.
func TestARightTakenBackWhileACopyWaits(t *testing.T) {
	e := newShared(t)
	o, m := e.owner, e.member
	var me struct {
		RootID string `json:"root_id"`
	}
	m.expect(m.do("GET", "/api/v1/me", ""), 200).json(&me)
	own := m.tusUpload(me.RootID, "own.txt", "own")
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":true}`), 204)
	before := len(o.namesIn(e.sub.ID))
	goOn := held(t)
	var asked workAnswer
	m.expect(m.do("POST", "/api/v1/nodes/copy", fmt.Sprintf(`{"parent_id":%q,"background":true,"ids":[%q]}`, e.sub.ID, own)), 202).json(&asked)
	o.expect(o.do("POST", "/api/v1/nodes/"+e.folder.ID+"/members", `{"username":"member","can_add":false}`), 204)
	goOn()
	end := m.over(asked.Work.ID)
	if len(end.Copied) != 0 || len(end.Refused) != 1 || end.Refused[0].Code != "not_allowed" {
		t.Fatalf("%+v", end)
	}
	if got := o.namesIn(e.sub.ID); len(got) != before {
		t.Fatalf("copied into it all the same: %v", got)
	}
}
