package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The desktop knows a window by its entry in the applications' menu: without one Wayland draws its own "W" (the
// owner, 2026-12-23).
func TestTheMenuEntryIsPutInPlace(t *testing.T) {
	home, system := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("XDG_DATA_DIRS", system)
	entry, icon := filepath.Join(home, "applications", "app.keptbox.desktop.desktop"), filepath.Join(home, "icons", "hicolor", "scalable", "apps", "app.keptbox.desktop.svg")
	if err := PutMenuEntry("/home/ada/my apps/keptbox-desktop", []byte("<svg/>")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(entry)
	for _, want := range []string{"[Desktop Entry]\n", "\nName=KeptBox\n", "\nExec=\"/home/ada/my apps/keptbox-desktop\" send %F\n", "\nIcon=app.keptbox.desktop\n", "\nStartupWMClass=app.keptbox.desktop\n"} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("%q not in\n%s", want, b)
		}
	}
	if b, _ := os.ReadFile(icon); string(b) != "<svg/>" {
		t.Fatalf("%q", b)
	}
	// The program moved: the entry goes along. Not moved: nothing is written.
	if err := PutMenuEntry("/opt/keptbox-desktop", []byte("<svg/>")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(entry); !strings.Contains(string(b), "\nExec=/opt/keptbox-desktop send %F\n") {
		t.Fatalf("%s", b)
	}
	was, _ := os.Stat(entry)
	if err := PutMenuEntry("/opt/keptbox-desktop", []byte("<svg/>")); err != nil {
		t.Fatal(err)
	}
	if is, _ := os.Stat(entry); !is.ModTime().Equal(was.ModTime()) {
		t.Fatal("written again")
	}
	// Someone's own entry is left as it is.
	own := "[Desktop Entry]\nName=My KeptBox\nExec=/x\n"
	os.WriteFile(entry, []byte(own), 0o644)
	if err := PutMenuEntry("/opt/keptbox-desktop", []byte("<svg/>")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(entry); string(b) != own {
		t.Fatalf("%s", b)
	}
}

// Installed as a package, the system has its entry, and none of one's own hides it.
func TestAPackagesMenuEntryIsEnough(t *testing.T) {
	home, system := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("XDG_DATA_DIRS", "/nowhere:"+system)
	os.MkdirAll(filepath.Join(system, "applications"), 0o755)
	os.WriteFile(filepath.Join(system, "applications", "app.keptbox.desktop.desktop"), nil, 0o644)
	if err := PutMenuEntry("/usr/bin/keptbox-desktop", []byte("<svg/>")); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(home); len(left) != 0 {
		t.Fatal(left)
	}
}

// After a move from a file on its own to the package, the entry that file wrote would go on starting it: it goes, and
// only when the package's program runs; somebody's own stays.
func TestThePackageTakesOverFromAFileOnItsOwn(t *testing.T) {
	home, system := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("XDG_DATA_DIRS", system)
	entry := filepath.Join(home, "applications", "app.keptbox.desktop.desktop")
	if err := PutMenuEntry("/home/ada/keptbox-desktop", []byte("<svg/>")); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(system, "applications"), 0o755)
	os.WriteFile(filepath.Join(system, "applications", "app.keptbox.desktop.desktop"), nil, 0o644)
	if err := PutMenuEntry("/home/ada/keptbox-desktop", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry); err != nil {
		t.Fatal("taken by another than the package: ", err)
	}
	if err := PutMenuEntry("/usr/lib/keptbox-desktop/keptbox-desktop", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry); !os.IsNotExist(err) {
		t.Fatal("the old one still hides the package's: ", err)
	}
	os.WriteFile(entry, []byte("[Desktop Entry]\nExec=/x\n"), 0o644)
	if err := PutMenuEntry("/usr/lib/keptbox-desktop/keptbox-desktop", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry); err != nil {
		t.Fatal("somebody's own went: ", err)
	}
}
