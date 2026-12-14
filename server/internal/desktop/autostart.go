package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
	if !strings.ContainsAny(s, " \t\"\\$`") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(s) + `"`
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
