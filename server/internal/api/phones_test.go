package api_test

import (
	"fmt"
	"strings"
	"testing"
)

type phoneItem struct {
	ID, Name  string
	Folders   []map[string]any
	UpdatedAt int64 `json:"updated_at"`
}

func (c *client) phones() []phoneItem {
	c.t.Helper()
	var out struct{ Items []phoneItem }
	c.expect(c.do("GET", "/api/v1/me/phones", ""), 200).json(&out)
	return out.Items
}

// What a phone backs up is kept for the next one (ADR 0110): each person's own, in the app's words.
func TestPhones(t *testing.T) {
	c := newClient(t)
	c.setup()
	_, eve, _ := c.addUser("eve", "")
	if got := c.phones(); len(got) != 0 {
		t.Fatalf("at first: %+v", got)
	}
	put := func(who *client, id, body string, want int) {
		t.Helper()
		who.expect(who.do("PUT", "/api/v1/me/phones/"+id, body), want)
	}
	put(c, "phone-one", `{"name":"Pixel 9","folders":[{"name":"Signal","dest":"Phone/Signal","later":{"x":[1]}}]}`, 204)
	put(c, "phone-one", `{"name":"Pixel 9 ","folders":[{"name":"Signal","dest":"Phone/Signal","later":{"x":[1]}},{"name":"Çizimler"}]}`, 204)
	got := c.phones()
	if len(got) != 1 || got[0].Name != "Pixel 9" || len(got[0].Folders) != 2 || got[0].Folders[1]["name"] != "Çizimler" || got[0].UpdatedAt == 0 {
		t.Fatalf("kept: %+v", got)
	}
	if fmt.Sprint(got[0].Folders[0]["later"]) != "map[x:[1]]" {
		t.Errorf("what this server does not know is kept too, for a newer app: %v", got[0].Folders[0])
	}

	// Another person sees nothing of it, and with the same id has one of their own.
	put(eve, "phone-one", `{"name":"Eve's","folders":[]}`, 204)
	eve.expect(eve.do("DELETE", "/api/v1/me/phones/phone-one", ""), 204)
	eve.expect(eve.do("DELETE", "/api/v1/me/phones/phone-one", ""), 404)
	if len(eve.phones()) != 0 || len(c.phones()) != 1 {
		t.Fatalf("eve reached another's: %+v", c.phones())
	}

	for _, body := range []string{``, `{}`, `{"name":"x"}`, `{"name":"  ","folders":[]}`, `{"name":"x","folders":["a"]}`, `{"name":"x","folders":{}}`,
		`{"name":"` + strings.Repeat("ş", 101) + `","folders":[]}`, `{"name":"x","folders":[` + strings.Repeat(`{},`, 200) + `{}]}`,
		`{"name":"x","folders":[{"a":"` + strings.Repeat("x", 257<<10) + `"}]}`} {
		put(c, "phone-two", body, 400)
	}
	put(c, "short", `{"name":"x","folders":[]}`, 400)
	if len(c.phones()) != 1 {
		t.Fatalf("a refused one was kept: %+v", c.phones())
	}

	// The one that writes stays, whatever the number; the oldest go.
	for i := range 25 {
		put(c, fmt.Sprintf("phone-%04d", i), `{"name":"x","folders":[]}`, 204)
	}
	if got = c.phones(); len(got) != 20 {
		t.Fatalf("%d kept", len(got))
	}
	for _, p := range got {
		if p.ID == "phone-one" || p.ID == "phone-0000" {
			t.Errorf("%s is among the oldest and stayed", p.ID)
		}
	}
	c.expect(c.do("DELETE", "/api/v1/me/phones/phone-0024", ""), 204)
	if len(c.phones()) != 19 {
		t.Error("one was forgotten, not one gone")
	}
}
