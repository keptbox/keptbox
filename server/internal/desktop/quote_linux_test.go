package desktop

import (
	"strings"
	"testing"
)

// A program in a folder with an odd name is started as itself, and its name puts no line of its own into the file.
func TestAnOddPathIsOneWordOfTheEntry(t *testing.T) {
	for path, want := range map[string]string{
		"/usr/bin/keptbox-desktop":      "/usr/bin/keptbox-desktop",
		"/home/a/My files/KeptBox":      `"/home/a/My files/KeptBox"`,
		"/home/a/100%/KeptBox":          "env /home/a/100%%/KeptBox",
		"/home/a/R&D (new)/KeptBox":     `"/home/a/R&D (new)/KeptBox"`,
		"/home/a/it's/KeptBox":          `"/home/a/it's/KeptBox"`,
		"/home/a/$HOME/KeptBox":         `"/home/a/\\$HOME/KeptBox"`,
		`/home/a/b\c/KeptBox`:           `"/home/a/b\\\\c/KeptBox"`,
		"/home/a/x\nExec=other/KeptBox": `"/home/a/x\nExec=other/KeptBox"`,
	} {
		if got := desktopQuote(path); got != want {
			t.Errorf("%q: %s, want %s", path, got, want)
		} else if strings.Contains(got, "\n") {
			t.Errorf("%q puts a line of its own into the entry", path)
		}
	}
}

func TestALibraryPathOfTheImageGoesWithASlashAtItsEndToo(t *testing.T) {
	if got := librariesOutside("/tmp/.mount_K/usr/lib:/usr/lib", "/tmp/.mount_K/"); got != "/usr/lib" {
		t.Errorf("left %q", got)
	}
}
