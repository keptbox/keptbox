package filetypes

import (
	"slices"
	"strings"
	"testing"
)

func TestCleanTakesGroupsAndEndings(t *testing.T) {
	got, err := Clean([]string{" .PDF ", "media", ".pdf", ".tar-1", "Documents"})
	if err != nil || strings.Join(got, "|") != ".pdf|media|.tar-1|documents" {
		t.Fatalf("%q %v", got, err)
	}
	if got := Split(Join(got)); strings.Join(got, "|") != ".pdf|media|.tar-1|documents" {
		t.Fatalf("not as it was after the database: %q", got)
	}
	if got, err := Clean([]string{}); got != nil || err != nil {
		t.Fatalf("none is every kind: %q %v", got, err)
	}
	for _, bad := range []string{"", ".", "pdf", "*", ".p df", ".tar.gz", ".p/df", ".şey", "..", ".-a", "." + strings.Repeat("a", 17), ".a\nb"} {
		if got, err := Clean([]string{bad}); err == nil {
			t.Errorf("%q was taken as %q", bad, got)
		}
	}
	many := make([]string, 31)
	for i := range many {
		many[i] = ".a" + strings.Repeat("b", i%15) + string(rune('a'+i%26))
	}
	if _, err := Clean(many); err == nil {
		t.Error("31 kinds were taken")
	}
}

func TestAllowsGoesByTheLastEnding(t *testing.T) {
	for _, c := range []struct {
		kinds string
		name  string
		want  bool
	}{
		{"", "anything.exe", true}, {"", "none", true},
		{".pdf", "a.pdf", true}, {".pdf", "A.PDF", true}, {".pdf", "a.pdf.exe", false}, {".pdf", "a.exe.pdf", true},
		{".pdf", "pdf", false}, {".pdf", ".pdf", false}, {".pdf", "a.pdfx", false}, {".pdf", "a", false}, {".pdf", "a.zip", false},
		{"media", "a.HEIC", true}, {"media", "a.mov", true}, {"media", "a.pdf", false}, {"media", "a.svg", false}, {"media", "a.media", false},
		{"documents", "a.docx", true}, {"documents", "a.docm", false}, {"documents", "a.jpg", false}, {"documents", "a.html", false},
		{"audio", "a.mp3", true}, {"audio", "Ses 001.M4A", true}, {"audio", "a.amr", true}, {"audio", "a.mp4", false}, {"audio", "a.jpg", false}, {"media", "a.mp3", false}, {"audio media", "a.mov", true},
		{"media .stl", "a.stl", true}, {"media .stl", "a.png", true}, {"media .stl", "a.pdf", false},
	} {
		if got := Allows(Split(c.kinds), c.name); got != c.want {
			t.Errorf("Allows(%q, %q) = %v", c.kinds, c.name, got)
		}
	}
}

var (
	pdf  = "%PDF-1.7\n%\xe2\xe3\xcf\xd3\n1 0 obj"
	exe  = "MZ\x90\x00\x03\x00\x00\x00\x04\x00\x00\x00\xff\xff\x00\x00"
	elf  = "\x7fELF\x02\x01\x01\x00\x00\x00"
	jpg  = "\xff\xd8\xff\xe0\x00\x10JFIF\x00"
	png  = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	webp = "RIFF\x24\x00\x00\x00WEBPVP8 "
	heic = "\x00\x00\x00\x24ftypheic\x00\x00\x00\x00"
	mov  = "\x00\x00\x00\x14ftypqt  "
	zip  = "PK\x03\x04\x14\x00\x00\x00\x08\x00"
	ole  = "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1\x00\x00"
	page = "<!doctype html><script>alert(1)</script>"
	sh   = "#!/bin/sh\nrm -rf /\n"
)

func TestFitsLooksAtTheBeginning(t *testing.T) {
	for _, c := range []struct {
		name, head string
		want       bool
	}{
		{"a.pdf", pdf, true}, {"a.PDF", "\xef\xbb\xbf\r\n" + pdf, true},
		{"a.pdf", zip, false}, {"a.pdf", exe, false}, {"a.pdf", page, false}, {"a.pdf", sh, false}, {"a.pdf", "", false},
		{"a.pdf", exe + pdf, false}, {"a.pdf", zip + pdf, false}, {"a.pdf", page + pdf, false}, // of two kinds at once
		{"a.jpg", jpg, true}, {"a.jpg", png, true}, {"a.jpg", webp, true}, {"a.png", jpg, true}, {"a.jpg", heic, true}, // as messengers name them
		{"a.heic", heic, true}, {"a.mov", mov, true}, {"a.dng", "II*\x00\x08\x00", true}, {"a.mkv", "\x1a\x45\xdf\xa3\x01", true},
		{"a.bmp", "BM\x36\x00\x0c\x00\x00\x00\x00\x00\x36\x00\x00\x00\x28\x00\x00\x00", true}, {"a.bmp", "BMhello, this is text", false},
		{"a.mts", "\x00\x00\x00\x00" + strings.Repeat("\x47"+strings.Repeat("\x00", 191), 3), true},
		{"a.jpg", exe, false}, {"a.jpg", elf, false}, {"a.jpg", page, false}, {"a.jpg", sh, false}, {"a.mp4", zip, false}, {"a.png", pdf, false}, {"a.jpg", "", false},
		{"a.docx", zip, true}, {"a.docx", ole, true}, {"a.docx", exe, false}, {"a.docx", page, false},
		{"a.doc", ole, true}, {"a.doc", `{\rtf1\ansi`, true}, {"a.xls", "<html><table>", true}, {"a.xls", exe, false}, {"a.xls", pdf, false},
		{"a.txt", "Merhaba dünya\n", true}, {"a.txt", "", true}, {"a.txt", "\xff\xfeM\x00e\x00", true}, {"a.txt", exe, false}, {"a.csv", zip, false}, {"a.md", elf, false},
		{"a.txt", "MZ is how the note begins", true},
		{"a.csv", "a\x00;\x001\x00\r\x00\n\x00", true}, {"a.txt", "\x00M\x00e\x00r", true}, {"a.txt", "\x1f\x01i\x00", true}, // UTF-16 that does not say so
		{"a.txt", "\x00\x01\x02\x03", false}, {"a.txt", "a\x00\x00", false}, {"a.txt", strings.Repeat("\x00", 64), false}, {"a.txt", "\x00\xd8a\x00", false}, {"a.txt", "a\x00b", false},
		{"a.xls", "\x09\x00\x04\x00\x02\x00\x10\x00", true}, {"a.wav", "BW64\xff\xff\xff\xffWAVEds64", true}, {"a.aac", "ADIF\x00", true}, {"a.amr", "#!AMR\n\x3c", true}, {"a.mid", "MThd\x00\x00\x00\x06", true}, {"a.aiff", "FORM\x00\x01\x00\x00AIFFCOMM", true}, {"a.aif", "FORM\x00\x01\x00\x00AIFCFVER", true}, {"a.aif", "FORM\x00\x01\x00\x00ILBM", false}, {"a.amr", zip, false}, {"a.mid", page, false}, {"a.oga", "OggS\x00", true}, {"a.m4b", mov, true}, {"a.aac", "\x56\xe0\x40", true}, {"a.m4v", "\x00\x00\x01\xb0\x01", true},
		{"a.zip", zip, true}, {"a.zip", exe, false}, {"a.glb", "glTF\x02\x00\x00\x00", true}, {"a.glb", exe, false},
		{"a.stl", "solid cube", true}, {"a.stl", exe, false}, {"a.whatever", elf, false}, {"a.whatever", "\x00\x01\x02", true},
		{"a.exe", exe, true}, {"a.so", elf, true},
		{"a.mp3", "ID3\x03\x00", true}, {"a.mp3", "\xff\xfb\x90\x44", true}, {"a.mp3", exe, false}, {"a.wav", "RIFF\x24\x00\x00\x00WAVEfmt ", true}, {"a.wav", "RF64\xff\xff\xff\xffWAVEds64", true},
		{"a.key", zip, true}, {"a.key", "-----BEGIN PGP PUBLIC KEY", true}, {"a.key", exe, false}, // Keynote, and a key
	} {
		if got := Fits(c.name, []byte(c.head)); got != c.want {
			t.Errorf("Fits(%q, %.20q) = %v", c.name, c.head, got)
		}
	}
}

// What a group names must be known, or anything at all would pass as one of it.
func TestEveryKindOfAGroupIsLookedAt(t *testing.T) {
	for _, end := range slices.Concat(media, documents, audio) {
		for what, head := range map[string]string{"exe": exe, "elf": elf} {
			if Fits("a"+end, []byte(head)) {
				t.Errorf("a program (%s) passes as %s", what, end)
			}
		}
	}
	for _, end := range slices.Concat(documents, audio) {
		if beginnings[end] == nil {
			t.Errorf("%s is in a group and nothing is known of it", end)
		}
	}
}

func TestHoldsLooksIntoTheZip(t *testing.T) {
	for _, c := range []struct {
		name  string
		files string
		want  bool
	}{
		{"a.docx", "[Content_Types].xml _rels/.rels word/document.xml", true}, {"a.docx", "word/document.xml", false}, {"a.docx", "[Content_Types].xml setup.exe", false},
		{"a.docx", "virus.exe readme.txt", false}, {"a.docx", "xl/workbook.xml", false}, {"a.docx", "", false}, {"a.xlsx", "xl/workbook.xml [Content_Types].xml", true},
		{"a.odt", "mimetype content.xml", true}, {"a.odt", "a/content.xml", false}, {"a.ods", "mimetype META-INF/manifest.xml encrypted-package", true}, // with a password, as LibreOffice writes it
		{"a.doc", "notes.txt", false}, {"a.doc", "[Content_Types].xml word/document.xml", true}, {"a.xls", "[Content_Types].xml xl/workbook.xml", true}, {"a.ppt", "setup.exe", false}, {"a.epub", "mimetype META-INF/container.xml", true},
		{"a.pages", "Index/Document.iwa Metadata/Properties.plist", true}, {"a.pages", "index.xml", true}, {"a.key", "index.apxl.gz", true}, {"a.pages", "index.html", false}, {"a.pages", "x.iwa/setup.exe", false}, {"a.key", "setup.exe", false},
		{"a.zip", "virus.exe", true},
	} {
		if got := Holds(c.name, slices.Values(strings.Fields(c.files))); got != c.want {
			t.Errorf("Holds(%q, %q) = %v", c.name, c.files, got)
		}
	}
	if NeedsDirectory("a.docx", []byte(ole)) || !NeedsDirectory("a.docx", []byte(zip)) || !NeedsDirectory("a.doc", []byte(zip)) || NeedsDirectory("a.doc", []byte(ole)) || NeedsDirectory("a.zip", []byte(zip)) {
		t.Error("which files are looked into")
	}
}

func FuzzFits(f *testing.F) {
	for _, h := range []string{pdf, exe, elf, jpg, png, webp, heic, mov, zip, ole, page, sh, ""} {
		f.Add("a.pdf", []byte(h))
		f.Add("a.jpg", []byte(h))
	}
	f.Fuzz(func(t *testing.T, name string, head []byte) {
		Fits(name, head) // never fails, whatever a stranger sends
		NeedsDirectory(name, head)
		Ends(name, head, head)
		if endingOf(name) == ".pdf" && Fits(name, head) && (isProgram(head) || isZip(head)) {
			t.Fatalf("%q", head)
		}
	})
}

func TestEnds(t *testing.T) {
	record := func(comment string) string { // of a zip with one file
		return "PK\x05\x06\x00\x00\x00\x00\x01\x00\x01\x00\x30\x00\x00\x00\x20\x00\x00\x00" + string([]byte{byte(len(comment)), byte(len(comment) >> 8)}) + comment
	}
	pdf, jpg, ole := "%PDF-1.7\n", "\xff\xd8\xff\xe0", "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"
	for _, c := range []struct {
		name, head, tail string
		want             bool
	}{
		{"a.pdf", pdf, "startxref\n9\n%%EOF", true}, {"a.pdf", pdf, "%%EOF\r\n" + strings.Repeat("\x00", 5000), true}, // filled up by a server
		{"a.pdf", pdf, "%%EOF" + strings.Repeat("x", 1019), true}, {"a.pdf", pdf, "%%EOF" + strings.Repeat("x", 1020), false},
		{"a.pdf", pdf, "", false}, {"a.pdf", pdf, "endobj", false},
		{"a.pdf", pdf, record(""), false}, {"a.pdf", pdf, record("%%EOF"), false}, {"a.pdf", pdf, record(strings.Repeat("c", 65530) + "%%EOF"), false},
		{"a.pdf", pdf, record("") + "\nendstream\n%%EOF", true},
		{"a.jpg", jpg, "\xff\xd9", true}, {"a.jpg", jpg, "", true}, {"a.jpg", jpg, record(""), false}, {"a.jpg", jpg, record("") + "x", false},
		{"a.jpg", jpg, record("") + strings.Repeat("PK\x05\x06", 3), false}, {"a.jpg", jpg, "PK\x05\x06", true}, {"a.jpg", jpg, record("abc")[:24], true},
		{"a.txt", "text", record(""), false}, {"a.mp3", "ID3", record("") + "x", false},
		{"a.doc", ole, record("") + strings.Repeat("\x00", 512), true}, {"a.doc", ole, record(""), false}, // a table of Excel in it
		{"a.xls", "PK\x03\x04", record(""), true}, {"a.docx", "PK\x03\x04", record(""), true}, {"a.key", "PK\x03\x04", record(""), true}, {"a.zip", "PK\x03\x04", record(""), true},
		{"a.sketch", "PK\x03\x04", record(""), true}, {"a.thing", "MZ", record(""), true}, // a kind not known here
	} {
		if got := Ends(c.name, []byte(c.head), []byte(c.tail)); got != c.want {
			t.Errorf("Ends(%q, %q, %.40q) = %v", c.name, c.head, c.tail, got)
		}
	}
	if len(record(strings.Repeat("c", 1<<16-1))) != TailLen {
		t.Error("the longest comment is not in what is looked at")
	}
}
