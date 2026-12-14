package api_test

import (
	"fmt"
	"slices"
	"testing"
)

// K819: a big folder comes in parts, in the same order as whole, with how many it holds.
func TestFolderInParts(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	box := c.mkdir(root, "Big")
	for i := 0; i < 25; i++ {
		c.mkdir(box.ID, fmt.Sprintf("d%02d", i))
	}
	var whole struct{ Items []node }
	c.expect(c.do("GET", "/api/v1/nodes/"+box.ID+"/children", ""), 200).json(&whole)
	var got []string
	for offset := 0; ; offset += 10 {
		var part struct {
			Items []node
			Total int
		}
		c.expect(c.do("GET", fmt.Sprintf("/api/v1/nodes/%s/children?limit=10&offset=%d", box.ID, offset), ""), 200).json(&part)
		if part.Total != 25 {
			t.Fatalf("total %d", part.Total)
		}
		for _, n := range part.Items {
			got = append(got, n.Name)
		}
		if len(part.Items) < 10 {
			break
		}
	}
	var want []string
	for _, n := range whole.Items {
		want = append(want, n.Name)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("parts %v, whole %v", got, want)
	}
	for _, q := range []string{"limit=0", "limit=5001", "limit=x", "limit=5&offset=-1", "limit=5&offset=x"} {
		c.expect(c.do("GET", "/api/v1/nodes/"+box.ID+"/children?"+q, ""), 400)
	}
	_, other, _ := c.addUser("bob", "")
	other.expect(other.do("GET", "/api/v1/nodes/"+box.ID+"/children?limit=10", ""), 404)
}

// K901: a link's folder and the trash come in parts too, in the same order as whole.
func TestLinkFolderAndTrashInParts(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	box := c.mkdir(root, "Many")
	for i := 0; i < 12; i++ {
		c.mkdir(box.ID, fmt.Sprintf("d%02d", i))
	}
	l := c.link(box.ID, `{"allow_download":true}`)
	a := c.anon()
	var names []string
	for offset := 0; offset < 12; offset += 5 {
		var p struct {
			Items []struct{ Name string }
			Total int
		}
		a.expect(a.do("GET", fmt.Sprintf("/api/v1/public/%s/nodes/%s/children?offset=%d&limit=5", l.Token, box.ID, offset), ""), 200).json(&p)
		if p.Total != 12 {
			t.Fatalf("total %d", p.Total)
		}
		for _, n := range p.Items {
			names = append(names, n.Name)
		}
	}
	if len(names) != 12 || names[0] != "d00" || names[11] != "d11" {
		t.Fatalf("%v", names)
	}
	a.expect(a.do("GET", fmt.Sprintf("/api/v1/public/%s/nodes/%s/children?limit=0", l.Token, box.ID), ""), 400)
	for i := 0; i < 3; i++ {
		d := c.mkdir(root, fmt.Sprintf("bin%d", i))
		c.expect(c.do("DELETE", "/api/v1/nodes/"+d.ID, "", "If-Match", c.rev(d.ID)), 204)
	}
	var tp struct {
		Items []node
		Total int
	}
	c.expect(c.do("GET", "/api/v1/trash?limit=2", ""), 200).json(&tp)
	if tp.Total != 3 || len(tp.Items) != 2 {
		t.Fatalf("trash part: %d of %d", len(tp.Items), tp.Total)
	}
}

// K902: a folder's folders' sizes on their own, for a listing that went without; nobody else's.
func TestFolderSizesOnTheirOwn(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	box := c.mkdir(root, "Box")
	c.tusUpload(box.ID, "a.txt", "1234567")
	var got struct{ Sizes map[string]int64 }
	c.expect(c.do("GET", "/api/v1/nodes/"+root+"/folder-sizes", ""), 200).json(&got)
	if got.Sizes[box.ID] != 7 {
		t.Fatalf("%v", got.Sizes)
	}
	_, bob, _ := c.addUser("bob", "")
	bob.expect(bob.do("GET", "/api/v1/nodes/"+root+"/folder-sizes", ""), 404)
}
