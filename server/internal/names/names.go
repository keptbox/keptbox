// Package names implements the file name rules in docs/adr/0003-file-names.md.
package names

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const MaxBytes = 255

var ErrInvalid = errors.New("invalid name")

var reserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
	"COM¹": true, "COM²": true, "COM³": true, "LPT¹": true, "LPT²": true, "LPT³": true, // to Windows the same as 1, 2 and 3
	"CONIN$": true, "CONOUT$": true,
}

// Clean normalises name to NFC and checks it can exist on every platform
// KeptBox syncs to. The error explains what is wrong in plain words.
func Clean(name string) (string, error) {
	if !utf8.ValidString(name) {
		return "", fmt.Errorf("%w: not valid UTF-8", ErrInvalid)
	}
	name = norm.NFC.String(name)
	switch {
	case name == "":
		return "", fmt.Errorf("%w: name is empty", ErrInvalid)
	case name == "." || name == "..":
		return "", fmt.Errorf("%w: %q is not allowed", ErrInvalid, name)
	case len(name) > MaxBytes:
		return "", fmt.Errorf("%w: name is longer than %d bytes", ErrInvalid, MaxBytes)
	case strings.HasSuffix(name, " ") || strings.HasSuffix(name, "."):
		return "", fmt.Errorf("%w: name cannot end with a space or a dot", ErrInvalid)
	case strings.HasPrefix(name, " "):
		return "", fmt.Errorf("%w: name cannot start with a space", ErrInvalid)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || unicode.Is(unicode.Cc, r) {
			return "", fmt.Errorf("%w: name contains a control character", ErrInvalid)
		}
		// Marks that turn the direction of what follows, or hide in a name: "invoice‮fdp.exe" shows as
		// "invoiceexe.pdf" (review L3). Joiners stay: scripts and emoji need them.
		if (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x200b || r == 0xfeff {
			return "", fmt.Errorf("%w: name contains an invisible mark that changes how it reads", ErrInvalid)
		}
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return "", fmt.Errorf("%w: name cannot contain %q", ErrInvalid, r)
		}
	}
	// On an attached disk this is KeptBox's own folder: its trash and the uploads on their way. No one else
	// gets to make, rename or fill it.
	if own(name) {
		return "", fmt.Errorf("%w: %q is KeptBox's own", ErrInvalid, name)
	}
	// Windows reserves these names with any extension: "con.txt", "con.tar.gz".
	base, _, _ := strings.Cut(name, ".")
	if reserved[strings.ToUpper(strings.TrimRight(base, " "))] {
		return "", fmt.Errorf("%w: %q is reserved on Windows", ErrInvalid, name)
	}
	return name, nil
}

// own says whether a system would open KeptBox's own folder under this name. Windows has a short name for it beside its own, and an old Mac
// disk (HFS+) does not see joiners and marks of direction.
func own(name string) bool {
	if n, ok := strings.CutPrefix(strings.ToLower(name), "keptbo~"); ok && n != "" && strings.Trim(n, "0123456789") == "" {
		return true
	}
	return strings.EqualFold(strings.Map(func(r rune) rune {
		if r >= 0x200c && r <= 0x200f || r >= 0x206a && r <= 0x206f {
			return -1
		}
		return r
	}, name), ".keptbox")
}

// Key is the comparison key for uniqueness within a folder: names that
// differ only in case (in any script) or normalisation share a key.
func Key(name string) string {
	// A Caser is stateful and must not be shared between goroutines.
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(name)))
}

// Numbered returns name with " (n)" before the extension: "a.txt" -> "a (2).txt".
// Folders and dotfiles keep the whole name as the base. A name too long for the number gives up the end of its base.
func Numbered(name string, n int, isDir bool) string {
	ext := ""
	if !isDir {
		ext = path.Ext(name)
		if ext == name { // ".bashrc"
			ext = ""
		}
	}
	return Fit(strings.TrimSuffix(name, ext), fmt.Sprintf(" (%d)%s", n, ext))
}

// Fit is stem and tail together, with as much of the end of stem left out as a name is too long.
func Fit(stem, tail string) string {
	if len(stem)+len(tail) <= MaxBytes {
		return stem + tail
	}
	if len(tail) > MaxBytes-utf8.UTFMax { // all ending: then it is no ending
		stem, tail = stem+tail, ""
	}
	end := MaxBytes - len(tail)
	for end > 0 && !utf8.RuneStart(stem[end]) {
		end--
	}
	if stem = stem[:end]; tail == "" {
		return strings.TrimRight(stem, " .")
	}
	return stem + tail
}

var lookalike = strings.NewReplacer("<", "＜", ">", "＞", ":", "：", `"`, "＂", "/", "／", `\`, "＼", "|", "｜", "?", "？", "*", "＊")

// Folder is a name for a folder made of what a person called something else, an album say. What Clean would refuse becomes
// what looks the same, as the app has it (serverName in mobile/lib/names.dart).
func Folder(name string) string {
	name = lookalike.Replace(norm.NFC.String(strings.ToValidUTF8(name, "\ufffd")))
	name = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20:
			return 0x2400 + r
		case r == 0x7f:
			return 0x2421
		case unicode.Is(unicode.Cc, r), r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200b, r == 0xfeff:
			return 0xfffd
		}
		return r
	}, name)
	name = Fit(name, "")
	if rest := strings.TrimLeft(name, " "); rest != name {
		name = strings.Repeat("␠", len(name)-len(rest)) + rest
	}
	if rest := strings.TrimRight(name, " ."); rest != name {
		name = rest + strings.NewReplacer(" ", "␠", ".", "．").Replace(name[len(rest):])
	}
	if base, tail, dot := strings.Cut(name, "."); reserved[strings.ToUpper(strings.TrimRight(base, " "))] {
		if name = base + "＿"; dot {
			name += "." + tail
		}
	}
	if clean, err := Clean(Fit(name, "")); err == nil { // it may be longer now, by what was put in
		return clean
	}
	return "＿"
}
