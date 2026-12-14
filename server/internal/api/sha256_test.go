package api_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"
)

// An app checks what it uploaded against this, so it must be the hash of the stored bytes, of
// the owner's own files only.
func TestSha256OfAStoredFile(t *testing.T) {
	owner := newClient(t)
	tr := makeTree(owner)
	var got struct {
		Sha256 string
		Rev    int64
	}
	owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.secret+"/sha256", ""), http.StatusOK).json(&got)
	want := sha256.Sum256([]byte("TOP SECRET"))
	if got.Sha256 != hex.EncodeToString(want[:]) || got.Rev != 1 {
		t.Fatalf("%+v", got)
	}
	owner.expect(owner.do("GET", "/api/v1/nodes/"+tr.shared+"/sha256", ""), http.StatusBadRequest)
	owner.anon().expect(owner.anon().do("GET", "/api/v1/nodes/"+tr.secret+"/sha256", ""), http.StatusUnauthorized)
	_, other, _ := owner.addUser("mallory", "")
	other.expect(other.do("GET", "/api/v1/nodes/"+tr.secret+"/sha256", ""), http.StatusNotFound)
	// A link to the folder gives nobody this either: it is not under the public routes.
	l := owner.link(tr.private, `{"allow_download":true}`)
	owner.anon().expect(owner.anon().do("GET", "/api/v1/public/"+l.Token+"/nodes/"+tr.secret+"/sha256", ""), http.StatusNotFound)
}
