//go:build linux

package desktop_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// A places file as KDE writes it: the person's places, then a device after them.
const placesBefore = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE xbel>
<xbel xmlns:bookmark="http://www.freedesktop.org/standards/desktop-bookmarks" xmlns:kdepriv="http://www.kde.org/kdepriv" xmlns:mime="http://www.freedesktop.org/standards/shared-mime-info">
 <info>
  <metadata owner="http://www.kde.org">
   <kde_places_version>4</kde_places_version>
  </metadata>
 </info>
 <bookmark href="file:///home/ada">
  <title>Home</title>
  <info>
   <metadata owner="http://freedesktop.org">
    <bookmark:icon name="user-home"/>
   </metadata>
   <metadata owner="http://www.kde.org">
    <ID>1793733502/0</ID>
    <isSystemItem>true</isSystemItem>
   </metadata>
  </info>
 </bookmark>
 <bookmark href="file:///home/ada/Masa%C3%BCst%C3%BC">
  <title>Desktop</title>
  <info>
   <metadata owner="http://www.kde.org">
    <ID>1793733502/1</ID>
   </metadata>
  </info>
 </bookmark>
 <separator>
  <info>
   <metadata owner="http://www.kde.org">
    <UDI>/org/freedesktop/UDisks2/block_devices/sda1</UDI>
   </metadata>
  </info>
 </separator>
</xbel>
`

type fmWorld struct {
	f       desktop.FileManager
	a, b    string
	places  string
	plugins string
}

func newFMWorld(t *testing.T) *fmWorld {
	home := t.TempDir()
	w := &fmWorld{f: desktop.FileManager{Home: home, Config: filepath.Join(home, ".config"), Data: filepath.Join(home, ".local", "share"), Plugins: filepath.Join(home, "opt", "keptbox")}}
	w.a = filepath.Join(home, "KeptBox")
	w.b = filepath.Join(home, "Belgeler & <Notlar> \"Tez\"")
	os.MkdirAll(w.a, 0o755)
	os.MkdirAll(w.b, 0o755)
	w.places = filepath.Join(w.f.Data, "user-places.xbel")
	os.MkdirAll(w.f.Data, 0o755)
	os.WriteFile(w.places, []byte(placesBefore), 0o600)
	os.MkdirAll(w.f.Plugins, 0o755)
	os.WriteFile(filepath.Join(w.f.Plugins, "keptboxoverlay.so"), []byte("overlay"), 0o755)
	os.WriteFile(filepath.Join(w.f.Plugins, "keptboxactions.so"), []byte("actions"), 0o755)
	os.WriteFile(filepath.Join(w.f.Plugins, "keptboxshare.so"), []byte("share"), 0o755)
	return w
}

func (w *fmWorld) read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Shown in Dolphin (K1818): the plugins where it finds them, the session told where that is, each kept
// folder in the sidebar with the cloud icon and the folder's own icon; all taken back, leaving the
// person's files as they were, byte for byte.
func TestDolphinIsSetUpAndTakenBack(t *testing.T) {
	w := newFMWorld(t)
	os.WriteFile(filepath.Join(w.b, ".directory"), []byte("[Dolphin]\nViewMode=1\n"), 0o644) // the person's own
	again, err := w.f.Apply([]string{w.a, w.b})
	if err != nil || !again {
		t.Fatalf("%v, a new session: %v", err, again)
	}
	for p, want := range map[string]string{
		filepath.Join(w.f.Home, ".local/lib64/qt6/plugins/kf6/overlayicon/keptboxoverlay.so"):     "overlay",
		filepath.Join(w.f.Home, ".local/lib64/qt6/plugins/kf6/kfileitemaction/keptboxactions.so"): "actions",
		filepath.Join(w.f.Home, ".local/lib64/qt6/plugins/kf6/purpose/keptboxshare.so"):           "share",
		filepath.Join(w.a, ".directory"): "[Desktop Entry]\nIcon=folder-cloud\n",
		filepath.Join(w.b, ".directory"): "[Dolphin]\nViewMode=1\n",
	} {
		if got := w.read(t, p); got != want {
			t.Errorf("%s: %q", p, got)
		}
	}
	if env := w.read(t, filepath.Join(w.f.Config, "plasma-workspace/env/keptbox.sh")); !strings.Contains(env, `export QT_PLUGIN_PATH="$HOME/.local/lib64/qt6/plugins${QT_PLUGIN_PATH:+:$QT_PLUGIN_PATH}"`) {
		t.Errorf("the session's file: %q", env)
	}
	places := w.read(t, w.places)
	if strings.Count(places, `owner="https://keptbox.app"`) != 2 || !strings.Contains(places, `<bookmark href="file://`+w.a+`">`) ||
		!strings.Contains(places, `<title>Belgeler &amp; &lt;Notlar&gt; &#34;Tez&#34;</title>`) || !strings.Contains(places, `<bookmark:icon name="folder-cloud"/>`) {
		t.Fatalf("places:\n%s", places)
	}
	if strings.Index(places, "keptbox.app") > strings.Index(places, "<separator>") || strings.Index(places, "keptbox.app") < strings.Index(places, "Desktop") {
		t.Fatal("not after the person's places, before the devices")
	}
	if fi, _ := os.Stat(w.places); fi.Mode().Perm() != 0o600 {
		t.Fatalf("the places file is now %v", fi.Mode())
	}
	// Again: nothing changes. With the session already told: no new session.
	w.f.Session = "/usr/lib64/qt6/plugins:" + filepath.Join(w.f.Home, ".local/lib64/qt6/plugins")
	if again, err := w.f.Apply([]string{w.a, w.b}); err != nil || again || w.read(t, w.places) != places {
		t.Fatalf("applied again: %v %v", err, again)
	}
	// One folder no longer kept: its place goes, the other stays.
	if _, err := w.f.Apply([]string{w.a}); err != nil {
		t.Fatal(err)
	}
	if p := w.read(t, w.places); strings.Count(p, "keptbox.app") != 1 || strings.Contains(p, "Notlar") {
		t.Fatalf("one folder left:\n%s", p)
	}
	// Taken back: the person's files as they were.
	if err := w.f.Remove([]string{w.a, w.b}); err != nil {
		t.Fatal(err)
	}
	if got := w.read(t, w.places); got != placesBefore {
		t.Fatalf("the places file is not as it was:\n%s", got)
	}
	if got := w.read(t, filepath.Join(w.b, ".directory")); got != "[Dolphin]\nViewMode=1\n" {
		t.Fatal("the person's own .directory changed")
	}
	for _, p := range []string{filepath.Join(w.a, ".directory"), filepath.Join(w.f.Config, "plasma-workspace/env/keptbox.sh"),
		filepath.Join(w.f.Home, ".local/lib64/qt6/plugins/kf6/overlayicon/keptboxoverlay.so")} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s is left", p)
		}
	}
}

// KDE writes the places file again its own way when the person changes their places: KeptBox's are still
// known as its own, never doubled, and the person's never taken.
func TestPlacesWrittenAgainByKDE(t *testing.T) {
	w := newFMWorld(t)
	w.f.Apply([]string{w.a})
	p := w.read(t, w.places)
	// As QDom writes it: the mark on lines of its own, the address encoded otherwise.
	p = strings.Replace(p, `<metadata owner="https://keptbox.app"><kept/></metadata>`, "<metadata owner=\"https://keptbox.app\">\n    <kept/>\n   </metadata>", 1)
	p = strings.Replace(p, `KeptBox">`, `Kept%42ox">`, 1) // the same folder, written otherwise
	os.WriteFile(w.places, []byte(p), 0o600)
	if _, err := w.f.Apply([]string{w.a}); err != nil {
		t.Fatal(err)
	}
	if got := w.read(t, w.places); strings.Count(got, "keptbox.app") != 1 {
		t.Fatalf("doubled or lost:\n%s", got)
	}
	// A place of the person's for the same folder is theirs: left.
	mine := strings.Replace(placesBefore, "file:///home/ada/Masa%C3%BCst%C3%BC", "file://"+w.a, 1)
	os.WriteFile(w.places, []byte(mine), 0o600)
	w.f.Apply([]string{w.a})
	w.f.Remove(nil)
	if got := w.read(t, w.places); got != mine {
		t.Fatalf("the person's own place for it was taken:\n%s", got)
	}
}

// What is not the program's to write is left alone: no plugins beside it, no places file (KDE makes it,
// with its own places, the first time), a file that is not one.
func TestDolphinsSetUpLeavesAlone(t *testing.T) {
	w := newFMWorld(t)
	os.Remove(filepath.Join(w.f.Plugins, "keptboxactions.so"))
	if _, err := w.f.Apply([]string{w.a}); !errors.Is(err, desktop.ErrNoPlugins) {
		t.Fatalf("no plugins: %v", err)
	}
	if w.read(t, w.places) != placesBefore {
		t.Fatal("changed with no plugins")
	}
	w = newFMWorld(t)
	os.Remove(w.places)
	if _, err := w.f.Apply([]string{w.a}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(w.places); err == nil {
		t.Fatal("a places file made")
	}
	w = newFMWorld(t)
	os.WriteFile(w.places, []byte("not xml at all"), 0o600)
	if _, err := w.f.Apply([]string{w.a}); err == nil || w.read(t, w.places) != "not xml at all" {
		t.Fatalf("a broken file: %v", err)
	}
	// The session's file the person changed: theirs now, left.
	w = newFMWorld(t)
	w.f.Apply([]string{w.a})
	env := filepath.Join(w.f.Config, "plasma-workspace/env/keptbox.sh")
	os.WriteFile(env, []byte("# mine now\n"), 0o644)
	w.f.Remove([]string{w.a})
	if w.read(t, env) != "# mine now\n" {
		t.Fatal("the person's changed file removed")
	}
}
