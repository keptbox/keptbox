package api_test

import (
	"fmt"
	"strings"
	"testing"
)

// Lost both the vault password and the recovery key: the vault can be started over, with the
// account password, and only one's own goes.
func TestDeleteVaultStartsOver(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	_, other, otherRoot := c.addUser("other", "")
	folder := c.mkdir(root, "KeptBox Vault").ID
	sealed := c.tusUpload(folder, "a.kbv", "ciphertext one")
	loose := c.tusUpload(folder, "b.kbv", "ciphertext two")
	plain := c.tusUpload(root, "keep.txt", "not in the vault")
	c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
	c.expect(c.do("PUT", "/api/v1/me/vault/items/"+sealed, `{"meta":"m1"}`), 204)
	c.expect(c.do("PUT", "/api/v1/me/vault/items/"+loose, `{"meta":"m2"}`), 204)
	// Moved out of the folder by hand once it was the vault's: still the vault's.
	var n struct{ Rev int64 }
	c.expect(c.do("GET", "/api/v1/nodes/"+loose, ""), 200).json(&n)
	c.expect(c.do("PATCH", "/api/v1/nodes/"+loose, fmt.Sprintf(`{"parent_id":%q}`, root), "If-Match", fmt.Sprint(n.Rev)), 200)
	otherFolder := other.mkdir(otherRoot, "KeptBox Vault").ID
	theirs := other.tusUpload(otherFolder, "c.kbv", "theirs")
	other.expect(other.do("PUT", "/api/v1/me/vault", `{"header":"theirs","revision":0}`), 200)
	other.expect(other.do("PUT", "/api/v1/me/vault/items/"+theirs, `{"meta":"m3"}`), 204)

	c.expect(c.do("POST", "/api/v1/me/vault/delete", `{"password":"not it"}`), 403)
	if got := string(c.expect(c.do("GET", "/api/v1/me/vault", ""), 200).body); !strings.Contains(got, `"one"`) {
		t.Fatalf("a wrong password changed it: %s", got)
	}
	c.anon().expect(c.anon().do("POST", "/api/v1/me/vault/delete", `{"password":"x"}`), 401)

	c.expect(c.do("POST", "/api/v1/me/vault/delete", `{"password":"correct horse battery"}`), 204)
	if got := string(c.expect(c.do("GET", "/api/v1/me/vault", ""), 200).body); !strings.Contains(got, `"revision":0`) {
		t.Fatalf("header left: %s", got)
	}
	if got := string(c.expect(c.do("GET", "/api/v1/me/vault/items", ""), 200).body); strings.Contains(got, "m1") || strings.Contains(got, "m2") {
		t.Fatalf("items left: %s", got)
	}
	for _, id := range []string{sealed, loose, folder} {
		c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 404)
	}
	if got := string(c.expect(c.do("GET", "/api/v1/trash", ""), 200).body); strings.Contains(got, ".kbv") || strings.Contains(got, "KeptBox Vault") {
		t.Fatalf("left in the trash: %s", got)
	}
	c.expect(c.do("GET", "/api/v1/nodes/"+plain, ""), 200)
	// Another account's vault is untouched, and a new vault can be made.
	if got := string(other.expect(other.do("GET", "/api/v1/me/vault/items", ""), 200).body); !strings.Contains(got, "m3") {
		t.Fatalf("another account lost theirs: %s", got)
	}
	c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"fresh","revision":0}`), 200)
}

// Starting the vault over never takes a folder of the vault's name that holds anything but sealed files: it
// is someone's own, made before there was a vault or by hand, in any case of its name.
func TestDeleteVaultLeavesAFolderOfOwnFiles(t *testing.T) {
	for _, name := range []string{"keptbox vault", "KeptBox Vault"} {
		t.Run(name, func(t *testing.T) {
			c := newClient(t)
			root := c.setup()
			folder := c.mkdir(root, name).ID
			inner := c.mkdir(folder, "2019").ID
			scan := c.tusUpload(inner, "scan.pdf", "the family's scans")
			sealed := c.tusUpload(folder, "a.kbv", "ciphertext")
			c.expect(c.do("PUT", "/api/v1/me/vault", `{"header":"one","revision":0}`), 200)
			c.expect(c.do("PUT", "/api/v1/me/vault/items/"+sealed, `{"meta":"m1"}`), 204)
			c.expect(c.do("POST", "/api/v1/me/vault/delete", `{"password":"correct horse battery"}`), 204)
			for _, id := range []string{folder, inner, scan} {
				c.expect(c.do("GET", "/api/v1/nodes/"+id, ""), 200)
			}
			if got := string(c.expect(c.do("GET", "/api/v1/nodes/"+scan+"/content", ""), 200).body); got != "the family's scans" {
				t.Fatalf("scan: %q", got)
			}
			c.expect(c.do("GET", "/api/v1/nodes/"+sealed, ""), 404) // the sealed file still goes
		})
	}
}
