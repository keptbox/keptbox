package api_test

import (
	"encoding/json"
	"fmt"
	"testing"
)

// A program sends a file, is cut off, and sends it again, while the server is still finishing the first. With
// once, whichever ends last finds the very same file there and is that one; without it, or with other bytes, both stay.
func TestAnUploadSentTwiceIsThereOnce(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	begin := func(name, content string, more ...string) string {
		return c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(len(content)),
			"Upload-Metadata", meta(append([]string{"filename", name, "parent_id", root}, more...)...)), 201).Header.Get("Location")
	}
	end := func(loc, content string) string {
		return c.expect(c.do("PATCH", loc, content, "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream",
			"Upload-Offset", "0"), 204).Header.Get("Kept-Node-Id")
	}
	names := func() (all []string) {
		var page struct{ Items []node }
		if err := json.Unmarshal(c.expect(c.do("GET", "/api/v1/nodes/"+root+"/children", ""), 200).body, &page); err != nil {
			t.Fatal(err)
		}
		for _, n := range page.Items {
			all = append(all, n.Name)
		}
		return
	}

	first, again := begin("a.txt", "same", "once", "1"), begin("a.txt", "same", "once", "1")
	id := end(again, "same")
	if got := end(first, "same"); got != id {
		t.Fatalf("another file: %s, not %s", got, id)
	}
	if got := names(); len(got) != 1 {
		t.Fatalf("there twice: %v", got)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+id+"/content", ""), 200)
	c.expect(c.do("HEAD", first, "", "Tus-Resumable", "1.0.0"), 404) // and nothing of it is left waiting
	if got := end(begin("a.txt", "else", "once", "1"), "else"); got == id {
		t.Fatal("other bytes were lost")
	}
	end(begin("a.txt", "same"), "same") // asked for a copy: a copy
	if got := names(); len(got) != 3 {
		t.Fatalf("%v", got)
	}
	// An empty file is there at once.
	c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "0", "Upload-Metadata", meta("filename", "e", "parent_id", root, "once", "1")), 201)
	c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "0", "Upload-Metadata", meta("filename", "e", "parent_id", root, "once", "1")), 201)
	if got := names(); len(got) != 4 {
		t.Fatalf("an empty file twice: %v", got)
	}
	c.expect(c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", "1", "Upload-Metadata", meta("filename", "x", "parent_id", root, "once", "yes")), 400)
}
