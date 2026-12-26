// Package filetypes says which kinds of files an upload link takes (ADR 0112): by the end of the name, and by whether a
// file begins as one of that kind does. A name alone is what the sender says.
package filetypes

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Three groups, and else the ending of a name with its dot: ".pdf".
const (
	Media     = "media"     // photos and videos
	Audio     = "audio"     // music, and what a phone records
	Documents = "documents" // texts, tables, slides; none that carries macros
)

// Max is how many a link may name, and maxEnding how long an ending may be without its dot.
const (
	Max       = 30
	maxEnding = 16
)

// HeadLen is how much of a file's beginning Fits looks at, and TailLen how much of its end Ends looks at: as far back as a
// zip's last record can be, before the longest comment.
const (
	HeadLen = 4096
	TailLen = zipEnd + 1<<16 - 1
	zipEnd  = 22
)

var ErrInvalid = errors.New("invalid kinds of files")

var media = []string{
	".jpg", ".jpeg", ".jpe", ".jfif", ".png", ".gif", ".webp", ".bmp", ".tif", ".tiff", ".heic", ".heif", ".avif", ".jxl",
	".dng", ".cr2", ".cr3", ".nef", ".arw", ".raf", ".orf", ".rw2", ".pef", ".srw",
	".mp4", ".m4v", ".mov", ".3gp", ".3g2", ".mkv", ".webm", ".avi", ".mpg", ".mpeg", ".mts", ".m2ts", ".wmv", ".flv", ".ogv",
}

var audio = []string{
	".mp3", ".m4a", ".m4b", ".aac", ".flac", ".wav", ".ogg", ".oga", ".opus", ".wma", ".aif", ".aiff", ".mid", ".midi", ".amr",
}

var documents = []string{
	".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".pps", ".ppsx", ".odt", ".ods", ".odp", ".rtf", ".txt", ".md",
	".csv", ".tsv", ".epub", ".pages", ".numbers", ".key",
}

// Clean is the kinds as they are kept: lower case, each once, in the order given. Nil for none, which is every kind.
func Clean(kinds []string) ([]string, error) {
	var out []string
	for _, k := range kinds {
		k = strings.ToLower(strings.TrimSpace(k))
		if k != Media && k != Audio && k != Documents && !ending(k) {
			return nil, fmt.Errorf("%w: %q is none of %q, %q and %q, nor an ending such as \".pdf\"", ErrInvalid, k, Media, Audio, Documents)
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
		if len(out) > Max {
			return nil, fmt.Errorf("%w: at most %d", ErrInvalid, Max)
		}
	}
	return out, nil
}

// ending is a dot and then letters and digits, with _, + or - among them. One dot: of "a.tar.gz" only ".gz" counts.
func ending(k string) bool {
	if len(k) < 2 || len(k) > maxEnding+1 || k[0] != '.' {
		return false
	}
	for i, c := range []byte(k[1:]) {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || i > 0 && (c == '_' || c == '+' || c == '-')) {
			return false
		}
	}
	return true
}

// Join and Split are how the kinds stand in the database. None of them has a space in it.
func Join(kinds []string) string { return strings.Join(kinds, " ") }
func Split(kept string) []string { return strings.Fields(kept) }

// endingOf is the last dot of a name and what follows. A name that is nothing but an ending has none: with a number after
// it, as a second one of it gets, it would be of no kind.
func endingOf(name string) string {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 {
		return ""
	}
	return strings.ToLower(name[i:])
}

// Allows says whether a file of this name is of one of the kinds. No kinds: every file is.
func Allows(kinds []string, name string) bool {
	if len(kinds) == 0 {
		return true
	}
	end := endingOf(name)
	return end != "" && (slices.Contains(kinds, end) ||
		slices.Contains(kinds, Media) && slices.Contains(media, end) ||
		slices.Contains(kinds, Audio) && slices.Contains(audio, end) ||
		slices.Contains(kinds, Documents) && slices.Contains(documents, end))
}

// Fits says whether a file can be what its name says, by its beginning: the first HeadLen bytes, or all of a shorter one.
// Photos and films stand for each other, as phones and messengers give them each other's endings. Of an ending that is not
// known here only that the file is no program is looked at. It cannot say that a file is harmless: a true PDF may do harm
// where it is opened. Ends looks at the other end.
func Fits(name string, head []byte) bool {
	end := endingOf(name)
	if slices.Contains(media, end) {
		return isMedia(head)
	}
	if fits, known := beginnings[end]; known {
		return fits(head)
	}
	return slices.Contains(programs, end) || !isProgram(head)
}

// Ends says whether a file that Fits also ends as one of its kind: head is what Fits had, tail the last TailLen bytes or
// all of a shorter one. A zip is read from its end, so one with a line of a PDF or a whole photo before it begins as the
// one and opens as the other. And a PDF has its mark at the end too, in the last 1024 bytes as its readers ask.
func Ends(name string, head, tail []byte) bool {
	end := endingOf(name)
	if _, known := beginnings[end]; !known && !slices.Contains(media, end) || isZip(head) {
		return true // it may be a zip, or is one and says so
	}
	if endsAsZip(tail, slices.Contains(holders, end)) {
		return false
	}
	if end == ".pdf" {
		t := bytes.TrimRight(tail, "\x00 \t\r\n")
		return bytes.Contains(t[max(0, len(t)-1024):], []byte("%%EOF"))
	}
	return true
}

// holders are kinds that may have a whole zip in them as it is, near the end: a table in an old Word file, a file attached
// to a PDF. Theirs is not the last thing in the file.
var holders = []string{
	".pdf", ".doc", ".xls", ".ppt", ".pps", ".docx", ".xlsx", ".pptx", ".ppsx", ".rar", ".cbr", ".7z", ".gz", ".tgz", ".xz", ".bz2", ".zst",
	".blend", ".psd",
}

// endsAsZip looks for the record a zip ends with. last: only one that is the last thing in the file, its comment included;
// else also with something after it, which many programs that open zips put up with.
func endsAsZip(tail []byte, last bool) bool {
	for i := bytes.LastIndex(tail, []byte("PK\x05\x06")); i >= 0; i = bytes.LastIndex(tail[:i], []byte("PK\x05\x06")) {
		r := tail[i:]
		if len(r) < zipEnd {
			continue
		}
		after := len(r) - zipEnd - int(binary.LittleEndian.Uint16(r[20:]))
		oneDisk := binary.LittleEndian.Uint32(r[4:]) == 0 && bytes.Equal(r[8:10], r[10:12])
		if after == 0 || !last && after > 0 && oneDisk {
			return true
		}
	}
	return false
}

// NeedsDirectory says that the name is of a kind that is a zip with certain things in it: any other zip begins the same.
func NeedsDirectory(name string, head []byte) bool {
	_, ok := inside[endingOf(name)]
	return ok && isZip(head)
}

// Holds says whether what is in the zip (its files' names) is what is in one of the kind that the name says.
func Holds(name string, files func(yield func(string) bool)) bool {
	want := slices.Clone(inside[endingOf(name)])
	for f := range files {
		if want = slices.DeleteFunc(want, func(is func(string) bool) bool { return is(f) }); len(want) == 0 {
			return true
		}
	}
	return len(want) == 0
}

func named(want ...string) func(string) bool {
	return func(f string) bool { return slices.Contains(want, f) }
}

func office(folder string) []func(string) bool {
	return []func(string) bool{named("[Content_Types].xml"), func(f string) bool { return strings.HasPrefix(f, folder) }}
}

var (
	word, excel, slides = office("word/"), office("xl/"), office("ppt/")
	open                = []func(string) bool{named("content.xml", "encrypted-package")} // the second: all of it, under a password
	apple               = []func(string) bool{func(f string) bool {
		return strings.HasSuffix(f, ".iwa") || f == "Index.zip" || strings.HasSuffix(f, "/Index.zip") ||
			slices.Contains([]string{"index.xml", "index.xml.gz", "index.apxl", "index.apxl.gz"}, f) // until 2013
	}}
)

// inside is what a zip of a kind holds, each of it. An old ending may stand on a file of the newer kind.
var inside = map[string][]func(string) bool{
	".docx": word, ".xlsx": excel, ".pptx": slides, ".ppsx": slides, ".doc": word, ".xls": excel, ".ppt": slides, ".pps": slides,
	".odt": open, ".ods": open, ".odp": open, ".epub": {named("META-INF/container.xml")}, ".pages": apple, ".numbers": apple, ".key": apple,
}

type beginning = func(head []byte) bool

func starts(with ...string) beginning {
	return func(head []byte) bool {
		return slices.ContainsFunc(with, func(w string) bool { return bytes.HasPrefix(head, []byte(w)) })
	}
}

func either(all ...beginning) beginning {
	return func(head []byte) bool { return slices.ContainsFunc(all, func(b beginning) bool { return b(head) }) }
}

var (
	isZip  = starts("PK\x03\x04", "PK\x05\x06")
	isOLE  = starts("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1") // Word, Excel, PowerPoint until 2003, and a newer one with a password
	isRTF  = starts(`{\rtf`)
	isRIFF = func(kind string) beginning {
		return func(h []byte) bool {
			return len(h) >= 12 && slices.Contains([]string{"RIFF", "RF64", "BW64", "RIFX"}, string(h[:4])) && string(h[8:12]) == kind
		}
	}
	isMedia = either(
		starts("\xff\xd8\xff", "\x89PNG\r\n\x1a\n", "GIF87a", "GIF89a", "\xff\x0a", "\x00\x00\x00\x0cJXL \r\n\x87\n",
			"II*\x00", "MM\x00*", "II+\x00", "MM\x00+", "IIU\x00", "IIRO", "IIRS", "MMOR", "FUJIFILMCCD-RAW",
			"\x1a\x45\xdf\xa3", "\x00\x00\x01\xba", "\x00\x00\x01\xb3", "\x00\x00\x01\xb0", "\x30\x26\xb2\x75\x8e\x66\xcf\x11", "FLV\x01", "OggS"),
		isRIFF("WEBP"), isRIFF("AVI "), isBMP, isMP4, isTS)
	isText = func(h []byte) bool {
		if starts("\xff\xfe", "\xfe\xff")(h) {
			return !isProgram(h) // UTF-16 has zeros in it
		}
		return (bytes.IndexByte(h, 0) < 0 || isUTF16(h)) && !isPDF(h) && !isZip(h) && !isOLE(h)
	}
	isOldOffice = either(isOLE, isZip, isRTF, isText) // programs write tables of a web page or of a text and call them .xls
	isAudio     = either(starts("ID3", "ADIF", "#!AMR", "MThd", "fLaC", "OggS", "\x30\x26\xb2\x75\x8e\x66\xcf\x11"), isRIFF("WAVE"), isMP4, isAIFF,
		func(h []byte) bool { // a frame of MP3 or AAC
			return len(h) > 1 && (h[0] == 0xff && h[1]&0xe0 == 0xe0 && h[1] != 0xff || h[0] == 0x56 && h[1]&0xe0 == 0xe0)
		})
)

// isUTF16 is a text in two bytes a letter that does not say so with a mark: some programs write their tables that way. Half
// of it or more must be plain letters, for a few bytes of anything can be read as rare ones.
func isUTF16(h []byte) bool {
	if len(h)%2 != 0 {
		return false
	}
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		plain, odd := 0, false
		for i := 0; i < len(h) && !odd; i += 2 {
			c := rune(order.Uint16(h[i:]))
			odd = c < ' ' && c != '\t' && c != '\r' && c != '\n' || c == 0xfffe || c == 0xffff
			if utf16.IsSurrogate(c) { // the first of two, unless what is looked at ends between them
				i += 2
				odd = c >= 0xdc00 || i < len(h) && utf16.DecodeRune(c, rune(order.Uint16(h[i:]))) == utf8.RuneError
			} else if c < 0x7f {
				plain++
			}
		}
		if !odd && plain*4 >= len(h) {
			return true
		}
	}
	return false
}

// isPDF: from the first byte on, after white space. Readers take one that begins later as well, and so a file that is
// also something else; a link does not.
func isPDF(h []byte) bool {
	return bytes.HasPrefix(bytes.TrimLeft(bytes.TrimPrefix(h, []byte("\xef\xbb\xbf")), " \t\r\n"), []byte("%PDF-"))
}

func isAIFF(h []byte) bool {
	return len(h) >= 12 && string(h[:4]) == "FORM" && (string(h[8:12]) == "AIFF" || string(h[8:12]) == "AIFC")
}

func isBMP(h []byte) bool {
	return len(h) >= 18 && h[0] == 'B' && h[1] == 'M' && h[15] == 0 && h[16] == 0 && h[17] == 0 // then the length of its header
}

// isMP4 is MP4, MOV, 3GP, HEIC, AVIF, CR3: boxes, each its length and then its name.
func isMP4(h []byte) bool {
	return len(h) >= 8 && slices.Contains([]string{"ftyp", "moov", "mdat", "wide", "free", "skip", "pnot", "styp"}, string(h[4:8]))
}

// isTS is a camera's transport stream: packets of 188 bytes, or of 192 with the time before each.
func isTS(h []byte) bool {
	for _, p := range [][2]int{{0, 188}, {4, 192}} {
		if len(h) > p[0]+2*p[1] && h[p[0]] == 0x47 && h[p[0]+p[1]] == 0x47 && h[p[0]+2*p[1]] == 0x47 {
			return true
		}
	}
	return false
}

// isProgram is one of Windows, Linux or macOS (or Java, which begins as those of macOS do).
func isProgram(h []byte) bool {
	return starts("\x7fELF", "\xfe\xed\xfa\xce", "\xfe\xed\xfa\xcf", "\xce\xfa\xed\xfe", "\xcf\xfa\xed\xfe", "\xca\xfe\xba\xbe")(h) ||
		bytes.HasPrefix(h, []byte("MZ")) && (bytes.IndexByte(h, 0) >= 0 || !utf8.Valid(h))
}

// programs are endings of files that may well be one.
var programs = []string{
	".exe", ".dll", ".com", ".scr", ".sys", ".ocx", ".cpl", ".drv", ".efi", ".msi", ".bin", ".run", ".elf", ".so", ".o", ".ko",
	".out", ".appimage", ".dylib", ".class", ".pyd", ".node", ".xll", ".mui", ".ax",
}

var beginnings = map[string]beginning{
	".pdf": isPDF, ".doc": isOldOffice, ".xls": either(isOldOffice, starts("\x09\x00\x04\x00", "\x09\x02\x06\x00", "\x09\x04\x06\x00")), // the last: Excel until 4
	".ppt": either(isOLE, isZip), ".pps": either(isOLE, isZip),
	".docx": either(isZip, isOLE), ".xlsx": either(isZip, isOLE), ".pptx": either(isZip, isOLE), ".ppsx": either(isZip, isOLE),
	".odt": isZip, ".ods": isZip, ".odp": isZip, ".epub": isZip, ".pages": isZip, ".numbers": isZip,
	".key": either(isZip, isText), // of Keynote, or a key as text
	".rtf": isRTF, ".txt": isText, ".md": isText, ".csv": isText, ".tsv": isText, ".json": isText, ".xml": isText, ".svg": isText,
	".srt": isText, ".ics": isText, ".vcf": isText, ".obj": isText, ".mtl": isText, ".gltf": isText, ".gcode": isText,
	".zip": isZip, ".3mf": isZip, ".cbz": isZip, ".apk": isZip, ".jar": isZip,
	".rar": starts("Rar!\x1a\x07"), ".cbr": either(starts("Rar!\x1a\x07"), isZip), ".7z": starts("7z\xbc\xaf\x27\x1c"),
	".gz": starts("\x1f\x8b"), ".tgz": starts("\x1f\x8b"), ".xz": starts("\xfd7zXZ\x00"), ".bz2": starts("BZh"), ".zst": starts("\x28\xb5\x2f\xfd"),
	".glb": starts("glTF"), ".blend": starts("BLENDER", "\x1f\x8b", "\x28\xb5\x2f\xfd"), ".psd": starts("8BPS"),
}

func init() {
	for _, end := range audio { // like photos and videos, they stand for each other
		beginnings[end] = isAudio
	}
}
