package tags

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSongsSayWhatTheyAre(t *testing.T) {
	want := Song{Title: "Yaz Akşamı", Artist: "Deniz Kaya", Album: "Kıyı", AlbumArtist: "Çeşitli", Track: 3, Disc: 2, Year: 2024}
	for name, picture := range map[string]bool{"v23.mp3": true, "v24.mp3": true, "song.m4a": true, "song.flac": true, "song.ogg": false, "song.opus": false} {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		want.Picture = picture
		if got := Read(bytes.NewReader(b)); got != want {
			t.Errorf("%s: %+v", name, got)
		}
		pic := Picture(bytes.NewReader(b))
		if !picture {
			if pic != nil {
				t.Errorf("%s: a picture from nowhere", name)
			}
			continue
		}
		if img, err := png.Decode(bytes.NewReader(pic)); err != nil || img.Bounds().Dx() != 64 {
			t.Errorf("%s: %d bytes, %v", name, len(pic), err)
		}
	}
	// The old way: the last 128 bytes.
	old := make([]byte, 600+128)
	copy(old, "\xff\xfb")
	end := old[600:]
	copy(end, "TAG")
	copy(end[3:], "Eski")
	copy(end[33:], "Deniz Kaya")
	copy(end[93:], "1999")
	end[126] = 3
	if got := Read(bytes.NewReader(old)); got != (Song{Title: "Eski", Artist: "Deniz Kaya", Year: 1999, Track: 3}) {
		t.Errorf("the old way: %+v", got)
	}
}

func id3(version byte, frames ...[]byte) []byte {
	body := bytes.Join(frames, nil)
	n := len(body)
	return append([]byte{'I', 'D', '3', version, 0, 0, byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}, body...)
}

func frame3(name string, body ...byte) []byte {
	return append(append([]byte(name), binary.BigEndian.AppendUint32(nil, uint32(len(body)))...), append([]byte{0, 0}, body...)...)
}

func TestWrittenOtherwise(t *testing.T) {
	utf16le := []byte{1, 0xff, 0xfe, 'A', 0, 0x5f, 0x01, 0, 0, 'B', 0}
	for what, c := range map[string]struct {
		b    []byte
		want Song
	}{
		"two bytes a letter, the first of two values": {id3(3, frame3("TIT2", utf16le...)), Song{Title: "Aş"}},
		"one byte a letter":                           {id3(3, frame3("TPE1", 0, 'M', 0xfc, 'l')), Song{Artist: "Mül"}},
		"UTF-8 called something else":                 {id3(3, frame3("TPE1", append([]byte{0}, "Şebnem"...)...)), Song{Artist: "Şebnem"}},
		"the short names of version 2":                {id3(2, append([]byte{'T', 'T', '2', 0, 0, 3}, 0, 'O', 'K')), Song{Title: "OK"}},
		"a version 4 frame with a version 3 size": {id3(4, frame3("TIT2", append([]byte{3}, strings.Repeat("x", 199)...)...), frame3("TALB", 3, 'A')),
			Song{Title: strings.Repeat("x", 199), Album: "A"}},
		"a line turned around and one broken": {id3(3, frame3("TIT2", append([]byte{3}, "a\u202eb\nc"...)...)), Song{Title: "a b c"}},
		"far too long":                        {id3(3, frame3("TIT2", append([]byte{0}, strings.Repeat("y", 5000)...)...)), Song{Title: strings.Repeat("y", 300)}},
		"a number that is none":               {id3(3, frame3("TRCK", append([]byte{0}, "-4/9"...)...), frame3("TPE1", 0, 'Z')), Song{Artist: "Z"}},
		"cut in the middle":                   {id3(3, frame3("TIT2", 0, 'O', 'K'), frame3("TPE1", 0, 'Z', 'Z'))[:25], Song{Title: "OK"}},
	} {
		if got := Read(bytes.NewReader(append(c.b, make([]byte, 0)...))); got != c.want {
			t.Errorf("%s: %+v", what, got)
		}
	}
}

// The front cover, not the picture of the artist before it.
func TestTheFrontCoverIsTaken(t *testing.T) {
	apic := func(kind byte, pic string) []byte {
		return frame3("APIC", append([]byte("\x00image/png\x00"+string(kind)+"said\x00"), pic...)...)
	}
	b := id3(3, apic(8, "artist"), apic(3, "cover"), apic(4, "back"))
	if got := string(Picture(bytes.NewReader(b))); got != "cover" {
		t.Fatalf("%q", got)
	}
}

func TestOggComments(t *testing.T) {
	vec := func(b string) []byte { return append(binary.LittleEndian.AppendUint32(nil, uint32(len(b))), b...) }
	pic := binary.BigEndian.AppendUint32(nil, 3)
	pic = append(pic, 0, 0, 0, 0, 0, 0, 0, 0)
	pic = append(pic, make([]byte, 16)...)
	cover := strings.Repeat("cover", 200)
	pic = append(binary.BigEndian.AppendUint32(pic, uint32(len(cover))), cover...)
	packet := append([]byte("OpusTags"), vec("maker")...)
	packet = binary.LittleEndian.AppendUint32(packet, 2)
	packet = append(append(packet, vec("title=Liman")...), vec("METADATA_BLOCK_PICTURE="+base64.StdEncoding.EncodeToString(pic))...)
	page := func(sizes []byte, body []byte) []byte {
		h := append([]byte("OggS"), make([]byte, 22)...)
		return append(append(append(h, byte(len(sizes))), sizes...), body...)
	}
	// The packet over two pages.
	b := page([]byte{8}, []byte("OpusHead"))
	b = append(b, page([]byte{255, 255}, packet[:510])...)
	rest := packet[510:]
	var sizes []byte
	for n := len(rest); ; n -= 255 {
		if n < 255 {
			sizes = append(sizes, byte(n))
			break
		}
		sizes = append(sizes, 255)
	}
	b = append(b, page(sizes, rest)...)
	if got := Read(bytes.NewReader(b)); got != (Song{Title: "Liman", Picture: true}) {
		t.Fatalf("%+v", got)
	}
	if got := string(Picture(bytes.NewReader(b))); got != cover {
		t.Fatalf("%d bytes", len(got))
	}
}

func FuzzRead(f *testing.F) {
	files, _ := filepath.Glob("testdata/*.*")
	for _, name := range files {
		b, _ := os.ReadFile(name)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		s := Read(bytes.NewReader(b))
		if len([]rune(s.Title)) > longest || strings.ContainsAny(s.Title, "\x00\n") {
			t.Fatalf("%q", s.Title)
		}
		if p := Picture(bytes.NewReader(b)); len(p) > len(b) {
			t.Fatal("more than there is")
		}
	})
}
