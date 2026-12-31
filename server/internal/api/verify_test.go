package api_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func hashOf(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

type verified struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	ID     string `json:"id"`
}

func (c *client) verify(t *testing.T, contents ...string) []verified {
	t.Helper()
	items := []map[string]any{}
	for _, content := range contents {
		items = append(items, map[string]any{"sha256": hashOf(content), "size": len(content)})
	}
	body, _ := json.Marshal(map[string]any{"items": items})
	var out struct{ Items []verified }
	c.expect(c.do("POST", "/api/v1/files/verify", string(body)), 200).json(&out)
	return out.Items
}

// A phone deletes its own copy on this answer, so every way of saying yes wrongly is tried.
func TestVerifyContents(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	_, other, otherRoot := c.addUser("other", "")

	here := c.tusUpload(root, "here.jpg", "a photo that is here")
	if got := c.verify(t, "a photo that is here"); len(got) != 1 || got[0].ID != here || got[0].SHA256 != hashOf("a photo that is here") {
		t.Fatalf("a file that is there: %+v; node: %s", got, c.expect(c.do("GET", "/api/v1/nodes/"+here, ""), 200).body)
	}

	t.Run("something never sent", func(t *testing.T) {
		if got := c.verify(t, "never sent"); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
	})

	t.Run("the same hash with another size", func(t *testing.T) {
		body := fmt.Sprintf(`{"items":[{"sha256":%q,"size":%d}]}`, hashOf("a photo that is here"), len("a photo that is here")+1)
		if got := c.expect(c.do("POST", "/api/v1/files/verify", body), 200).body; strings.Contains(string(got), here) {
			t.Fatalf("a size that differs counted: %s", got)
		}
	})

	t.Run("in the trash", func(t *testing.T) {
		gone := c.tusUpload(root, "gone.jpg", "a photo in the trash")
		c.expect(c.do("DELETE", "/api/v1/nodes/"+gone, "", "If-Match", `"1"`), 204)
		if got := c.verify(t, "a photo in the trash"); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
	})

	t.Run("inside a folder in the trash", func(t *testing.T) {
		folder := c.mkdir(root, "Old").ID
		c.tusUpload(folder, "inside.jpg", "a photo in a trashed folder")
		if got := c.verify(t, "a photo in a trashed folder"); len(got) != 1 {
			t.Fatalf("before: %+v", got)
		}
		c.expect(c.do("DELETE", "/api/v1/nodes/"+folder, "", "If-Match", `"1"`), 204)
		if got := c.verify(t, "a photo in a trashed folder"); len(got) != 0 {
			t.Fatalf("after: %+v", got)
		}
	})

	t.Run("one copy trashed and another live still counts, and names the live one", func(t *testing.T) {
		a := c.tusUpload(root, "a.jpg", "two copies")
		b := c.tusUpload(root, "b.jpg", "two copies")
		c.expect(c.do("DELETE", "/api/v1/nodes/"+a, "", "If-Match", `"1"`), 204)
		if got := c.verify(t, "two copies"); len(got) != 1 || got[0].ID != b {
			t.Fatalf("%+v (live is %s)", got, b)
		}
	})

	t.Run("two live copies are one answer", func(t *testing.T) {
		c.tusUpload(root, "c.jpg", "two live copies")
		c.tusUpload(root, "d.jpg", "two live copies")
		if got := c.verify(t, "two live copies"); len(got) != 1 {
			t.Fatalf("%+v", got)
		}
	})

	t.Run("someone else's", func(t *testing.T) {
		other.tusUpload(otherRoot, "theirs.jpg", "a photo of the other person")
		if got := c.verify(t, "a photo of the other person"); len(got) != 0 {
			t.Fatalf("it says what another person has: %+v", got)
		}
	})

	t.Run("sealed in the vault", func(t *testing.T) {
		folder := c.mkdir(root, "KeptBox Vault").ID
		sealed := c.tusUpload(folder, "a.kbv", "ciphertext of a photo")
		c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
		c.expect(c.do("PUT", "/api/v1/me/vault/items/"+sealed, `{"meta":"m1"}`), 204)
		if got := c.verify(t, "ciphertext of a photo"); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
	})

	t.Run("an empty file frees nothing and proves nothing", func(t *testing.T) {
		body := fmt.Sprintf(`{"items":[{"sha256":%q,"size":0}]}`, hashOf(""))
		c.expect(c.do("POST", "/api/v1/files/verify", body), 400)
	})

	t.Run("a mixed list answers for each", func(t *testing.T) {
		got := c.verify(t, "never sent", "a photo that is here", "a photo in the trash")
		if len(got) != 1 || got[0].ID != here {
			t.Fatalf("%+v", got)
		}
	})

	t.Run("bad requests", func(t *testing.T) {
		for _, body := range []string{
			`{"items":[{"sha256":"abc","size":1}]}`,
			`{"items":[{"sha256":"` + strings.Repeat("G", 64) + `","size":1}]}`,
			`{"items":[{"sha256":"` + strings.ToUpper(hashOf("x")) + `","size":1}]}`,
			`{"items":[{"sha256":"` + hashOf("x") + `' OR 1=1 --","size":1}]}`,
			`{"items":[{"sha256":"` + hashOf("x") + `","size":-1}]}`,
			`{"items":[{"sha256":"` + hashOf("x") + `"}]}`,
			`{"nothing":1}`,
		} {
			c.expect(c.do("POST", "/api/v1/files/verify", body), 400)
		}
		many := make([]string, 101)
		for i := range many {
			many[i] = fmt.Sprintf(`{"sha256":%q,"size":1}`, hashOf(fmt.Sprint(i)))
		}
		c.expect(c.do("POST", "/api/v1/files/verify", `{"items":[`+strings.Join(many, ",")+`]}`), 400)
	})

	t.Run("signed in only", func(t *testing.T) {
		anon := c.anon()
		anon.expect(anon.do("POST", "/api/v1/files/verify", `{"items":[]}`), 401)
	})

	t.Run("an empty list is an empty answer", func(t *testing.T) {
		if got := c.expect(c.do("POST", "/api/v1/files/verify", `{"items":[]}`), 200).body; !strings.Contains(string(got), `"items":[]`) {
			t.Fatalf("%s", got)
		}
	})
}

func TestAPhoneAsksWhatItNeedNotSend(t *testing.T) {
	c := newClient(t)
	folder := c.mkdir(c.setup(), "From Immich").ID
	here := c.tusUpload(folder, "x.jpg", "a photo from elsewhere")
	got := string(c.expect(c.do("POST", "/api/v1/files/verify", fmt.Sprintf(`{"backup":true,"items":[{"sha256":%q,"size":22}]}`, hashOf("a photo from elsewhere"))), 200).body)
	if !strings.Contains(got, here) {
		t.Fatal(got)
	}
	c.expect(c.do("POST", "/api/v1/files/verify", `{"backup":true,"trashed":true,"items":[]}`), 400)
	if got := string(c.expect(c.do("POST", "/api/v1/files/sizes", `{"sizes":[22,23]}`), 200).body); !strings.Contains(got, `"sizes":[22]`) {
		t.Fatal(got)
	}
	if got := string(c.expect(c.do("POST", "/api/v1/files/sizes", `{"sizes":[]}`), 200).body); !strings.Contains(got, `"sizes":[]`) {
		t.Fatal(got)
	}
	c.expect(c.do("POST", "/api/v1/files/sizes", `{"sizes":[0]}`), 400)
	c.expect(c.do("POST", "/api/v1/files/sizes", `{"sizes":[`+strings.Repeat("1,", 500)+`1]}`), 400)
	if got := string(c.expect(c.do("POST", "/api/v1/files/gone", fmt.Sprintf(`{"ids":[%q,"no-such"]}`, here)), 200).body); !strings.Contains(got, `"gone":["no-such"]`) {
		t.Fatal(got)
	}
	if got := string(c.expect(c.do("POST", "/api/v1/files/gone", `{"ids":[]}`), 200).body); !strings.Contains(got, `"gone":[]`) {
		t.Fatal(got)
	}
	if strings.Contains(string(c.expect(c.do("POST", "/api/v1/files/gone", `{"ids":["no-such"]}`), 200).body), "never") {
		t.Fatal("not asked for")
	}
	trashed := c.tusUpload(folder, "y.jpg", "another photo")
	c.expect(c.do("DELETE", "/api/v1/nodes/"+trashed, "", "If-Match", `"1"`), 204)
	if got := string(c.expect(c.do("POST", "/api/v1/files/gone", fmt.Sprintf(`{"never":true,"ids":[%q,"no-such",%q]}`, here, trashed)), 200).body); !strings.Contains(got, `"never":["no-such"]`) || !strings.Contains(got, fmt.Sprintf(`"gone":["no-such",%q]`, trashed)) {
		t.Fatal(got)
	}
	c.expect(c.do("POST", "/api/v1/files/gone", `{"ids":[`+strings.Repeat(`"a",`, 500)+`"a"]}`), 400)
	anon := c.anon()
	anon.expect(anon.do("POST", "/api/v1/files/sizes", `{"sizes":[]}`), 401)
	anon.expect(anon.do("POST", "/api/v1/files/gone", `{"ids":[]}`), 401)
}
