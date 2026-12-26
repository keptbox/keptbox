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
	"unicode/utf16"
)

func TestSongsSayWhatTheyAre(t *testing.T) {
	want := Song{Title: "Yaz Akşamı", Artist: "Deniz Kaya", Album: "Kıyı", AlbumArtist: "Çeşitli", Track: 3, Disc: 2, Year: 2024}
	for name, picture := range map[string]bool{"v23.mp3": true, "v24.mp3": true, "song.m4a": true, "song.flac": true, "song.ogg": false, "song.opus": false} {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		want.Picture = picture
		got := Read(bytes.NewReader(b))
		if got.Length < 290 || got.Length > 370 { // 0.3 seconds, and what an MP3 is filled up with
			t.Errorf("%s plays %d ms", name, got.Length)
		}
		if got.Length = 0; got != want {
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

// Much is written with a zero after each text, as ffmpeg does. The numbers were lost by it, and an album stood in the order
// of its titles (the trial on Android 13, 2026-12-26).
func TestNumbersWithAZeroBehindThem(t *testing.T) {
	want := Song{Title: "Yaz", Track: 7, Disc: 2, Year: 2024}
	for kind, in := range map[byte]func(string) []byte{
		0: func(s string) []byte { return append([]byte(s), 0) },
		1: func(s string) []byte { return append(utf16le("\ufeff"+s), 0, 0) },
		3: func(s string) []byte { return append([]byte(s), 0) },
	} {
		text := func(name, s string) []byte { return frame3(name, append([]byte{kind}, in(s)...)...) }
		if got := Read(bytes.NewReader(append(id3(4, text("TIT2", "Yaz"), text("TRCK", "7"), text("TPOS", "2"), text("TDRC", "2024")), make([]byte, 64)...))); got != want {
			t.Errorf("written as %d: %+v", kind, got)
		}
	}
}

func utf16le(s string) (b []byte) {
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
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

// How long it plays (the owner, 2026-12-25), from the few bytes that say so and never by reading the whole file.
func TestHowLongItPlays(t *testing.T) {
	file := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	wav := func(rate uint32, said uint32, data int) []byte {
		b := append([]byte("RIFF\x00\x00\x00\x00WAVELIST\x03\x00\x00\x00abc\x00fmt \x10\x00\x00\x00\x01\x00\x01\x00"), 0x40, 0x1f, 0, 0) // a part of an odd length first
		b = append(binary.LittleEndian.AppendUint32(b, rate), 1, 0, 8, 0)
		return append(binary.LittleEndian.AppendUint32(append(b, "data"...), said), make([]byte, data)...)
	}
	big := append([]byte("fLaC\x00\x00\x00\x22"), make([]byte, 34)...)
	big[8+10], big[8+11], big[8+12] = 0x0a, 0xc4, 0x42 // 44100 a second
	big[8+13] = 0xff                                   // and more samples than 32 bits hold
	plain, vbr := file("plain.mp3"), file("vbr.mp3")
	for what, c := range map[string]struct {
		b        []byte
		from, to int64
	}{
		"an MP3 of one rate that does not say":         {plain, 12300, 12700},
		"the same with an old tag at its end":          {join(plain, []byte("TAG"), make([]byte, 125)), 12300, 12700},
		"with a tag and empty room before it":          {join(id3(3, frame3("TIT2", 0, 'O')), make([]byte, 3000), plain), 12300, 12700},
		"an MP3 whose rate changes, which says":        {vbr, 2950, 3150},
		"the same without saying: better nothing":      {vbr[bytes.LastIndex(vbr[:2000], []byte("Xing"))+500:], 0, 0},
		"sound as it is":                               {wav(8000, 12000, 12000), 1500, 1500},
		"written while it came, its length never said": {wav(8000, 0xffffffff, 12000), 1500, 1500},
		"FLAC inside Ogg, where the last page says it": {file("flac.oga"), 1200, 1200},
		"at no speed at all":                           {wav(0, 12000, 12000), 0, 0},
		"longer than a week":                           {big, 0, 0},
		"an MP3's first letters and nothing":           {[]byte("\xff\xfb\x90\x00 nothing more of it here"), 0, 0},
	} {
		if got := Read(bytes.NewReader(c.b)).Length; got < c.from || got > c.to {
			t.Errorf("%s: %d ms, not %d to %d", what, got, c.from, c.to)
		}
	}
}

// What stands on the page of the song that plays. The numbers are those ffprobe gives for the same files.
func TestHowTheSoundIsWritten(t *testing.T) {
	file := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for name, want := range map[string]Sound{
		"song.flac": {Format: "FLAC", Rate: 44100, Bits: 16},
		"fine.flac": {Format: "FLAC", Rate: 96000, Bits: 24},
		"flac.oga":  {Format: "FLAC", Rate: 8000, Bits: 16},
		"fine.m4a":  {Format: "ALAC", Rate: 96000, Bits: 24},
		"fine.wav":  {Format: "WAV", Rate: 48000, Bits: 24},
		"fine.aiff": {Format: "AIFF", Rate: 44100, Bits: 24},
		"plain.mp3": {Format: "MP3", Rate: 8000, Bitrate: 8000},
		"v23.mp3":   {Format: "MP3", Rate: 44100, Bitrate: 32000}, // its table lies in a larger piece than the sound's
		"v24.mp3":   {Format: "MP3", Rate: 44100, Bitrate: 32000},
		"vbr.mp3":   {Format: "MP3", Rate: 44100, Bitrate: 36525},
		"song.m4a":  {Format: "AAC", Rate: 44100, Bitrate: 31804},
		"bare.aac":  {Format: "AAC", Rate: 44100},
		"song.ogg":  {Format: "Vorbis", Rate: 44100, Bitrate: 80000},
		"song.opus": {Format: "Opus", Rate: 48000},
		"cover.png": {},
	} {
		if got := SoundOf(bytes.NewReader(file(name))); got != want {
			t.Errorf("%s: %+v, not %+v", name, got, want)
		}
	}
	long := append(file("plain.mp3"), file("plain.mp3")...)
	for what, c := range map[string]struct {
		b    []byte
		want Sound
	}{
		"nothing":                 {nil, Sound{}},
		"words":                   {[]byte("This is a letter, and no song at all."), Sound{}},
		"a tag, then the song":    {bytes.Join([][]byte{id3(3, frame3("TIT2", 0, 'O')), make([]byte, 3000), long}, nil), Sound{Format: "MP3", Rate: 8000, Bitrate: 8000}},
		"a WAV cut off":           {file("fine.wav")[:20], Sound{Format: "WAV"}},
		"a FLAC cut off":          {file("fine.flac")[:16], Sound{Format: "FLAC"}},
		"a WAV of no known speed": {append(append([]byte{}, file("fine.wav")[:24]...), append([]byte{0xff, 0xff, 0xff, 0xff}, file("fine.wav")[28:]...)...), Sound{Format: "WAV", Bits: 24}},
	} {
		if got := SoundOf(bytes.NewReader(c.b)); got != c.want {
			t.Errorf("%s: %+v, not %+v", what, got, c.want)
		}
	}
}

func box(kind string, parts ...[]byte) []byte {
	b := bytes.Join(parts, nil)
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(8+len(b))), kind...), b...)
}

// mp4a is a song in an MP4 as far as it says how it is written: what lies in the track, what its first line gives as the rate, its
// average, and the few bytes the player is set up with.
func mp4a(kind byte, rate uint32, average uint32, setup []byte) []byte {
	about := append([]byte{4, byte(13 + 2 + len(setup)), kind, 0x15, 0, 0, 0, 0, 0, 0, 0}, binary.BigEndian.AppendUint32(nil, average)...)
	about = append(append(about, 5, byte(len(setup))), setup...)
	esds := append([]byte{0, 0, 0, 0, 3, byte(3 + len(about)), 0, 1, 0}, about...)
	entry := append(make([]byte, 24), binary.BigEndian.AppendUint32(nil, rate<<16)...)
	return box("trak", box("mdia", box("hdlr", make([]byte, 8), []byte("soun"), make([]byte, 12)),
		box("minf", box("stbl", box("stsd", []byte{0, 0, 0, 0, 0, 0, 0, 1}, box("mp4a", entry, box("esds", esds)))))))
}

func mp4of(sound int, tracks ...[]byte) []byte {
	seconds := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(make([]byte, 12), 1000), 4000)
	return bytes.Join([][]byte{box("ftyp", []byte("M4A \x00\x00\x00\x00")), box("moov", append([][]byte{box("mvhd", seconds, make([]byte, 80))}, tracks...)...), box("mdat", make([]byte, sound))}, nil)
}

// What a review of 0.10.5 found said wrongly. Where the file is not clear about it, nothing is said.
func TestTheSoundIsNotGuessed(t *testing.T) {
	aac := []byte{0x12, 0x10}                  // AAC, 44,100, two channels
	he := []byte{0x13, 0x90, 0x56, 0xe5, 0xa0} // 22,050 to begin with, 44,100 once it is unfolded, said at the end
	first := []byte{0x2b, 0x92, 0x08, 0x00}    // the same said first (kind 5)
	silent := []byte{0x13, 0x90}               // 22,050, and whether it unfolds only the sound itself shows
	high := []byte{0x10, 0x10}                 // 96,000: more than the line of the track can say
	for name, c := range map[string]struct {
		b    []byte
		want Sound
	}{
		"AAC":                        {mp4of(40000, mp4a(0x40, 44100, 0, aac)), Sound{Format: "AAC", Rate: 44100, Bitrate: 80000}},
		"its own average counts":     {mp4of(40000, mp4a(0x40, 44100, 64000, aac)), Sound{Format: "AAC", Rate: 44100, Bitrate: 64000}},
		"two tracks, and no average": {mp4of(40000, mp4a(0x40, 44100, 0, aac), mp4a(0x40, 44100, 0, aac)), Sound{Format: "AAC", Rate: 44100}},
		"96 kHz":                     {mp4of(40000, mp4a(0x40, 48000, 0, high)), Sound{Format: "AAC", Rate: 96000, Bitrate: 80000}},
		"HE-AAC":                     {mp4of(40000, mp4a(0x40, 22050, 0, he)), Sound{Format: "AAC", Rate: 44100, Bitrate: 80000}},
		"HE-AAC, said first":         {mp4of(40000, mp4a(0x40, 22050, 0, first)), Sound{Format: "AAC", Rate: 44100, Bitrate: 80000}},
		"perhaps HE-AAC":             {mp4of(40000, mp4a(0x40, 22050, 0, silent)), Sound{Format: "AAC", Bitrate: 80000}},
		"MP3 in an MP4":              {mp4of(40000, mp4a(0x6b, 44100, 0, nil)), Sound{Format: "MP3", Rate: 44100, Bitrate: 80000}},
		"something else in there":    {mp4of(40000, mp4a(0xdd, 44100, 0, nil)), Sound{}},
	} {
		if got := SoundOf(bytes.NewReader(c.b)); got != c.want {
			t.Errorf("%s: %+v, not %+v", name, got, c.want)
		}
	}

	wav := func(bits, valid, kind uint16) []byte {
		h := binary.LittleEndian.AppendUint16(nil, 0xfffe)
		h = binary.LittleEndian.AppendUint16(h, 1)
		h = binary.LittleEndian.AppendUint32(h, 192000)
		h = binary.LittleEndian.AppendUint32(h, 192000*uint32(bits)/8)
		h = binary.LittleEndian.AppendUint16(h, bits/8)
		h = binary.LittleEndian.AppendUint16(h, bits)
		h = binary.LittleEndian.AppendUint16(h, 22)
		h = binary.LittleEndian.AppendUint16(h, valid)
		h = binary.LittleEndian.AppendUint32(h, 0)
		h = append(binary.LittleEndian.AppendUint16(h, kind), "\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"...)
		return bytes.Join([][]byte{[]byte("RIFF\x00\x00\x00\x00WAVEfmt \x28\x00\x00\x00"), h, []byte("data\x08\x00\x00\x00"), make([]byte, 8)}, nil)
	}
	for _, c := range []struct {
		bits, valid, kind uint16
		want              int
	}{{32, 24, 1, 24}, {24, 24, 1, 24}, {32, 32, 3, 32}, {24, 0, 1, 24}, {16, 24, 1, 16}, {16, 16, 2, 0}} {
		if got := SoundOf(bytes.NewReader(wav(c.bits, c.valid, c.kind))); got != (Sound{Format: "WAV", Rate: 192000, Bits: c.want}) {
			t.Errorf("a WAV of %d bits in %d, kind %d: %+v", c.valid, c.bits, c.kind, got)
		}
	}

	// An AIFF can be packed too, and says how.
	fine, err := os.ReadFile(filepath.Join("testdata", "fine.aiff"))
	if err != nil {
		t.Fatal(err)
	}
	comm := bytes.Index(fine, []byte("COMM"))
	for how, bits := range map[string]int{"NONE": 24, "sowt": 24, "ima4": 0, "ulaw": 0} {
		b := bytes.Join([][]byte{fine[:8], []byte("AIFC"), []byte("COMM\x00\x00\x00\x18"), fine[comm+8 : comm+26], []byte(how), {0, 0}, fine[comm+26:]}, nil)
		if got := SoundOf(bytes.NewReader(b)); got != (Sound{Format: "AIFF", Rate: 44100, Bits: bits}) {
			t.Errorf("an AIFF packed as %s: %+v", how, got)
		}
	}

	// Pieces of 64, 192, 192 and 64 kbit, twice: at the beginning and in the middle they are the same.
	run := func(low byte, size, n int) []byte {
		p := make([]byte, size)
		copy(p, []byte{0xff, 0xfb, low << 4, 0xc0})
		return bytes.Repeat(p, n)
	}
	small, large := run(5, 208, 150), run(11, 626, 150)
	mixed := bytes.Repeat(bytes.Join([][]byte{small, large, large, small}, nil), 2)
	if got := SoundOf(bytes.NewReader(mixed)); got != (Sound{Format: "MP3", Rate: 44100}) {
		t.Errorf("an MP3 whose rate changes, with no table: %+v", got)
	}
	if got := Read(bytes.NewReader(mixed)).Length; got != 0 {
		t.Errorf("and how long it plays: %d", got)
	}
	if got := SoundOf(bytes.NewReader(bytes.Repeat(small, 8))); got != (Sound{Format: "MP3", Rate: 44100, Bitrate: 64000}) {
		t.Errorf("one that stays the same: %+v", got)
	}
}

// Words and pictures at the beginning of an Ogg file are no sound.
func TestOggWordsAreNoSound(t *testing.T) {
	page := func(flags byte, played uint64, body []byte) []byte {
		b := binary.LittleEndian.AppendUint64([]byte{'O', 'g', 'g', 'S', 0, flags}, played)
		b = append(b, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
		var sizes []byte
		for n := len(body); ; n -= 255 {
			sizes = append(sizes, byte(min(n, 255)))
			if n < 255 {
				break
			}
		}
		return bytes.Join([][]byte{b, {byte(len(sizes))}, sizes, body}, nil)
	}
	head := append([]byte("OpusHead\x01\x01\x00\x00\x80\xbb\x00\x00\x00\x00\x00"), make([]byte, 60)...)
	song := func(words int) []byte {
		b := append(page(2, 0, head), page(0, 0, append([]byte("OpusTags"), make([]byte, words)...))...)
		for i := range 4 {
			b = append(b, page(0, uint64(i+1)*48000, make([]byte, 8000))...)
		}
		return b
	}
	for _, words := range []int{20, 60000} {
		got := SoundOf(bytes.NewReader(song(words)))
		if got.Format != "Opus" || got.Bitrate < 64000 || got.Bitrate > 65000 {
			t.Errorf("%d bytes of words: %+v", words, got)
		}
	}
}

type counting struct {
	*bytes.Reader
	n int64
}

func (c *counting) Read(b []byte) (int, error) {
	n, err := c.Reader.Read(b)
	c.n += int64(n)
	return n, err
}

// A file made to be read for long is given up: the words of a song are few.
func TestADamagedSongIsNotReadForLong(t *testing.T) {
	block := func(kind byte) []byte { return append([]byte{kind, 0x0f, 0xff, 0xff}, make([]byte, 0x0fffff)...) }
	flac := append([]byte("fLaC"), bytes.Repeat(block(4), 32)...)
	frame := append([]byte("TIT2\x00\x0f\xff\xff\x00\x00"), make([]byte, 0x0fffff)...)
	mp3 := bytes.Repeat(frame, 32)
	mp3 = append([]byte{'I', 'D', '3', 3, 0, 0, byte(len(mp3) >> 21 & 0x7f), byte(len(mp3) >> 14 & 0x7f), byte(len(mp3) >> 7 & 0x7f), byte(len(mp3) & 0x7f)}, mp3...)
	for name, b := range map[string][]byte{"FLAC": flac, "ID3": mp3} {
		c := &counting{Reader: bytes.NewReader(b)}
		Read(c)
		if c.n > 6<<20 {
			t.Errorf("%s: %d bytes read for the words", name, c.n)
		}
		c.n = 0
		SoundOf(c)
		if c.n > 2<<20 {
			t.Errorf("%s: %d bytes read for the sound", name, c.n)
		}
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
		if s.Length < 0 || s.Length > 7*24*3600*1000 {
			t.Fatal(s.Length)
		}
		if d := SoundOf(bytes.NewReader(b)); d.Bits < 0 || d.Rate < 0 || d.Bitrate < 0 || d.Format == "" && d != (Sound{}) {
			t.Fatalf("%+v", d)
		}
		if p := Picture(bytes.NewReader(b)); len(p) > len(b) {
			t.Fatal("more than there is")
		}
	})
}
