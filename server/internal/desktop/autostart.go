package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Starting with the computer (K1807): the program in the tray at sign-in, without its window, as the
// system wants it: an autostart entry (Linux, freedesktop), a launch agent (macOS), the Run key (Windows).

// AutostartDir is where the entry goes; tests point it elsewhere. Empty: the system's own.
var AutostartDir string

func autostartFile() (string, error) {
	if AutostartDir != "" {
		return filepath.Join(AutostartDir, autostartName()), nil
	}
	switch runtime.GOOS {
	case "linux", "freebsd", "openbsd", "netbsd":
		dir := os.Getenv("XDG_CONFIG_HOME")
		if dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			dir = filepath.Join(home, ".config")
		}
		return filepath.Join(dir, "autostart", autostartName()), nil
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "LaunchAgents", autostartName()), nil
	}
	return "", errors.New("starting with the computer is not set from here on this system")
}

func autostartName() string {
	if runtime.GOOS == "darwin" {
		return "app.keptbox.desktop.plist"
	}
	return "keptbox.desktop"
}

func autostartEntry(program string) string {
	if runtime.GOOS == "darwin" {
		return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>app.keptbox.desktop</string>
	<key>ProgramArguments</key><array><string>` + xmlEscape(program) + `</string><string>--hidden</string></array>
	<key>RunAtLoad</key><true/>
</dict>
</plist>
`
	}
	return "[Desktop Entry]\nType=Application\nName=KeptBox\nComment=Keeps a folder the same as a folder on your KeptBox server\nExec=" +
		desktopQuote(program) + " --hidden\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// desktopQuote quotes a path for an Exec line of a .desktop file.
func desktopQuote(s string) string {
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`", "%", "%%").Replace(s)
	if strings.ContainsAny(s, " \t\n\r\"'\\><~|&;$*?#()`") {
		quoted = `"` + quoted + `"`
	}
	if strings.Contains(s, "%") {
		quoted = "env " + quoted // GNOME looks for the first word as it is written, with both of the signs
	}
	// Every value of such a file is read once for its own escapes before the command in it is.
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(quoted)
}

// StartsWithTheComputer says whether the entry is there.
func StartsWithTheComputer() bool {
	if runtime.GOOS == "windows" && AutostartDir == "" {
		return windowsRunKey(false, "")
	}
	f, err := autostartFile()
	if err != nil {
		return false
	}
	_, err = os.Stat(f)
	return err == nil
}

// SetStartWithTheComputer puts the entry in place for program, or takes it away.
func SetStartWithTheComputer(on bool, program string) error {
	if runtime.GOOS == "windows" && AutostartDir == "" {
		if !windowsRunKey(true, map[bool]string{true: program, false: ""}[on]) {
			return errors.New("the Run key could not be set")
		}
		return nil
	}
	f, err := autostartFile()
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	return os.WriteFile(f, []byte(autostartEntry(program)), 0o644)
}

// KeepStartOn has the computer start the KeptBox that was opened last, when it starts one at all: after a move from a file on its own to a
// package, or to an AppImage elsewhere, the entry would go on starting the old one, or nothing. One changed by hand stays.
func KeepStartOn(program string) error {
	if runtime.GOOS == "windows" && AutostartDir == "" {
		if StartsWithTheComputer() {
			return SetStartWithTheComputer(true, program) // the installed one, after the file on its own
		}
		return nil
	}
	f, err := autostartFile()
	if err != nil {
		return err
	}
	was, err := os.ReadFile(f)
	if err != nil {
		return nil // not started with the computer
	}
	now := autostartEntry(program)
	if string(was) == now || withoutProgram(string(was)) != withoutProgram(now) {
		return nil
	}
	return os.WriteFile(f, []byte(now), 0o644)
}

// withoutProgram is an entry with the line that names its program left out.
func withoutProgram(entry string) string {
	lines := strings.SplitAfter(entry, "\n")
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool {
		return strings.HasPrefix(l, "Exec=") && strings.HasSuffix(l, " --hidden\n") || strings.HasPrefix(l, "\t<key>ProgramArguments</key><array><string>") && strings.HasSuffix(l, "</string><string>--hidden</string></array>\n")
	}), "")
}
