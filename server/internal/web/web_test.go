package web

import (
	"slices"
	"testing"
	"testing/fstest"
)

// Inline scripts are hashed exactly as written between the tags; scripts
// loaded from a file are not inline and get no hash.
func TestScriptHashes(t *testing.T) {
	root := fstest.MapFS{"index.html": {Data: []byte("<html><head>\n<script>alert(1)</script>\n" +
		"<script type=\"module\" src=\"/_app/x.js\"></script>\n" +
		"<script data-x=\"1\">\n\ttwo\n</script></head></html>")}}
	want := []string{"'sha256-bhHHL3z2vDgxUt0W3dWQOrprscmda2Y5pLsLg4GF+pI='", "'sha256-71cZp4GSGG/vJ3j7HCLP3HBeJp9qepzxCL6MKdDFZY0='"}
	if got := scriptHashes(root); !slices.Equal(got, want) {
		t.Fatalf("hashes %v, want %v", got, want)
	}
	if got := scriptHashes(fstest.MapFS{}); got != nil {
		t.Fatalf("no index.html: %v", got)
	}
}
