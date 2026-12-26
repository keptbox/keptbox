package tags

import (
	"bytes"
	"encoding/binary"
	"io"
)

// Sound is how a song is written down: what stands small on the page of the song that plays (issue #4). What the file does
// not say is left out, as with its length: a wrong number is worse than none.
type Sound struct {
	Format  string `json:"format"`                // FLAC, MP3, AAC and so on
	Rate    int    `json:"sample_rate,omitempty"` // samples a second
	Bits    int    `json:"bits,omitempty"`        // of a sample, where all of the sound was kept
	Bitrate int64  `json:"bitrate,omitempty"`     // bits a second, where some of it was left out to be small
}

// SoundOf reads it out of the few bytes that say so; an empty Format is a file that is no song, or of a kind not known here.
func SoundOf(r io.ReadSeeker) Sound {
	s := &reader{r: r}
	s.read()
	out := s.sound(s.after())
	if out.Rate < 1000 || out.Rate > 1<<20 {
		out.Rate = 0
	}
	if out.Bits > 64 {
		out.Bits = 0
	}
	if out.Bitrate < 4000 || out.Bitrate > 3_000_000 {
		out.Bitrate = 0
	}
	return out
}

func (s *reader) sound(start int64) Sound {
	var h [12]byte
	if !s.at(start, h[:]) {
		return Sound{}
	}
	switch {
	case string(h[:4]) == "fLaC":
		return flacSound(s.part(start+4, 4+18, 64))
	case string(h[:4]) == "OggS":
		return s.oggSound(start)
	case string(h[4:8]) == "ftyp":
		return s.mp4Sound()
	case string(h[:4]) == "RIFF" && string(h[8:]) == "WAVE":
		return s.wavSound(start + 12)
	case string(h[:4]) == "FORM" && string(h[8:11]) == "AIF":
		return s.aiffSound(start + 12)
	case string(h[:8]) == "\x30\x26\xb2\x75\x8e\x66\xcf\x11":
		return Sound{Format: "WMA"}
	case string(h[:5]) == "#!AMR":
		return Sound{Format: "AMR"}
	case string(h[:4]) == "MThd":
		return Sound{Format: "MIDI"}
	case h[0] == 0xff && h[1]&0xf6 == 0xf0: // AAC on its own; Layer III says something else in these bits
		rates := [16]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
		return Sound{Format: "AAC", Rate: rates[h[2]>>2&15]}
	}
	return s.mp3Sound(start)
}

// average is what so many bytes make a second, for a song long enough to say.
func average(bytes, length int64) int64 {
	if length < 1000 {
		return 0
	}
	return bytes * 8000 / length
}

func flacSound(b []byte) Sound {
	out := Sound{Format: "FLAC"}
	if len(b) >= 22 && b[0]&0x7f == 0 {
		out.Rate, out.Bits = int(flacRate(b)), int(b[16]&1)<<4|int(b[17]>>4)+1
	}
	return out
}

func (s *reader) oggSound(start int64) Sound {
	_, body := s.oggHead(start)
	var bitrate int64
	if s.picSize == 0 && len(s.pic) == 0 { // a picture lies in between, and is no sound
		bitrate = average(s.size-start, s.oggLength(start))
	}
	switch {
	case bytes.HasPrefix(body, []byte("\x01vorbis")) && len(body) >= 24:
		if bitrate == 0 { // what it was made to be
			bitrate = int64(int32(binary.LittleEndian.Uint32(body[20:])))
		}
		return Sound{Format: "Vorbis", Rate: int(binary.LittleEndian.Uint32(body[12:])), Bitrate: bitrate}
	case bytes.HasPrefix(body, []byte("OpusHead")):
		return Sound{Format: "Opus", Rate: 48000, Bitrate: bitrate}
	case bytes.HasPrefix(body, []byte("\x7fFLAC")) && len(body) >= 13+22:
		return flacSound(body[13:])
	}
	return Sound{}
}

func (s *reader) wavSound(at int64) Sound {
	out := Sound{Format: "WAV"}
	for range 100 {
		var h [8]byte
		if !s.at(at, h[:]) {
			break
		}
		at += 8
		n := int64(binary.LittleEndian.Uint32(h[4:]))
		if string(h[:4]) == "fmt " {
			if b := s.part(at, 16, 16); b != nil {
				out.Rate = int(binary.LittleEndian.Uint32(b[4:]))
				if kind := binary.LittleEndian.Uint16(b); kind == 1 || kind == 3 || kind == 0xfffe { // the sound itself, nothing packed
					out.Bits = int(binary.LittleEndian.Uint16(b[14:]))
				}
			}
			break
		}
		at += n + n&1
	}
	return out
}

func (s *reader) aiffSound(at int64) Sound {
	out := Sound{Format: "AIFF"}
	for range 100 {
		var h [8]byte
		if !s.at(at, h[:]) {
			break
		}
		at += 8
		n := int64(binary.BigEndian.Uint32(h[4:]))
		if string(h[:4]) == "COMM" {
			if b := s.part(at, 18, 18); b != nil {
				out.Bits = int(binary.BigEndian.Uint16(b[6:]))
				// The rate is a number of 80 bits: how far its point lies to the right, then its digits.
				if far := int(binary.BigEndian.Uint16(b[8:])&0x7fff) - 16383; far >= 0 && far < 31 {
					out.Rate = int(binary.BigEndian.Uint64(b[10:]) >> (63 - far))
				}
			}
			break
		}
		at += n + n&1
	}
	return out
}

func (s *reader) mp3Sound(start int64) Sound {
	p, at, ok := s.first(start)
	if !ok {
		return Sound{}
	}
	out := Sound{Format: "MP3", Rate: int(p.rate)}
	length := s.mp3Length(start)
	table, vbri := string(s.part(at+p.table, 4, 4)), string(s.part(at+4+32, 4, 4))
	switch {
	case table == "Xing" || vbri == "VBRI": // its rate changes
		out.Bitrate = average(s.size-at, length)
	case table == "Info": // one rate, but this first piece is only the table, and as large as that has to be
		if q, _, ok := s.first(at + p.size); ok && q.kind == p.kind {
			out.Bitrate = q.bits
		}
	case length > 0:
		out.Bitrate = p.bits
	}
	return out
}

// mp4Sound looks at the first track that is sound.
func (s *reader) mp4Sound() (out Sound) {
	moov, end := s.box(0, s.size, "moov")
	s.boxes(moov, end, func(kind string, at, end int64) bool {
		if kind != "trak" {
			return true
		}
		at, end = s.box(at, end, "mdia")
		if h, to := s.box(at, end, "hdlr"); to-h < 12 || string(s.part(h+8, 4, 4)) != "soun" {
			return true
		}
		at, end = s.box(at, end, "minf")
		at, end = s.box(at, end, "stbl")
		at, end = s.box(at, end, "stsd")
		at += 8 // a version, and how many there are
		b := s.part(at, 36, 36)
		if b == nil || at+36 > end {
			return true
		}
		out.Rate = int(binary.BigEndian.Uint32(b[32:]) >> 16)
		more := func(kind string, n int64) []byte {
			from, to := s.box(at+36, min(at+int64(binary.BigEndian.Uint32(b)), end), kind)
			if to-from < n {
				return nil
			}
			return s.part(from, n, n)
		}
		switch string(b[4:8]) {
		case "alac":
			out.Format, out.Bits = "ALAC", int(binary.BigEndian.Uint16(b[26:]))
			if c := more("alac", 28); c != nil { // its own words count: the others end at 65535 a second
				out.Bits, out.Rate = int(c[9]), int(binary.BigEndian.Uint32(c[24:]))
			}
			return false
		case "fLaC":
			if out = (Sound{Format: "FLAC"}); more("dfLa", 26) != nil {
				out = flacSound(more("dfLa", 26)[4:])
			}
			return false
		case "mp4a":
			out.Format = "AAC"
		case "Opus":
			out.Format = "Opus"
		case "ac-3":
			out.Format = "AC-3"
		case "ec-3":
			out.Format = "E-AC-3"
		default:
			out = Sound{}
			return false
		}
		var sound int64
		s.boxes(0, s.size, func(kind string, at, end int64) bool {
			if kind == "mdat" {
				sound += end - at
			}
			return true
		})
		out.Bitrate = average(sound, s.mp4Length())
		return false
	})
	return out
}
