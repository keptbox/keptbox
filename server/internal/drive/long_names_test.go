//go:build unix

package drive_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// A name may be as long as a disk allows, 255 bytes: some eighty characters in Japanese. What KeptBox adds to one for a moment, or for a
// second folder of that name, must not make it too long.
func TestTheLongestNamesWork(t *testing.T) {
	name := strings.Repeat("あ", 83) + "aa.txt" // 255 bytes
	e := setup(t)
	e.upload(e.root, "other.txt", "one", "")
	e.upload(e.root, "other.txt", "two", "replace") // "one" is a stored version now
	n := e.upload(e.root, name, "one", "")
	if e.upload(e.root, name, "three", "replace"); e.read(n.ID) != "three" {
		t.Errorf("replaced: %q", e.read(n.ID))
	}
	in, _ := os.ReadDir(e.disk())
	for _, f := range in {
		if strings.Contains(f.Name(), ".kept-old-") {
			t.Errorf("left: %q", f.Name())
		}
	}

	zip := e.upload(e.root, strings.Repeat("z", 253)+".z", makeZip(t, zipFile{name: "in.txt", body: "in"}), "")
	for range 2 {
		if _, err := e.d.Extract(e.ctx, e.user.ID, zip.ID, e.root.ID); err != nil {
			t.Errorf("unpacked: %v", err)
		}
	}

	from, to := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(from, name), []byte("data"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := drive.MoveAcross(from, name, to, name); err != nil {
		t.Errorf("to another disk: %v", err)
	}
}
