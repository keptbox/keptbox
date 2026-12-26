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
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return Sound{}
	}
	s.size = size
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
		return Sound{Format: "AAC", Rate: unfolded(rates[h[2]>>2&15])}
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

var rates = [16]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// unfolded is the rate of AAC where nothing says whether it is HE-AAC, which plays at twice what it is written at. That is done
// with the low rates only, so a low one is not known.
func unfolded(rate int) int {
	if rate <= 24000 {
		return 0
	}
	return rate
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
	heads := 2 // packets before the sound
	if bytes.HasPrefix(body, []byte("\x01vorbis")) {
		heads = 3
	}
	var bitrate int64
	if from := s.oggStarts(start, heads); from > 0 {
		bitrate = average(s.size-from, s.oggLength(start))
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

// oggStarts is where the sound begins: on a page of its own, after so many packets that say what it is, with its words and its
// picture. 0 when that is not to be seen, or when there is more in the file than one sound.
func (s *reader) oggStarts(at int64, heads int) int64 {
	var stream uint32
	for page := range mostParts {
		var h [27]byte
		if !s.at(at, h[:]) || string(h[:4]) != "OggS" {
			return 0
		}
		serial := binary.LittleEndian.Uint32(h[14:])
		if page == 0 {
			stream = serial
		} else if serial != stream {
			return 0
		}
		if heads <= 0 {
			return at
		}
		sizes := make([]byte, h[26])
		if !s.at(at+27, sizes) {
			return 0
		}
		at += 27 + int64(len(sizes))
		for _, n := range sizes {
			at += int64(n)
			if n < 255 {
				heads--
			}
		}
	}
	return 0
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
				kind, bits := binary.LittleEndian.Uint16(b), int(binary.LittleEndian.Uint16(b[14:]))
				if kind == 0xfffe { // it says more: what it really is, and how many of the bits count
					kind = 0
					if b := s.part(at, min(n, 26), 26); len(b) == 26 {
						kind = binary.LittleEndian.Uint16(b[24:])
						if valid := int(binary.LittleEndian.Uint16(b[18:])); valid > 0 && valid < bits {
							bits = valid
						}
					}
				}
				if kind == 1 || kind == 3 { // the sound itself, nothing packed
					out.Bits = bits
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
				switch string(s.part(at+18, min(n-18, 4), 4)) {
				case "", "NONE", "sowt", "twos", "in24", "in32", "fl32", "FL32", "fl64", "FL64":
				default:
					out.Bits = 0 // packed
				}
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

// setup reads what an MP4 says of a sound that is no kind of its own there: what it is, how many bits it makes a second on the
// average, and its rate once it is unfolded. 0 is what it does not say.
func setup(b []byte) (kind byte, average int64, rate int) {
	// One part lies in the other, each with a number and its length in up to four bytes.
	part := func(b []byte, want byte) []byte {
		for len(b) >= 2 {
			is, n, i := b[0], 0, 1
			for ; i < len(b) && i < 5; i++ {
				n = n<<7 | int(b[i]&0x7f)
				if b[i]&0x80 == 0 {
					i++
					break
				}
			}
			if n > len(b)-i {
				return nil
			}
			if is == want {
				return b[i : i+n]
			}
			b = b[i+n:]
		}
		return nil
	}
	if len(b) < 4 {
		return
	}
	b = part(b[4:], 3)
	if len(b) < 3 || b[2]&0xe0 != 0 {
		return
	}
	b = part(b[3:], 4)
	if len(b) < 13 {
		return
	}
	kind, average = b[0], int64(binary.BigEndian.Uint32(b[9:]))
	bits, at := part(b[13:], 5), 0
	take := func(n int) (v int) {
		for range n {
			v <<= 1
			if at/8 < len(bits) {
				v |= int(bits[at/8]>>(7-at%8)) & 1
			}
			at++
		}
		return v
	}
	object := func() int {
		if v := take(5); v != 31 {
			return v
		}
		return 32 + take(6)
	}
	speed := func() int {
		if v := take(4); v != 15 {
			return rates[v]
		}
		return take(24)
	}
	if len(bits) < 2 {
		return
	}
	what, first := object(), speed()
	channels := take(4)
	if what == 5 || what == 29 { // HE-AAC, and it says so
		return kind, average, speed()
	}
	rate = unfolded(first)
	if what == 2 && channels != 0 && take(3) == 0 && len(bits)*8-at >= 21 && take(11) == 0x2b7 && object() == 5 {
		if rate = first; take(1) == 1 {
			rate = speed()
		}
	}
	return kind, average, rate
}

// mp4Sound looks at the first track that is sound.
func (s *reader) mp4Sound() (out Sound) {
	moov, end := s.box(0, s.size, "moov")
	tracks := 0
	s.boxes(moov, end, func(kind string, _, _ int64) bool {
		if kind == "trak" {
			tracks++
		}
		return true
	})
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
		var mean int64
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
			from, to := s.box(at+36, min(at+int64(binary.BigEndian.Uint32(b)), end), "esds")
			kind, average, rate := setup(s.part(from, min(to-from, 256), 256))
			mean = average
			switch kind {
			case 0: // it does not say, as in films of QuickTime
				out = Sound{Format: "AAC"}
			case 0x40, 0x66, 0x67, 0x68:
				out = Sound{Format: "AAC", Rate: rate}
			case 0x69, 0x6b:
				out.Format = "MP3"
			default:
				out = Sound{}
				return false
			}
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
		if out.Bitrate = mean; mean == 0 && tracks == 1 { // else some of it is another's
			var sound int64
			s.boxes(0, s.size, func(kind string, at, end int64) bool {
				if kind == "mdat" {
					sound += end - at
				}
				return true
			})
			out.Bitrate = average(sound, s.mp4Length())
		}
		return false
	})
	return out
}
