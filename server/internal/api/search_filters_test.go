package api_test

import (
	"slices"
	"strings"
	"testing"
)

// K7203 over HTTP: the search filters (type, ext, min_size, since_days, no_hidden), the name may be empty with a
// filter, hidden files are found unless no_hidden, and bad values are refused.
func TestSearchFiltersOverHTTP(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	box := c.mkdir(root, "Reports")
	big := c.tusUpload(box.ID, "report-big.pdf", strings.Repeat("x", 5000))
	small := c.tusUpload(box.ID, "report-small.txt", "tiny")
	dot := c.mkdir(root, ".config")
	hidden := c.tusUpload(dot.ID, "report.conf", "secret=no")
	search := func(query string) []string {
		var got struct {
			Items []struct {
				ID string `json:"id"`
			}
			Inside []struct {
				Node struct {
					ID string `json:"id"`
				} `json:"node"`
			}
		}
		c.expect(c.do("GET", "/api/v1/search?"+query, ""), 200).json(&got)
		ids := []string{}
		for _, n := range got.Items {
			ids = append(ids, n.ID)
		}
		for _, h := range got.Inside {
			ids = append(ids, "inside:"+h.Node.ID)
		}
		return ids
	}
	has := func(ids, want, not []string) {
		t.Helper()
		for _, id := range want {
			if !slices.Contains(ids, id) {
				t.Fatalf("%s missing in %v", id, ids)
			}
		}
		for _, id := range not {
			if slices.Contains(ids, id) {
				t.Fatalf("%s should not be in %v", id, ids)
			}
		}
	}
	has(search("q=report"), []string{big, small, hidden}, nil)
	has(search("q=report&no_hidden=1"), []string{big, small}, []string{hidden})
	has(search("q=report&type=documents"), []string{big, small, hidden}, []string{box.ID})
	has(search("q=report&type=images"), nil, []string{big, small, hidden, box.ID})
	has(search("type=folders"), []string{box.ID, dot.ID}, []string{big, small})
	has(search("type=folders&no_hidden=1"), []string{box.ID}, []string{dot.ID})
	has(search("min_size=4000"), []string{big}, []string{small, hidden})
	has(search("ext=.TXT,conf"), []string{small, hidden}, []string{big})
	has(search("ext=conf&no_hidden=1"), nil, []string{hidden})
	has(search("q=report&since_days=7"), []string{big, small, hidden}, nil)
	if ids := search("q="); len(ids) != 0 {
		t.Fatalf("an empty search found %v", ids)
	}
	for _, bad := range []string{"type=pictures", "ext=a/b", "ext=" + strings.Repeat("e", 17), "min_size=-1",
		"min_size=lots", "since_days=x", "ext=" + strings.Repeat("a,", 21) + "a"} {
		c.expect(c.do("GET", "/api/v1/search?q=report&"+bad, ""), 400)
	}
	_, bob, _ := c.addUser("bob", "")
	if body := string(bob.expect(bob.do("GET", "/api/v1/search?min_size=1", ""), 200).body); strings.Contains(body, big) {
		t.Fatalf("bob found alice's file: %s", body)
	}
}
