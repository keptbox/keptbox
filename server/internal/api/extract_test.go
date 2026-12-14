package api_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

func zipOf(t *testing.T, files map[string]string) string {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, body)
	}
	zw.Close()
	return b.String()
}

// A zip is unpacked beside itself, by its owner only, and a dangerous one is refused in words.
func TestExtractOverTheAPI(t *testing.T) {
	c := newClient(t)
	root := c.setup()
	id := c.tusUpload(root, "Holiday.zip", zipOf(t, map[string]string{"a.txt": "one", "sub/b.txt": "two"}))
	var folder node
	c.expect(c.do("POST", "/api/v1/nodes/"+id+"/extract", ""), http.StatusCreated).json(&folder)
	if folder.Name != "Holiday" || folder.Kind != "dir" {
		t.Fatalf("%+v", folder)
	}
	if got := string(c.expect(c.do("GET", "/api/v1/nodes/"+folder.ID+"/children", ""), 200).body); !strings.Contains(got, "a.txt") || !strings.Contains(got, `"sub"`) {
		t.Fatalf("%s", got)
	}
	_, other, _ := c.addUser("other", "")
	other.expect(other.do("POST", "/api/v1/nodes/"+id+"/extract", ""), http.StatusNotFound)
	bad := c.tusUpload(root, "bad.zip", zipOf(t, map[string]string{"../../escape.txt": "x"}))
	if got := string(c.expect(c.do("POST", "/api/v1/nodes/"+bad+"/extract", ""), http.StatusUnprocessableEntity).body); !strings.Contains(got, "zip_bad_path") {
		t.Fatalf("%s", got)
	}
	txt := c.tusUpload(root, "plain.txt", "not a zip")
	c.expect(c.do("POST", "/api/v1/nodes/"+txt+"/extract", ""), http.StatusUnsupportedMediaType)
}
