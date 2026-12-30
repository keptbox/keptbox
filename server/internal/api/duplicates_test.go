package api_test

import (
	"strings"
	"testing"
)

// Someone else's copy is not a copy of mine, and it is not shown to me either; the vault's files stay
// out, also when they are the same bytes; and nobody signed out gets any of it.
func TestDuplicatesAreOnlyMine(t *testing.T) {
	admin := newClient(t)
	root := admin.setup()
	_, bob, bobRoot := admin.addUser("bob", "")
	same := strings.Repeat("x", 200)

	admin.tusUpload(root, "mine.txt", same)
	bob.tusUpload(bobRoot, "bobs.txt", same)
	var list struct {
		TotalGroups int `json:"total_groups"`
		Groups      []struct {
			Copies []struct {
				Folder string `json:"folder"`
				Node   struct {
					Name string `json:"name"`
				} `json:"node"`
			} `json:"copies"`
		} `json:"groups"`
	}
	read := func(c *client) {
		t.Helper()
		list.TotalGroups, list.Groups = 0, nil
		c.expect(c.do("GET", "/api/v1/me/duplicates", ""), 200).json(&list)
	}
	read(admin)
	if list.TotalGroups != 0 || list.Groups == nil {
		t.Fatalf("across accounts: %+v", list)
	}
	read(bob)
	if list.TotalGroups != 0 {
		t.Fatalf("across accounts: %+v", list)
	}

	inVault := admin.tusUpload(admin.mkdir(root, "KeptBox Vault").ID, "sealed.txt", same)
	admin.expect(admin.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
	admin.expect(admin.do("PUT", "/api/v1/me/vault/items/"+inVault, `{"meta":"m"}`), 204)
	read(admin)
	if list.TotalGroups != 0 {
		t.Fatalf("the vault: %+v", list)
	}

	dir := admin.mkdir(root, "Copies")
	admin.tusUpload(dir.ID, "again.txt", same)
	read(admin)
	if list.TotalGroups != 1 || len(list.Groups[0].Copies) != 2 {
		t.Fatalf("mine: %+v", list)
	}
	if c := list.Groups[0].Copies; c[0].Node.Name != "mine.txt" || c[0].Folder != "" || c[1].Node.Name != "again.txt" || c[1].Folder != "Copies" {
		t.Fatalf("copies: %+v", c)
	}
	read(bob)
	if list.TotalGroups != 0 {
		t.Fatalf("bob sees: %+v", list)
	}
	admin.anon().expect(admin.anon().do("GET", "/api/v1/me/duplicates", ""), 401)
}
