package api_test

import "testing"

func TestUploadChecksRevisionAtCreationAndCommit(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "note", "original")
	start := func(rev, size, target, mode string) resp {
		return c.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", size, "Upload-Metadata", meta("filename", "note", "parent_id", root, "on_conflict", mode, "replaces", target), "If-Match", rev)
	}
	patch := func(loc, offset, body string) resp {
		return c.do("PATCH", loc, body, "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", offset)
	}
	const mode = "replace_if_match"
	c.expect(start("", "1", id, mode), 428)
	c.expect(start("bad", "1", id, mode), 400)
	c.expect(start("1", "0", "another", mode), 412)
	loc := c.expect(start(`"1"`, "4", id, mode), 201).Header.Get("Location")
	c.expect(patch(loc, "0", "ab"), 204)
	winner := c.expect(start("1", "3", id, "replace"), 201).Header.Get("Location")
	c.expect(patch(winner, "0", "win"), 204)
	c.expect(patch(loc, "2", "cd"), 412)
	c.expect(start("1", "0", id, mode), 412)
	if got := string(c.expect(c.do("GET", "/api/v1/nodes/"+id+"/content", ""), 200).body); got != "win" {
		t.Fatal(got)
	}
	c.expect(start("2", "0", id, mode), 201)
	if got := c.expect(c.do("GET", "/api/v1/nodes/"+id+"/content", ""), 200).body; len(got) != 0 {
		t.Fatal(string(got))
	}
}
