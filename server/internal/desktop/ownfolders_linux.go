package desktop

import (
	"os"
	"path/filepath"
	"strings"
)

// systemFolders reads where the desktop keeps them: ~/.config/user-dirs.dirs has lines as XDG_DESKTOP_DIR="$HOME/Masaüstü".
func systemFolders(home string) []OwnFolder {
	all := homeFolders(home)
	config, err := os.UserConfigDir()
	if err != nil {
		return all
	}
	b, err := os.ReadFile(filepath.Join(config, "user-dirs.dirs"))
	if err != nil {
		return all
	}
	for _, l := range strings.Split(string(b), "\n") {
		key, dir, _ := strings.Cut(strings.TrimSpace(l), "=")
		dir = strings.Trim(dir, `"`)
		if rest, ok := strings.CutPrefix(dir, "$HOME"); ok {
			dir = filepath.Join(home, rest)
		}
		if !filepath.IsAbs(dir) {
			continue
		}
		for i := range all {
			if key == "XDG_"+strings.ToUpper(all[i].Kind)+"_DIR" {
				all[i].Local = filepath.Clean(dir)
			}
		}
	}
	return all
}
