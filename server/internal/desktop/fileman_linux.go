package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// FileManager sets Dolphin up for the kept folders (K1818, ADR 0046): KeptBox's plugins where Dolphin finds
// them, each kept folder in its sidebar, and the kept folders' cloud icon. Each thing it writes is marked
// as KeptBox's, and Remove takes back only those: nothing of the person's is changed or removed.
type FileManager struct {
	Home    string // the person's home folder
	Config  string // $XDG_CONFIG_HOME
	Data    string // $XDG_DATA_HOME
	Plugins string // the folder the program's plugins came in, beside it
	Session string // $QT_PLUGIN_PATH as this session has it
}

// The plugins, by their file and the kind of plugin each is.
var pluginKinds = map[string]string{"keptboxoverlay.so": "overlayicon", "keptboxactions.so": "kfileitemaction", "keptboxshare.so": "purpose"}

// ErrNoPlugins is a program that came without its Dolphin plugins.
var ErrNoPlugins = errors.New("the Dolphin plugins are not beside the program")

// DefaultFileManager is this person's, from the environment, with the plugins beside the program.
func DefaultFileManager() (FileManager, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return FileManager{}, err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return FileManager{}, err
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" || !filepath.IsAbs(data) {
		data = filepath.Join(home, ".local", "share")
	}
	exe, err := os.Executable()
	if err != nil {
		return FileManager{}, err
	}
	return FileManager{Home: home, Config: config, Data: data, Plugins: filepath.Dir(exe), Session: os.Getenv("QT_PLUGIN_PATH")}, nil
}

func (f FileManager) pluginDir() string {
	return filepath.Join(f.Home, ".local", "lib64", "qt6", "plugins")
}
func (f FileManager) envFile() string {
	return filepath.Join(f.Config, "plasma-workspace", "env", "keptbox.sh")
}
func (f FileManager) places() string { return filepath.Join(f.Data, "user-places.xbel") }

// The session's file: Dolphin looks for plugins in the system's folder and in $QT_PLUGIN_PATH only.
const envScript = `# Written by KeptBox (Settings: "Show in Dolphin"), so that Dolphin finds its plugins. Turning that off
# removes this file.
export QT_PLUGIN_PATH="$HOME/.local/lib64/qt6/plugins${QT_PLUGIN_PATH:+:$QT_PLUGIN_PATH}"
`

// The kept folder's icon, in a .directory file of its own (never sent: ignored, as Windows' desktop.ini).
const folderIcon = "[Desktop Entry]\nIcon=folder-cloud\n"

// The mark in the places file that a bookmark is KeptBox's: its attribute alone is looked for, as KDE writes
// the file again in its own way when the person changes their places.
const (
	placeOwner = `owner="https://keptbox.app"`
	placeMark  = `<metadata ` + placeOwner + `><kept/></metadata>`
)

// Apply sets everything up for these kept folders, and takes KeptBox's places of folders no longer kept
// away. It says whether a new session is needed before Dolphin shows the marks and the menu.
func (f FileManager) Apply(folders []string) (newSession bool, err error) {
	for name, kind := range pluginKinds {
		b, err := os.ReadFile(filepath.Join(f.Plugins, name))
		if kind == "purpose" && errors.Is(err, fs.ErrNotExist) { // a program newer than what came beside it: the marks and the menu go on
			continue
		}
		if err != nil {
			return false, ErrNoPlugins
		}
		if err := writeIfChanged(filepath.Join(f.pluginDir(), "kf6", kind, name), b, 0o644); err != nil {
			return false, err
		}
	}
	if err := writeIfChanged(f.envFile(), []byte(envScript), 0o644); err != nil {
		return false, err
	}
	newSession = !strings.Contains(":"+f.Session+":", ":"+f.pluginDir()+":")
	var errs []error
	for _, dir := range folders {
		icon := filepath.Join(dir, ".directory")
		if _, err := os.Lstat(icon); errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, writeIfChanged(icon, []byte(folderIcon), 0o644))
		}
	}
	errs = append(errs, f.setPlaces(folders))
	return newSession, errors.Join(errs...)
}

// Remove takes back what Apply wrote, for the folders given too (their icon): only what is still as
// KeptBox wrote it.
func (f FileManager) Remove(folders []string) error {
	var errs []error
	for name, kind := range pluginKinds {
		errs = append(errs, removeIfThere(filepath.Join(f.pluginDir(), "kf6", kind, name)))
	}
	if b, err := os.ReadFile(f.envFile()); err == nil && string(b) == envScript {
		errs = append(errs, removeIfThere(f.envFile()))
	}
	for _, dir := range folders {
		icon := filepath.Join(dir, ".directory")
		if b, err := os.ReadFile(icon); err == nil && string(b) == folderIcon {
			errs = append(errs, removeIfThere(icon))
		}
	}
	errs = append(errs, f.setPlaces(nil))
	return errors.Join(errs...)
}

// Unmark takes the cloud icon off a folder no longer kept, if it is still KeptBox's.
func (f FileManager) Unmark(dir string) error {
	icon := filepath.Join(dir, ".directory")
	if b, err := os.ReadFile(icon); err == nil && string(b) == folderIcon {
		return removeIfThere(icon)
	}
	return nil
}

// setPlaces makes KeptBox's places in Dolphin's sidebar these folders: each added after the person's own
// places, those of folders no longer kept taken out, everything else in the file left as it is. With no
// places file (KDE makes it the first time), nothing: a file made here would lose KDE's own places.
func (f FileManager) setPlaces(folders []string) error {
	path := f.places()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	s := string(b)
	end := strings.LastIndex(s, "</xbel>")
	if end < 0 || !strings.Contains(s, "<xbel") {
		return fmt.Errorf("%s is not a places file: left alone", path)
	}
	want := map[string]bool{}
	for _, d := range folders {
		want[filepath.Clean(d)] = true
	}
	// Ours, each from its "<bookmark" to its "</bookmark>": kept if still wanted, else cut out.
	have := map[string]bool{}
	var out strings.Builder
	rest := s
	for {
		i := strings.Index(rest, placeOwner)
		if i < 0 {
			break
		}
		start := strings.LastIndex(rest[:i], "<bookmark ")
		stop := strings.Index(rest[i:], "</bookmark>")
		if start < 0 || stop < 0 {
			return fmt.Errorf("%s: a KeptBox place is not whole: left alone", path)
		}
		stop += i + len("</bookmark>")
		block := rest[start:stop]
		href := placeDir(between(block, `href="`, `"`))
		if want[href] && !have[href] {
			have[href] = true
			out.WriteString(rest[:stop])
		} else {
			// Cut out with the line it was on.
			pre := strings.TrimRight(rest[:start], " ")
			out.WriteString(pre)
			if strings.HasPrefix(rest[stop:], "\n") {
				stop++
			}
		}
		rest = rest[stop:]
	}
	out.WriteString(rest)
	s = out.String()
	var add strings.Builder
	now := time.Now().Unix()
	for n, d := range folders {
		if have[filepath.Clean(d)] {
			continue
		}
		have[filepath.Clean(d)] = true
		href := placeHref(d)
		fmt.Fprintf(&add, ` <bookmark href="%s">
  <title>%s</title>
  <info>
   <metadata owner="http://freedesktop.org">
    <bookmark:icon name="folder-cloud"/>
   </metadata>
   <metadata owner="http://www.kde.org">
    <ID>%d/keptbox-%d</ID>
    <isSystemItem>false</isSystemItem>
   </metadata>
   %s
  </info>
 </bookmark>
`, href, html.EscapeString(filepath.Base(d)), now, n, placeMark)
	}
	if add.Len() > 0 {
		// After the person's last place, before the devices KDE lists after them.
		at := strings.LastIndex(s, "\n </bookmark>\n")
		if at >= 0 {
			at += len("\n </bookmark>\n")
		} else {
			at = strings.LastIndex(s, "</xbel>")
		}
		s = s[:at] + add.String() + s[at:]
	}
	if s == string(b) {
		return nil
	}
	return writeIfChanged(path, []byte(s), 0)
}

func placeHref(dir string) string {
	return html.EscapeString((&url.URL{Scheme: "file", Path: filepath.Clean(dir)}).String())
}

// placeDir is the folder a place's href names, "" if it names none.
func placeDir(href string) string {
	u, err := url.Parse(html.UnescapeString(href))
	if err != nil || u.Scheme != "file" {
		return ""
	}
	return filepath.Clean(u.Path)
}

func between(s, from, to string) string {
	i := strings.Index(s, from)
	if i < 0 {
		return ""
	}
	s = s[i+len(from):]
	if j := strings.Index(s, to); j >= 0 {
		return s[:j]
	}
	return ""
}

// writeIfChanged writes b to p through a temporary file beside it, its folders made, the mode kept when the
// file is there (mode when it is new; 0: as umask leaves 0644).
func writeIfChanged(p string, b []byte, mode fs.FileMode) error {
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, b) {
		return nil
	}
	if fi, err := os.Stat(p); err == nil {
		mode = fi.Mode().Perm()
	} else if mode == 0 {
		mode = 0o644
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), "."+filepath.Base(p)+".keptbox-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func removeIfThere(p string) error {
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
