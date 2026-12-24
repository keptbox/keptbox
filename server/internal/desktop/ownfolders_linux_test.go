package desktop_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestWhereLinuxKeepsTheOwnFolders(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	if got := desktop.SystemFolders(home); len(got) != 3 || got[0].Local != filepath.Join(home, "Desktop") {
		t.Fatalf("%+v", got)
	}
	os.WriteFile(filepath.Join(config, "user-dirs.dirs"), []byte("# written by xdg-user-dirs-update\nXDG_DESKTOP_DIR=\"$HOME/Masaüstü\"\nXDG_DOCUMENTS_DIR=\"/big/Belgeler\"\nXDG_PICTURES_DIR=\"$HOME/\"\nXDG_MUSIC_DIR=\"$HOME/Müzik\"\n"), 0o644)
	got := desktop.SystemFolders(home)
	for i, want := range []string{filepath.Join(home, "Masaüstü"), "/big/Belgeler", home} {
		if got[i].Local != want {
			t.Errorf("%s: %s", got[i].Kind, got[i].Local)
		}
	}
}
