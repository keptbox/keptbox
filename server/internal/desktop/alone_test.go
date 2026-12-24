//go:build linux || darwin

package desktop_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// Two programs never keep the same folders at once, also where no socket could be made (a home folder with a path too
// long for one, no runtime folder): the second is told, and one that ended leaves nothing in the way.
func TestOnlyOneProgramHasTheSettings(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "KeptBox", "desktop.json")
	release, err := desktop.Alone(settings)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := desktop.Alone(settings); !errors.Is(err, desktop.ErrRunning) {
		t.Fatalf("a second program: %v", err)
	}
	if other, err := desktop.Alone(filepath.Join(t.TempDir(), "desktop.json")); err != nil {
		t.Fatalf("another person's: %v", err)
	} else {
		other()
	}
	release()
	again, err := desktop.Alone(settings)
	if err != nil {
		t.Fatalf("after the first ended: %v", err)
	}
	again()
	if fi, err := os.Stat(filepath.Dir(settings)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the settings' folder: %v %v", fi, err)
	}
}
