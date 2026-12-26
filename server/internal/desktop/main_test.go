package desktop_test

import (
	"os"
	"path/filepath"
	"testing"
)

// On a Mac the folder for temporary files is reached through a link, and the program names its folders by their real place.
func TestMain(m *testing.M) {
	if real, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		os.Setenv("TMPDIR", real)
	}
	os.Exit(m.Run())
}
