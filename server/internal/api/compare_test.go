package api_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type compared struct{ ID, State string }

func (c *client) compare(t *testing.T, known bool, of ...[2]string) []compared {
	t.Helper()
	items := []map[string]any{}
	for _, f := range of {
		items = append(items, map[string]any{"id": f[0], "sha256": hashOf(f[1]), "size": len(f[1])})
	}
	body, _ := json.Marshal(map[string]any{"items": items, "known": known})
	var out struct{ Items []compared }
	c.expect(c.do("POST", "/api/v1/files/compare", string(body)), 200).json(&out)
	return out.Items
}

// A phone deletes its own photo on this answer.
func TestCompareWithAPhone(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	_, other, otherRoot := c.addUser("other", "")
	a, b := c.tusUpload(root, "a.jpg", "a photo that is here"), c.tusUpload(root, "b.jpg", "another photo here")
	theirs := other.tusUpload(otherRoot, "theirs.jpg", "a photo of theirs")

	got := c.compare(t, true, [2]string{b, "another photo here"}, [2]string{a, "changed on the phone"}, [2]string{theirs, "a photo of theirs"}, [2]string{"../../etc/passwd", "x"}, [2]string{a, "a photo that is here"})
	want := []compared{{b, "same"}, {a, "other"}, {theirs, "gone"}, {"../../etc/passwd", "gone"}, {a, "same"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%+v", got)
	}
	// What one may not see is told apart from what is not there in no way.
	if got := c.compare(t, false, [2]string{theirs, "not what it holds"}); got[0].State != "gone" {
		t.Fatalf("%+v", got)
	}

	for what, body := range map[string]string{
		"no id":             fmt.Sprintf(`{"items":[{"sha256":%q,"size":3}]}`, hashOf("x")),
		"no sum":            fmt.Sprintf(`{"items":[{"id":%q,"size":3}]}`, a),
		"a sum in capitals": fmt.Sprintf(`{"items":[{"id":%q,"sha256":%q,"size":3}]}`, a, strings.ToUpper(hashOf("x"))),
		"no size":           fmt.Sprintf(`{"items":[{"id":%q,"sha256":%q}]}`, a, hashOf("x")),
		"too many":          `{"items":[` + strings.TrimSuffix(strings.Repeat(fmt.Sprintf(`{"id":%q,"sha256":%q,"size":3},`, a, hashOf("x")), 101), ",") + `]}`,
		"no list":           `[]`,
	} {
		if r := c.do("POST", "/api/v1/files/compare", body); r.StatusCode != 400 {
			t.Errorf("%s: %d", what, r.StatusCode)
		}
	}
	c.expect(c.do("POST", "/api/v1/files/compare", `{"items":[]}`), 200)
}
