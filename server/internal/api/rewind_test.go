package api_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A folder as it was at a date (K1137): what was there then, a changed file with the version it had, what
// is in the trash now but was there then; not what came after. Only one's own folders, only the past.
func TestAFolderIsShownAsItWasAtADate(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	kept := c.tusUpload(root, "kept.txt", "first words")
	changed := c.tusUpload(root, "changed.txt", "old")
	gone := c.tusUpload(root, "gone.txt", "bye")
	time.Sleep(20 * time.Millisecond)
	then := time.Now().UnixMilli()
	time.Sleep(20 * time.Millisecond)
	c.tusUploadReplace(root, "changed.txt", "new and longer")
	c.expect(c.do("DELETE", "/api/v1/nodes/"+gone, "", "If-Match", c.rev(gone)), 204)
	c.tusUpload(root, "later.txt", "after the date")

	var out struct {
		Items []struct {
			Node struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"node"`
			Version string `json:"version_id"`
			Size    int64  `json:"size"`
			Trashed bool   `json:"trashed"`
		} `json:"items"`
		Path []struct{ ID string } `json:"path"`
	}
	c.expect(c.do("GET", fmt.Sprintf("/api/v1/nodes/%s/at?time=%d", root, then), ""), 200).json(&out)
	var names []string
	for _, it := range out.Items {
		names = append(names, it.Node.Name)
		switch it.Node.ID {
		case changed:
			if it.Version == "" || it.Size != 3 {
				t.Fatalf("the changed file as it was: %+v", it)
			}
		case gone:
			if !it.Trashed {
				t.Fatalf("in the trash now: %+v", it)
			}
		case kept:
			if it.Version != "" || it.Size != int64(len("first words")) {
				t.Fatalf("unchanged: %+v", it)
			}
		}
	}
	if strings.Join(names, ",") != "changed.txt,gone.txt,kept.txt" {
		t.Fatalf("then: %v", names)
	}
	if len(out.Path) != 1 || out.Path[0].ID != root {
		t.Fatalf("path: %+v", out.Path)
	}
	// The version it had then can be read.
	if r := c.expect(c.do("GET", "/api/v1/nodes/"+changed+"/versions/"+out.Items[0].Version+"/content", ""), 200); string(r.body) != "old" {
		t.Fatalf("its content then: %q", r.body)
	}
	// Now, or later, is not a date to go back to; nor is nonsense.
	for _, at := range []string{fmt.Sprint(time.Now().Add(time.Hour).UnixMilli()), "0", "-5", "soon", ""} {
		c.expect(c.do("GET", "/api/v1/nodes/"+root+"/at?time="+at, ""), 400)
	}
	// Someone else's folder is not there for them, at any date.
	_, bob, _ := c.addUser("bob", "")
	bob.expect(bob.do("GET", fmt.Sprintf("/api/v1/nodes/%s/at?time=%d", root, then), ""), 404)
	// A file is not a folder to list.
	if r := c.do("GET", fmt.Sprintf("/api/v1/nodes/%s/at?time=%d", kept, then), ""); r.StatusCode < 400 {
		t.Fatalf("a file listed as a folder: %d", r.StatusCode)
	}
}

// What Rewind may go back to (K1201): from the first item, no earlier; the hours with changes counted.
func TestRewindKnowsFromWhenAndWhichHoursChanged(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	var empty struct {
		From    int64 `json:"from"`
		Changes []struct {
			At    int64 `json:"at"`
			Count int   `json:"count"`
		} `json:"changes"`
	}
	c.expect(c.do("GET", "/api/v1/me/rewind", ""), 200).json(&empty)
	if empty.From < time.Now().Add(-time.Minute).UnixMilli() {
		t.Fatalf("nothing yet: nothing to go back to: %+v", empty)
	}
	before := time.Now().UnixMilli()
	c.tusUpload(root, "a.txt", "a")
	c.tusUpload(root, "b.txt", "b")
	var got struct {
		From    int64 `json:"from"`
		Changes []struct {
			At    int64 `json:"at"`
			Count int   `json:"count"`
		} `json:"changes"`
	}
	c.expect(c.do("GET", "/api/v1/me/rewind", ""), 200).json(&got)
	if got.From < before-1000 || got.From > time.Now().UnixMilli() {
		t.Fatalf("from the first item: %d (uploads from %d)", got.From, before)
	}
	total := 0
	for _, h := range got.Changes {
		if h.At%3600000 != 0 {
			t.Fatalf("hours start on the hour: %d", h.At)
		}
		total += h.Count
	}
	if total < 2 {
		t.Fatalf("the two uploads counted: %+v", got.Changes)
	}
	// Someone else's changes are not theirs.
	_, bob, _ := c.addUser("bob", "")
	var theirs struct {
		Changes []struct{ Count int } `json:"changes"`
	}
	bob.expect(bob.do("GET", "/api/v1/me/rewind", ""), 200).json(&theirs)
	n := 0
	for _, h := range theirs.Changes {
		n += h.Count
	}
	if n >= 2 { // their own folder being made, at most
		t.Fatalf("bob sees alice's changes: %+v", theirs.Changes)
	}
}
