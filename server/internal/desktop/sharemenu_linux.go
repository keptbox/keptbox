package desktop

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// shareMark is in each file written here: one without it is the person's own.
const shareMark = "# Written by KeptBox, and written again when it starts.\n"

// PutShareEntries puts KeptBox where the file managers without KDE's Share menu send files from (ADR 0098), each only where it is installed:
// Thunar's Send To, Nemo's menu, and the Scripts of Nautilus, which takes nothing else of a program outside it.
func PutShareEntries(program string) error {
	data, err := dataHome()
	if err != nil {
		return err
	}
	exec_ := "Exec=" + desktopQuote(program) + " send %F\n"
	var errs []error
	for _, e := range []struct{ of, name, says string }{
		{"thunar", "Thunar/sendto/" + AppID + ".desktop", "[Desktop Entry]\n" + shareMark + "Type=Application\nName=KeptBox\n" + exec_ + "Icon=" + AppID + "\n"},
		{"nemo", "nemo/actions/" + AppID + ".nemo_action", "[Nemo Action]\n" + shareMark + "Name=Upload to KeptBox\nName[tr]=" + uploadToKeptBoxTR + "\n" + exec_ + "Quote=double\nIcon-Name=" + AppID + "\nSelection=notnone\nExtensions=any;\n"},
		{"nautilus", "nautilus/scripts/KeptBox", "#!/bin/sh\n" + shareMark + "exec '" + strings.ReplaceAll(program, "'", `'\''`) + "' send \"$@\"\n"},
	} {
		if _, err := exec.LookPath(e.of); err != nil {
			continue
		}
		file := filepath.Join(data, filepath.FromSlash(e.name))
		if was, err := os.ReadFile(file); err == nil && !bytes.Contains(was, []byte(shareMark)) {
			continue
		}
		if err := putFile(file, []byte(e.says)); err != nil {
			errs = append(errs, err)
		} else if e.of == "nautilus" {
			errs = append(errs, os.Chmod(file, 0o755))
		}
	}
	return errors.Join(errs...)
}

const uploadToKeptBoxTR = "KeptBox'a yükle"
