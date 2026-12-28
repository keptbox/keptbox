package names

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	ok := []string{"report.pdf", "Fotoğraflar", "日本語.txt", ".bashrc", "a b", "console.txt", "CONTRACT.pdf",
		"\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645.txt", "family \U0001F468\u200d\U0001F469\u200d\U0001F467.jpg"} // joiners: Persian, emoji
	for _, n := range ok {
		if _, err := Clean(n); err != nil {
			t.Errorf("%q: unexpected error %v", n, err)
		}
	}
	bad := []string{"", ".", "..", "a/b", `a\b`, "a:b", "why?", "star*", "trail.", "trail ", " lead",
		"CON", "con.txt", "con.tar.gz", "LPT1.log", "COM¹", "lpt³.txt", "conin$", "CONOUT$.log", "tab\there", strings.Repeat("x", 256), "\xff",
		"invoice\u202efdp.exe", "a\u2066b", "zero\u200bwidth", "\ufeffbom"} // marks that change how a name reads (review L3)
	for _, n := range bad {
		if _, err := Clean(n); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: expected ErrInvalid, got %v", n, err)
		}
	}
}

func TestCleanNormalisesToNFC(t *testing.T) {
	nfd := "Café" // e + combining acute, as macOS sends it
	got, err := Clean(nfd)
	if err != nil || got != "Café" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestKey(t *testing.T) {
	pairs := [][2]string{
		{"Report.PDF", "report.pdf"},
		{"STRASSE", "straße"},
		{"Café", "Café"},
		{"ΣΊΣΥΦΟΣ", "σίσυφος"},
	}
	for _, p := range pairs {
		if Key(p[0]) != Key(p[1]) {
			t.Errorf("Key(%q) != Key(%q)", p[0], p[1])
		}
	}
	if Key("a.txt") == Key("b.txt") {
		t.Error("different names must have different keys")
	}
}

func TestNumbered(t *testing.T) {
	cases := []struct {
		name  string
		isDir bool
		want  string
	}{
		{"photo.jpg", false, "photo (2).jpg"},
		{"archive.tar.gz", false, "archive.tar (2).gz"},
		{".bashrc", false, ".bashrc (2)"},
		{"v1.0", true, "v1.0 (2)"},
	}
	for _, c := range cases {
		if got := Numbered(c.name, 2, c.isDir); got != c.want {
			t.Errorf("Numbered(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNumberedStaysAName(t *testing.T) {
	long, ending := strings.Repeat("ü", 125), "a."+strings.Repeat("ş", 126)
	for _, name := range []string{long + ".txt", long + "abcde", strings.Repeat("x", 255), "a." + strings.Repeat("e", 245), "ü." + strings.Repeat("e", 249), ending, "." + strings.Repeat("b", 254)} {
		for _, isDir := range []bool{false, true} {
			seen := map[string]bool{name: true}
			for n := 2; n < 1200; n += 119 {
				got := Numbered(name, n, isDir)
				if clean, err := Clean(got); err != nil || clean != got || seen[got] {
					t.Errorf("%q, %d: %q %v", name, n, got, err)
				}
				seen[got] = true
			}
		}
	}
	if got := Numbered(long+".txt", 2, false); !strings.HasPrefix(got, "üüü") || !strings.HasSuffix(got, "ü (2).txt") {
		t.Errorf("%q", got)
	}
}

// The app changes a name the server would refuse into one that looks the same (K1703: WhatsApp keeps
// "DOC-20250916-WA0008."): every name it makes, in the table its own tests read, must be taken as it is.
func TestTheAppsNamesAreTaken(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "mobile", "test", "data", "server_names.json"))
	if err != nil {
		t.Fatal(err)
	}
	var table []struct{ In, Out string }
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table) < 10 {
		t.Fatalf("only %d names", len(table))
	}
	refused := 0
	for _, c := range table {
		got, err := Clean(c.Out)
		if err != nil {
			t.Errorf("%q (from %q) is refused: %v", c.Out, c.In, err)
			continue
		}
		if got != c.Out {
			t.Errorf("%q becomes %q", c.Out, got)
		}
		if _, err := Clean(c.In); err != nil {
			refused++
		}
	}
	if refused < 10 {
		t.Errorf("the table should hold names the server refuses as they are; only %d do", refused)
	}
}

func TestAnAlbumsNameMakesAFolder(t *testing.T) {
	for name, want := range map[string]string{
		"Trip": "Trip", "Köln 2026": "Köln 2026", "Mum / Dad": "Mum ／ Dad", "../../bob": "..／..／bob", "What?": "What？", "etc.": "etc．", " in ": "␠in␠",
		"..": "．．", "con": "con＿", "Con.2026": "Con＿.2026", "a\nb": "a␊b", "a\u202eb": "a\ufffdb", "": "＿", ".keptbox": "＿", "\xff": "\ufffd",
		strings.Repeat("ş", 200): strings.Repeat("ş", 127), strings.Repeat("/", 200): strings.Repeat("／", 85),
	} {
		got := Folder(name)
		if clean, err := Clean(got); got != want || err != nil || clean != got {
			t.Errorf("%q: %q, wanted %q (%v)", name, got, want, err)
		}
	}
}

func FuzzAnAlbumsNameMakesAFolder(f *testing.F) {
	for _, s := range []string{"Trip", " . ", "con .x", "\u0085", strings.Repeat("a ", 200), strings.Repeat(" ", 300)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		got := Folder(name)
		if clean, err := Clean(got); err != nil || clean != got {
			t.Fatalf("%q: %q, %v", name, got, err)
		}
		if clean, err := Clean(name); err == nil && clean != got {
			t.Fatalf("%q is a name, and became %q", name, got)
		}
	})
}
