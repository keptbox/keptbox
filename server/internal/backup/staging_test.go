package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What goes to a cloud waits in the data folder. With its disk away, nothing waits where it was: that is the system's own disk.
func TestNothingIsStagedWhereTheDiskWas(t *testing.T) {
	mount := t.TempDir()
	c := &Rclone{Binary: "false", Remote: "x:y", Staging: filepath.Join(mount, ".kept", "backup-staging")}
	if err := c.Stage(t.Context(), "repo/blobs/ab/abcd", strings.NewReader("sealed")); err == nil {
		t.Error("it was staged")
	}
	if err := c.Fetch(t.Context(), []string{"repo/config"}, 10); err == nil {
		t.Error("it was fetched")
	}
	if left, _ := os.ReadDir(mount); len(left) != 0 {
		t.Errorf("made %v", left)
	}
	if err := os.Mkdir(filepath.Join(mount, ".kept"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := c.Stage(t.Context(), "repo/blobs/ab/abcd", strings.NewReader("sealed")); err != nil {
		t.Error("with the disk there again:", err)
	}
}
