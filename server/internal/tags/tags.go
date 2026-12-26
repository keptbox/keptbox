// Package tags reads what a song says about itself: its title, who plays it, the album, its place on it and the
// picture inside the file. It knows ID3 (MP3, and WAV or AAC beginning with it), MP4 (M4A), FLAC, and Ogg (Vorbis and
// Opus). Anyone can upload anything: every length in a file is checked against what is there and against a limit, and
// what makes no sense is left out.
package tags

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Song is what was found; empty where the file does not say.
type Song struct {
	Title, Artist, Album, AlbumArtist string
	Track, Disc, Year                 int
	Picture                           bool  // it has one: see Picture
	Length                            int64 // how long it plays, in milliseconds
}

const (
	mostText    = 1 << 20  // of what is read at once for the words
	mostWords   = 4 << 20  // of all that is read for them
	mostPicture = 16 << 20 // of a picture
	longest     = 300      // letters of a title or a name
	mostParts   = 5000     // frames, boxes or comments looked at
)

// Read gives what the file says. One that says nothing, or is no song, gives an empty Song.
func Read(r io.ReadSeeker) Song {
	s := &reader{r: r}
	s.read()
	s.song.Picture = s.picSize > 0 || len(s.pic) > 0
	s.song.Length = s.length(s.after())
	return s.song
}

// Picture gives the picture inside the file as it is there, or nil. It may be no picture at all.
func Picture(r io.ReadSeeker) []byte {
	s := &reader{r: r, wantPicture: true}
	s.read()
	return s.pic
}

type reader struct {
	r           io.ReadSeeker
	song        Song
	wantPicture bool
	pic         []byte
	picSize     int64
	front       bool // the picture found is the front cover
	size        int64
	words       int64 // read for the words so far
}

func (s *reader) at(off int64, b []byte) bool {
	if off < 0 || off+int64(len(b)) > s.size {
		return false
	}
	if _, err := s.r.Seek(off, io.SeekStart); err != nil {
		return false
	}
	_, err := io.ReadFull(s.r, b)
	return err == nil
}

func (s *reader) part(off, n, most int64) []byte {
	if n <= 0 || n > most || off < 0 || off+n > s.size {
		return nil
	}
	b := make([]byte, n)
	if !s.at(off, b) {
		return nil
	}
	return b
}

// text is a part with words in it. A file can say again and again that there are more: it is not followed for long.
func (s *reader) text(off, n int64) []byte {
	if n > 0 && n <= mostText {
		s.words += n
	}
	if s.words > mostWords {
		return nil
	}
	return s.part(off, n, mostText)
}

func (s *reader) read() {
	size, err := s.r.Seek(0, io.SeekEnd)
	if err != nil {
		return
	}
	s.size = size
	var head [12]byte
	if !s.at(0, head[:]) {
		return
	}
	switch {
	case string(head[:3]) == "ID3":
		end := s.id3()
		var after [4]byte
		if s.at(end, after[:]) && string(after[:]) == "fLaC" { // some programs put ID3 before FLAC
			s.flac(end + 4)
		}
	case string(head[:4]) == "fLaC":
		s.flac(4)
	case string(head[:4]) == "OggS":
		s.ogg()
	case string(head[4:8]) == "ftyp":
		s.mp4()
	}
	if s.song == (Song{}) {
		s.id3v1()
	}
}

func clean(text string) string {
	if i := strings.IndexByte(text, 0); i >= 0 { // several values: the first
		text = text[:i]
	}
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "")
	}
	text = strings.Map(func(c rune) rune {
		if c < ' ' || c == 0x7f || c == 0xfeff || c >= 0x202a && c <= 0x202e || c >= 0x2066 && c <= 0x2069 { // controls, and those that turn the text around
			return ' '
		}
		return c
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) > longest {
		text = string([]rune(text)[:longest])
	}
	return text
}

// number reads "3" of "3", "03/12".
func number(text string) int {
	text, _, _ = strings.Cut(text, "\x00") // a zero behind it, or several values: the first
	text, _, _ = strings.Cut(strings.TrimSpace(text), "/")
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 0 || n > 9999 {
		return 0
	}
	return n
}

// year reads "2024" of "2024-05-01".
func year(text string) int {
	text = strings.TrimSpace(text)
	if len(text) < 4 {
		return 0
	}
	if n := number(text[:4]); n >= 1000 {
		return n
	}
	return 0
}

func (s *reader) set(to *string, text string) {
	if *to == "" {
		*to = clean(text)
	}
}

func (s *reader) setNumber(to *int, n int) {
	if *to == 0 {
		*to = n
	}
}

// picture keeps the front cover, or the first there is.
func (s *reader) picture(off, n int64, front bool) {
	if n <= 0 || n > mostPicture || off < 0 || off+n > s.size || s.picSize > 0 && (s.front || !front) {
		return
	}
	s.picSize, s.front = n, front
	if s.wantPicture {
		s.pic = s.part(off, n, mostPicture)
	}
}

// --- ID3 -----------------------------------------------------------------------

func syncsafe(b []byte) int64 {
	return int64(b[0]&0x7f)<<21 | int64(b[1]&0x7f)<<14 | int64(b[2]&0x7f)<<7 | int64(b[3]&0x7f)
}

var id3Names = map[string]string{
	"TT2": "TIT2", "TP1": "TPE1", "TP2": "TPE2", "TAL": "TALB", "TRK": "TRCK", "TPA": "TPOS", "TYE": "TYER", "PIC": "APIC",
}

// id3 reads the tag at the start and answers where it ends.
func (s *reader) id3() int64 {
	var h [10]byte
	if !s.at(0, h[:]) {
		return 0
	}
	version, flags := h[3], h[5]
	end := min(10+syncsafe(h[6:]), s.size)
	if version < 2 || version > 4 {
		return end
	}
	at := int64(10)
	if version > 2 && flags&0x40 != 0 { // a longer header
		var b [4]byte
		if !s.at(at, b[:]) {
			return end
		}
		if version == 4 {
			at += syncsafe(b[:])
		} else {
			at += int64(binary.BigEndian.Uint32(b[:])) + 4
		}
	}
	for range mostParts {
		nameLen, headLen := int64(4), int64(10)
		if version == 2 {
			nameLen, headLen = 3, 6
		}
		if at+headLen > end {
			break
		}
		f := make([]byte, headLen)
		if !s.at(at, f) || f[0] == 0 {
			break
		}
		name := string(f[:nameLen])
		var n int64
		var how byte
		switch version {
		case 2:
			n = int64(f[3])<<16 | int64(f[4])<<8 | int64(f[5])
			name = id3Names[name]
		case 3:
			n, how = int64(binary.BigEndian.Uint32(f[4:])), f[9]
			how = how&0xc0 | flags&0x80 // packed or locked
		case 4:
			n, how = syncsafe(f[4:]), f[9]
			// Some programs write the size as version 3 does. Theirs is right when the next frame begins there.
			if plain := int64(binary.BigEndian.Uint32(f[4:])); plain != n && !s.frameAt(at+headLen+n, end) && s.frameAt(at+headLen+plain, end) {
				n = plain
			}
		}
		at += headLen
		if n <= 0 || at+n > end {
			break
		}
		s.frame(version, name, how, at, n, flags)
		at += n
	}
	return end
}

// frameAt says whether a frame, or the empty end of the tag, begins there.
func (s *reader) frameAt(at, end int64) bool {
	if at == end {
		return true
	}
	var b [4]byte
	if at+4 > end || !s.at(at, b[:]) {
		return false
	}
	if b == [4]byte{} {
		return true
	}
	for _, c := range b {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func (s *reader) frame(version byte, name string, how byte, at, n int64, flags byte) {
	unsynced := flags&0x80 != 0
	if version == 4 {
		if how&0x0c != 0 { // packed or locked
			return
		}
		unsynced = unsynced || how&0x02 != 0
		if how&0x01 != 0 { // its real length first
			if n < 4 {
				return
			}
			at, n = at+4, n-4
		}
	} else if version == 3 && how&^0x80 != 0 {
		return
	}
	if name == "APIC" {
		s.id3Picture(version, at, n, unsynced)
		return
	}
	var to *string
	switch name {
	case "TIT2":
		to = &s.song.Title
	case "TPE1":
		to = &s.song.Artist
	case "TPE2":
		to = &s.song.AlbumArtist
	case "TALB":
		to = &s.song.Album
	case "TRCK", "TPOS", "TYER", "TDRC":
	default:
		return
	}
	b := s.text(at, n)
	if b == nil {
		return
	}
	if unsynced {
		b = bytes.ReplaceAll(b, []byte{0xff, 0}, []byte{0xff})
	}
	text := id3Text(b)
	switch name {
	case "TRCK":
		s.setNumber(&s.song.Track, number(text))
	case "TPOS":
		s.setNumber(&s.song.Disc, number(text))
	case "TYER", "TDRC":
		s.setNumber(&s.song.Year, year(text))
	default:
		s.set(to, text)
	}
}

func id3Text(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	return id3Words(b[0], b[1:])
}

func id3Words(kind byte, b []byte) string {
	switch kind {
	case 0:
		return latin(b)
	case 1, 2:
		var order binary.ByteOrder = binary.BigEndian
		if kind == 1 && len(b) >= 2 {
			switch {
			case b[0] == 0xff && b[1] == 0xfe:
				order, b = binary.LittleEndian, b[2:]
			case b[0] == 0xfe && b[1] == 0xff:
				b = b[2:]
			default:
				order = binary.LittleEndian
			}
		}
		units := make([]uint16, 0, len(b)/2)
		for ; len(b) >= 2; b = b[2:] {
			units = append(units, order.Uint16(b))
		}
		return string(utf16.Decode(units))
	default:
		return string(b)
	}
}

// latin reads the old one-byte text. Much of it is really UTF-8, said wrongly.
func latin(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	if utf8.Valid(b) {
		return string(b)
	}
	out := make([]rune, len(b))
	for i, c := range b {
		out[i] = rune(c)
	}
	return string(out)
}

// id3Picture: how the text is written, the picture's kind, what it shows, a description, and the picture.
func (s *reader) id3Picture(version byte, at, n int64, unsynced bool) {
	head := s.part(at, min(n, 4096), 4096)
	if len(head) < 5 {
		return
	}
	i := 1
	if version == 2 {
		i += 3
	} else {
		end := bytes.IndexByte(head[i:], 0)
		if end < 0 {
			return
		}
		i += end + 1
	}
	if i >= len(head) {
		return
	}
	front := head[i] == 3
	i++
	if head[0] == 1 || head[0] == 2 {
		for ; ; i += 2 {
			if i+1 >= len(head) {
				return
			}
			if head[i] == 0 && head[i+1] == 0 {
				i += 2
				break
			}
		}
	} else {
		end := bytes.IndexByte(head[i:], 0)
		if end < 0 {
			return
		}
		i += end + 1
	}
	had := s.pic
	s.picture(at+int64(i), n-int64(i), front)
	if unsynced && len(s.pic) > 0 && (len(had) == 0 || &had[0] != &s.pic[0]) {
		s.pic = bytes.ReplaceAll(s.pic, []byte{0xff, 0}, []byte{0xff})
	}
}

// id3v1 reads the last 128 bytes of an old MP3.
func (s *reader) id3v1() {
	b := s.part(s.size-128, 128, 128)
	if b == nil || string(b[:3]) != "TAG" {
		return
	}
	s.set(&s.song.Title, latin(b[3:33]))
	s.set(&s.song.Artist, latin(b[33:63]))
	s.set(&s.song.Album, latin(b[63:93]))
	s.setNumber(&s.song.Year, year(string(b[93:97])))
	if b[125] == 0 {
		s.setNumber(&s.song.Track, int(b[126]))
	}
}

// --- FLAC and Ogg ----------------------------------------------------------------

func (s *reader) flac(at int64) {
	for range mostParts {
		var h [4]byte
		if !s.at(at, h[:]) {
			return
		}
		n := int64(h[1])<<16 | int64(h[2])<<8 | int64(h[3])
		switch h[0] & 0x7f {
		case 4:
			s.comments(s.text(at+4, n))
		case 6:
			s.flacPicture(at+4, n)
		}
		if at += 4 + n; h[0]&0x80 != 0 {
			return
		}
	}
}

// flacPicture: what it shows, its kind and description, four numbers, and the picture.
func (s *reader) flacPicture(at, n int64) {
	end := at + n
	var b [4]byte
	word := func() int64 {
		if at+4 > end || !s.at(at, b[:]) {
			return -1
		}
		at += 4
		return int64(binary.BigEndian.Uint32(b[:]))
	}
	kind := word()
	for range 2 {
		skip := word()
		if skip < 0 || at+skip > end {
			return
		}
		at += skip
	}
	at += 16
	if size := word(); size > 0 && at+size <= end {
		s.picture(at, size, kind == 3)
	}
}

// comments are the words of FLAC, Vorbis and Opus: NAME=what, each with its length before it.
func (s *reader) comments(b []byte) {
	next := func() ([]byte, bool) {
		if len(b) < 4 {
			return nil, false
		}
		n := int64(binary.LittleEndian.Uint32(b))
		if n > int64(len(b)-4) {
			return nil, false
		}
		part := b[4 : 4+n]
		b = b[4+n:]
		return part, true
	}
	if _, ok := next(); !ok || len(b) < 4 { // who wrote it
		return
	}
	count := binary.LittleEndian.Uint32(b)
	b = b[4:]
	for range min(count, mostParts) {
		c, ok := next()
		if !ok {
			return
		}
		name, value, ok := strings.Cut(string(c), "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(name) {
		case "TITLE":
			s.set(&s.song.Title, value)
		case "ARTIST":
			s.set(&s.song.Artist, value)
		case "ALBUM":
			s.set(&s.song.Album, value)
		case "ALBUMARTIST", "ALBUM ARTIST":
			s.set(&s.song.AlbumArtist, value)
		case "TRACKNUMBER":
			s.setNumber(&s.song.Track, number(value))
		case "DISCNUMBER":
			s.setNumber(&s.song.Disc, number(value))
		case "DATE", "YEAR":
			s.setNumber(&s.song.Year, year(value))
		case "METADATA_BLOCK_PICTURE":
			s.commentPicture(value)
		}
	}
}

// commentPicture is a FLAC picture written as text.
func (s *reader) commentPicture(value string) {
	if len(s.pic) > 0 && s.front {
		return
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return
	}
	in := &reader{r: bytes.NewReader(b), size: int64(len(b)), wantPicture: true}
	in.flacPicture(0, in.size)
	if len(in.pic) > 0 && (len(s.pic) == 0 || in.front) {
		s.pic, s.front = in.pic, in.front
	}
}

// ogg puts the second packet of the first stream together, which holds the comments: pages of up to 255 pieces.
func (s *reader) ogg() {
	const most = 24 << 20 // a picture may be among them
	var packet []byte
	var stream uint32
	var at int64
	packets := 0
	for page := range mostParts {
		var h [27]byte
		if !s.at(at, h[:]) || string(h[:4]) != "OggS" {
			return
		}
		serial := binary.LittleEndian.Uint32(h[14:])
		if page == 0 {
			stream = serial
		}
		sizes := make([]byte, h[26])
		if !s.at(at+27, sizes) {
			return
		}
		at += 27 + int64(len(sizes))
		for i := 0; i < len(sizes); {
			n, done := int64(0), false
			for ; i < len(sizes) && !done; i++ {
				n += int64(sizes[i])
				done = sizes[i] < 255
			}
			if serial == stream && packets == 1 {
				if int64(len(packet))+n > most {
					return
				}
				if n > 0 {
					b := s.part(at, n, most)
					if b == nil {
						return
					}
					packet = append(packet, b...)
				}
				if done {
					s.oggComments(packet)
					return
				}
			}
			if serial == stream && done {
				packets++
			}
			at += n
		}
	}
}

func (s *reader) oggComments(b []byte) {
	switch {
	case bytes.HasPrefix(b, []byte("\x03vorbis")):
		s.comments(b[7:])
	case bytes.HasPrefix(b, []byte("OpusTags")):
		s.comments(b[8:])
	case len(b) > 4 && b[0]&0x7f == 4: // FLAC in Ogg
		s.comments(b[4:])
	}
}

// --- MP4 ---------------------------------------------------------------------------

// boxes goes through the boxes between from and to.
func (s *reader) boxes(from, to int64, each func(kind string, at, end int64) bool) {
	for range mostParts {
		var h [16]byte
		if to-from < 8 || !s.at(from, h[:8]) {
			return
		}
		n, head := int64(binary.BigEndian.Uint32(h[:4])), int64(8)
		switch n {
		case 0:
			n = to - from
		case 1:
			if !s.at(from+8, h[8:16]) {
				return
			}
			big := binary.BigEndian.Uint64(h[8:16])
			if big > uint64(to-from) {
				return
			}
			n, head = int64(big), 16
		}
		if n < head || n > to-from {
			return
		}
		if !each(string(h[4:8]), from+head, from+n) {
			return
		}
		from += n
	}
}

func (s *reader) box(from, to int64, kind string) (at, end int64) {
	s.boxes(from, to, func(k string, a, e int64) bool {
		if k == kind {
			at, end = a, e
		}
		return k != kind
	})
	return
}

func (s *reader) mp4() {
	at, end := s.box(0, s.size, "moov")
	if at, end = s.box(at, end, "udta"); end == 0 {
		return
	}
	if at, end = s.box(at, end, "meta"); end == 0 {
		return
	}
	if at, end = s.box(at+4, end, "ilst"); end == 0 { // a meta box has a version first
		return
	}
	s.boxes(at, end, func(kind string, at, end int64) bool {
		from, to := s.box(at, end, "data")
		if to-from < 8 {
			return true
		}
		from += 8 // what kind of value, and a language
		if kind == "covr" {
			s.picture(from, to-from, true)
			return true
		}
		b := s.text(from, to-from)
		switch kind {
		case "\xa9nam":
			s.set(&s.song.Title, string(b))
		case "\xa9ART":
			s.set(&s.song.Artist, string(b))
		case "aART":
			s.set(&s.song.AlbumArtist, string(b))
		case "\xa9alb":
			s.set(&s.song.Album, string(b))
		case "\xa9day":
			s.setNumber(&s.song.Year, year(string(b)))
		case "trkn", "disk":
			if len(b) >= 4 {
				to := &s.song.Track
				if kind == "disk" {
					to = &s.song.Disc
				}
				s.setNumber(to, int(binary.BigEndian.Uint16(b[2:]))%10000)
			}
		}
		return true
	})
}
