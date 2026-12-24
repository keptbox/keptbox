package api_test

import (
	"fmt"
	"testing"
)

type arrivalsAnswer struct {
	Arrivals *struct {
		Files   int
		At, To  int64
		Folders []struct {
			ID, Name string
			Files    int
		}
	}
}

func TestArrivalsThroughAnUploadLink(t *testing.T) {
	owner := newClient(t)
	root := owner.setup()
	_, bob, _ := owner.addUser("bob", "")
	box := owner.mkdir(root, "Wedding")
	l := owner.link(box.ID, `{"allow_upload":true}`)
	get := func(who *client) (got arrivalsAnswer) {
		t.Helper()
		who.expect(who.do("GET", "/api/v1/me/arrivals", ""), 200).json(&got)
		return got
	}
	visitor := owner.anon()
	send := func(who *client, name string) {
		t.Helper()
		r := who.expect(who.do("POST", pub(l.Token, "/uploads"), "", "Tus-Resumable", "1.0.0", "Upload-Length", "5", "Upload-Metadata", meta("filename", name)), 201)
		if a := get(owner).Arrivals; a != nil && name == "one.jpg" {
			t.Fatalf("still on its way: %+v", a)
		}
		who.expect(who.do("PATCH", r.Header.Get("Location"), "hello", "Tus-Resumable", "1.0.0", "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0"), 204)
	}
	owner.tusUpload(box.ID, "mine.txt", "by hand")
	if a := get(owner).Arrivals; a != nil {
		t.Fatalf("by hand: %+v", a)
	}
	send(visitor, "one.jpg")
	send(visitor, "two.jpg")
	a := get(owner).Arrivals
	if a == nil || a.Files != 2 || len(a.Folders) != 1 || a.Folders[0].ID != box.ID || a.Folders[0].Name != "Wedding" {
		t.Fatalf("%+v", a)
	}

	// Nobody else hears of it, and nobody else puts it away.
	visitor.expect(visitor.do("GET", "/api/v1/me/arrivals", ""), 401)
	visitor.expect(visitor.do("POST", "/api/v1/me/arrivals/seen", `{"to":1}`), 401)
	seen := fmt.Sprintf(`{"to":%d}`, a.To)
	bob.expect(bob.do("POST", "/api/v1/me/arrivals/seen", seen), 204)
	if get(bob).Arrivals != nil || get(owner).Arrivals == nil {
		t.Fatal("someone else's")
	}
	for _, bad := range []string{`{}`, `{"to":0}`, `{"to":-5}`, `{"to":"x"}`} {
		owner.expect(owner.do("POST", "/api/v1/me/arrivals/seen", bad), 400)
	}
	owner.expect(owner.do("POST", "/api/v1/me/arrivals/seen", seen), 204)
	if a := get(owner).Arrivals; a != nil {
		t.Fatalf("seen: %+v", a)
	}
	send(visitor, "three.jpg")
	if a := get(owner).Arrivals; a == nil || a.Files != 1 {
		t.Fatalf("%+v", a)
	}
}
