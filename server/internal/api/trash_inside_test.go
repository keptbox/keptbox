package api_test

import (
	"strings"
	"testing"
)

// K815 over HTTP: inside a folder in the trash, seen, found and brought back; nobody else's.
func TestTrashInsideOverHTTP(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	box := c.mkdir(root, "Box")
	f := c.tusUpload(box.ID, "inside.txt", "INSIDE")
	c.expect(c.do("DELETE", "/api/v1/nodes/"+box.ID, "", "If-Match", c.rev(box.ID)), 204)
	if body := string(c.expect(c.do("GET", "/api/v1/trash/"+box.ID+"/children", ""), 200).body); !strings.Contains(body, "inside.txt") {
		t.Fatalf("children: %s", body)
	}
	if body := string(c.expect(c.do("GET", "/api/v1/trash/search?q=INSIDE", ""), 200).body); !strings.Contains(body, f) {
		t.Fatalf("search: %s", body)
	}
	c.expect(c.do("GET", "/api/v1/trash/"+root+"/children", ""), 400) // a live folder is not in the trash
	_, other, _ := c.addUser("bob", "")
	other.expect(other.do("GET", "/api/v1/trash/"+box.ID+"/children", ""), 404)
	other.expect(other.do("POST", "/api/v1/trash/"+f+"/restore", ""), 404)
	if body := string(other.expect(other.do("GET", "/api/v1/trash/search?q=inside", ""), 200).body); strings.Contains(body, f) {
		t.Fatalf("bob found it: %s", body)
	}
	c.expect(c.do("POST", "/api/v1/trash/"+f+"/restore", ""), 200)
	if got := string(c.expect(c.do("GET", "/api/v1/nodes/"+f+"/content", ""), 200).body); got != "INSIDE" {
		t.Fatalf("%q", got)
	}
}
