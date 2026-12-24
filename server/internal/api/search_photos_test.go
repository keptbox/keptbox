package api_test

import (
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

// Asked for one kind, the words inside files are looked for past the first fifty with them: documents that have
// the word more often hid every other file (2026-12-23, the search in Photos).
func TestSearchForOneKindReachesPastTheOthers(t *testing.T) {
	srv, d := newServerDrive(t, nil)
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	for i := range 60 {
		c.tusUpload(root, fmt.Sprintf("note-%d.txt", i), "swordfish swordfish swordfish")
	}
	last := c.tusUpload(root, "one.md", "swordfish "+strings.Repeat("and many other words ", 60))
	var got struct {
		Items  []struct{ ID string }
		Inside []struct{ Node struct{ ID, Name string } }
	}
	ask := func(q string) int {
		t.Helper()
		got.Items, got.Inside = nil, nil
		c.expect(c.do("GET", "/api/v1/search?"+q, ""), 200).json(&got)
		return len(got.Inside)
	}
	for n := 1; n > 0; {
		var err error
		if n, err = d.IndexPending(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if n := ask("q=swordfish&limit=500"); n != 61 {
		t.Fatalf("%d of 61", n)
	}
	if ask("q=swordfish&ext=md") != 1 || got.Inside[0].Node.ID != last {
		t.Fatalf("%+v", got.Inside)
	}
	if n := ask("q=swordfish"); n != 50 {
		t.Fatalf("%d without a limit", n)
	}
	if n := ask("q=swordfish&ext=txt&limit=7"); n != 7 {
		t.Fatalf("%d, not 7", n)
	}
	if ask("q=note&limit=80"); len(got.Items) != 60 {
		t.Fatalf("%d names", len(got.Items))
	}
	for _, bad := range []string{"501", "-1", "x"} {
		c.expect(c.do("GET", "/api/v1/search?q=note&limit="+bad, ""), 400)
	}
}
