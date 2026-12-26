package tags

import (
	"bytes"
	"encoding/binary"
)

// How long a song plays, out of the few bytes that say so. Where nothing says it, it is left out: a wrong length is worse
// than none. AAC on its own is such a one, and an MP3 whose rate changes without a table at its beginning.

const longestSong = 7 * 24 * 3600 * 1000 // more is nonsense

// millis is how long so many samples take, or 0.
func millis(samples, rate uint64) int64 {
	if rate == 0 || samples/rate > longestSong/1000 {
		return 0
	}
	return int64(samples * 1000 / rate)
}

// length looks from start on, which is after the tag.
func (s *reader) length(start int64) int64 {
	var h [12]byte
	if !s.at(start, h[:]) {
		return 0
	}
	switch {
	case string(h[:4]) == "fLaC":
		return flacLength(s.part(start+4, 4+18, 64))
	case string(h[:4]) == "OggS":
		return s.oggLength(start)
	case string(h[4:8]) == "ftyp":
		return s.mp4Length()
	case string(h[:4]) == "RIFF" && string(h[8:]) == "WAVE":
		return s.wavLength(start + 12)
	}
	return s.mp3Length(start)
}

// flacLength reads the first block: the rate, and how many samples there are.
func flacLength(b []byte) int64 {
	if len(b) < 22 || b[0]&0x7f != 0 {
		return 0
	}
	return millis(uint64(b[17]&0x0f)<<32|uint64(binary.BigEndian.Uint32(b[18:])), flacRate(b))
}

func flacRate(b []byte) uint64 { return uint64(b[14])<<12 | uint64(b[15])<<4 | uint64(b[16])>>4 }

// oggHead gives the first page, and what is in it. What is too short to say anything has nothing in it.
func (s *reader) oggHead(start int64) (page, body []byte) {
	page = s.part(start, min(s.size-start, 27+255+64), 512)
	if len(page) < 27 || len(page) < 27+int(page[26])+19 {
		return page, nil
	}
	return page, page[27+int(page[26]):]
}

// oggLength: the first page says the rate, the last one of its stream how many samples have been played by then.
func (s *reader) oggLength(start int64) int64 {
	first, body := s.oggHead(start)
	var rate, skip uint64
	switch {
	case bytes.HasPrefix(body, []byte("\x01vorbis")):
		rate = uint64(binary.LittleEndian.Uint32(body[12:]))
	case bytes.HasPrefix(body, []byte("OpusHead")):
		rate, skip = 48000, uint64(binary.LittleEndian.Uint16(body[10:]))
	case bytes.HasPrefix(body, []byte("\x7fFLAC")) && len(body) >= 13+22:
		rate = flacRate(body[13:]) // how many there are it leaves empty
	default:
		return 0
	}
	const page = 27 + 255 + 255*255 // the longest there is
	at := max(start, s.size-2*page)
	end := s.part(at, s.size-at, 2*page)
	for i := bytes.LastIndex(end, []byte("OggS")); i >= 0; i = bytes.LastIndex(end[:i], []byte("OggS")) {
		if i+27 > len(end) || !bytes.Equal(end[i+14:i+18], first[14:18]) {
			continue
		}
		if played := binary.LittleEndian.Uint64(end[i+6:]); played != ^uint64(0) { // no sound ends on this page
			return millis(played-min(skip, played), rate)
		}
	}
	return 0
}

func (s *reader) mp4Length() int64 {
	at, end := s.box(0, s.size, "moov")
	at, end = s.box(at, end, "mvhd")
	b := s.part(at, min(end-at, 32), 32)
	switch {
	case len(b) >= 20 && b[0] == 0:
		if n := binary.BigEndian.Uint32(b[16:]); n != ^uint32(0) {
			return millis(uint64(n), uint64(binary.BigEndian.Uint32(b[12:])))
		}
	case len(b) == 32 && b[0] == 1:
		if n := binary.BigEndian.Uint64(b[24:]); n != ^uint64(0) {
			return millis(n, uint64(binary.BigEndian.Uint32(b[20:])))
		}
	}
	return 0
}

func (s *reader) wavLength(at int64) int64 {
	var second uint64 // bytes in one
	for range 100 {
		var h [8]byte
		if !s.at(at, h[:]) {
			return 0
		}
		at += 8
		n := int64(binary.LittleEndian.Uint32(h[4:]))
		switch string(h[:4]) {
		case "fmt ":
			if b := s.part(at, 16, 16); b != nil {
				second = uint64(binary.LittleEndian.Uint32(b[8:]))
			}
		case "data":
			return millis(uint64(min(n, s.size-at)), second)
		}
		at += n + n&1
	}
	return 0
}

// --- MP3 ---

var (
	rates1 = [16]int64{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	rates2 = [16]int64{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
)

// piece is one frame of an MP3: a moment of sound with its own head.
type piece struct {
	kind    uint16 // what stays the same in all of a file
	rate    int64  // samples a second
	bits    int64  // a second
	samples int64
	size    int64
	table   int64 // where the first one's table would be
}

func pieceAt(b []byte) (p piece, ok bool) {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe6 != 0xe2 { // Layer III only: AAC begins alike
		return p, false
	}
	version, low, speed := b[1]>>3&3, b[2]>>4, b[2]>>2&3
	if version == 1 || low == 0 || low == 15 || speed == 3 {
		return p, false
	}
	p.kind = uint16(b[1]&0xfe)<<8 | uint16(b[2]&0x0c)
	p.rate, p.samples, p.bits, p.table = [3]int64{44100, 48000, 32000}[speed], 1152, rates1[low]*1000, 4+32
	mono := b[3]>>6 == 3
	if mono {
		p.table = 4 + 17
	}
	if version != 3 {
		p.rate, p.samples, p.bits, p.table = p.rate/2, 576, rates2[low]*1000, 4+17
		if mono {
			p.table = 4 + 9
		}
		if version == 0 {
			p.rate /= 2
		}
	}
	p.size = p.samples/8*p.bits/p.rate + int64(b[2]>>1&1)
	return p, true
}

// first finds the first piece from at on that another of its kind follows.
func (s *reader) first(at int64) (piece, int64, bool) {
	const far = 64 << 10
	b := s.part(at, min(s.size-at, far), far)
	for i := 0; i+4 <= len(b); i++ {
		p, ok := pieceAt(b[i:])
		if !ok {
			continue
		}
		var h [4]byte
		if !s.at(at+int64(i)+p.size, h[:]) {
			continue
		}
		if next, ok := pieceAt(h[:]); ok && next.kind == p.kind {
			return p, at + int64(i), true
		}
	}
	return piece{}, 0, false
}

func (s *reader) mp3Length(start int64) int64 {
	p, at, ok := s.first(start)
	if !ok {
		return 0
	}
	// The table: how many pieces there are.
	if b := s.part(at+p.table, 12, 12); b != nil && (string(b[:4]) == "Xing" || string(b[:4]) == "Info") && b[7]&1 != 0 {
		return millis(uint64(binary.BigEndian.Uint32(b[8:]))*uint64(p.samples), uint64(p.rate))
	}
	if b := s.part(at+4+32, 18, 18); b != nil && string(b[:4]) == "VBRI" {
		return millis(uint64(binary.BigEndian.Uint32(b[14:]))*uint64(p.samples), uint64(p.rate))
	}
	// Without one, its size says it, if all of it has one rate: looked at in sixteen places, from where it begins.
	for i := range int64(16) {
		from := at + (s.size-at)/16*i
		q, to, ok := s.first(from)
		for range 20 {
			if !ok || q.kind != p.kind {
				break
			}
			if q.bits != p.bits {
				return 0
			}
			to += q.size
			var h [4]byte
			if !s.at(to, h[:]) {
				break
			}
			q, ok = pieceAt(h[:])
		}
	}
	end := s.size
	if b := s.part(end-128, 3, 3); string(b) == "TAG" {
		end -= 128
	}
	return millis(uint64(max(end-at, 0))*8, uint64(p.bits))
}

// after is where the tag at the start ends: 0 without one.
func (s *reader) after() int64 {
	var h [10]byte
	if !s.at(0, h[:]) || string(h[:3]) != "ID3" {
		return 0
	}
	return min(10+syncsafe(h[6:]), s.size)
}
