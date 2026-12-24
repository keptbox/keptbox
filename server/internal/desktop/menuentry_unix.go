//go:build linux || freebsd || openbsd || netbsd

package desktop

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// AppID is the program's name to the desktop: of its window (the app id on Wayland), its icon and its menu entry.
const AppID = "app.keptbox.desktop"

// The mark of an entry this program wrote, and may write again; one without it is somebody's own.
const menuMark = "X-KeptBox-Written=true\n"

// PutMenuEntry puts KeptBox among the applications, with its icon, for a program that came as a file and not as a
// package. The desktop finds a window's name and icon there: without it Wayland draws its own "W" (the owner,
// 2026-12-23). An entry the system has already, or one the person made, is left as it is.
func PutMenuEntry(program string, icon []byte) error {
	name := AppID + ".desktop"
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	for _, dir := range strings.Split(dirs, ":") {
		if _, err := os.Stat(filepath.Join(dir, "applications", name)); dir != "" && err == nil {
			return dropMenuEntry(program, name)
		}
	}
	data, err := dataHome()
	if err != nil {
		return err
	}
	entry := filepath.Join(data, "applications", name)
	if was, err := os.ReadFile(entry); err == nil && !bytes.Contains(was, []byte(menuMark)) {
		return nil
	}
	if err := putFile(filepath.Join(data, "icons", "hicolor", "scalable", "apps", AppID+".svg"), icon); err != nil {
		return err
	}
	return putFile(entry, []byte("[Desktop Entry]\nType=Application\nName=KeptBox\nComment=Keeps a folder the same as a folder on your KeptBox server\nExec="+
		desktopQuote(program)+" send %F\nIcon="+AppID+"\nTerminal=false\nCategories=Network;FileTransfer;\nStartupWMClass="+AppID+"\n"+menuMark))
}

func dataHome() (string, error) {
	if data := os.Getenv("XDG_DATA_HOME"); data != "" {
		return data, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "share"), err
}

// dropMenuEntry takes away the entry an earlier KeptBox wrote for itself, a file on its own, when the system's package runs: a
// person's entry goes before the system's, and would go on starting the old one.
func dropMenuEntry(program, name string) error {
	if program != "/"+packaged {
		return nil
	}
	data, err := dataHome()
	if err != nil {
		return err
	}
	entry := filepath.Join(data, "applications", name)
	if was, err := os.ReadFile(entry); err != nil || !bytes.Contains(was, []byte(menuMark)) {
		return nil
	}
	return os.Remove(entry)
}

// putFile writes a file whole, and only when it says something else.
func putFile(name string, b []byte) error {
	if was, err := os.ReadFile(name); err == nil && bytes.Equal(was, b) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	part := name + ".part"
	if err := os.WriteFile(part, b, 0o644); err != nil {
		return err
	}
	return os.Rename(part, name)
}
