package drive

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"testing"
)

func box(kind string, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(8+len(b)))
	return append(append(out, kind...), b...)
}

func mvhd0(scale, dur uint32) []byte {
	b := make([]byte, 100) // version 0, then creation and modification times
	binary.BigEndian.PutUint32(b[12:], scale)
	binary.BigEndian.PutUint32(b[16:], dur)
	return box("mvhd", b)
}

func mvhd1(scale uint32, dur uint64) []byte {
	b := make([]byte, 112)
	b[0] = 1
	binary.BigEndian.PutUint32(b[20:], scale)
	binary.BigEndian.PutUint64(b[24:], dur)
	return box("mvhd", b)
}

// VideoOf is an MP4 that says it runs ms milliseconds, with the movie header after the
// media data, as phones often write it.
func VideoOf(ms uint32) string {
	return string(bytes.Join([][]byte{box("ftyp", []byte("isom")), box("mdat", make([]byte, 3000)), box("moov", mvhd0(1000, ms))}, nil))
}

func durationOf(b []byte) int64 { return videoDuration(bytes.NewReader(b), int64(len(b))) }

func TestVideoDuration(t *testing.T) {
	ftyp := box("ftyp", []byte("qt  "))
	big := append(binary.BigEndian.AppendUint32(nil, 1), "mdat"...) // a 64-bit size
	big = binary.BigEndian.AppendUint64(big, 16+500)
	big = append(big, make([]byte, 500)...)
	cases := []struct {
		name string
		file []byte
		want int64
	}{
		{"moov first", bytes.Join([][]byte{ftyp, box("moov", mvhd0(600, 600*65)), box("mdat", make([]byte, 100))}, nil), 65000},
		{"moov last", []byte(VideoOf(4321)), 4321},
		{"version 1", bytes.Join([][]byte{ftyp, box("moov", box("trak"), mvhd1(90000, 90000*3600))}, nil), 3600 * 1000},
		{"64-bit mdat before moov", bytes.Join([][]byte{ftyp, big, box("moov", mvhd0(1000, 1500))}, nil), 1500},
		{"size 0 means to the end", bytes.Join([][]byte{ftyp, append(binary.BigEndian.AppendUint32(nil, 0), append([]byte("moov"), mvhd0(1000, 2000)...)...)}, nil), 2000},
		{"no moov", bytes.Join([][]byte{ftyp, box("mdat", make([]byte, 100))}, nil), 0},
		{"no mvhd", bytes.Join([][]byte{ftyp, box("moov", box("trak"))}, nil), 0},
		{"scale 0", bytes.Join([][]byte{ftyp, box("moov", mvhd0(0, 100))}, nil), 0},
		{"unknown length", bytes.Join([][]byte{ftyp, box("moov", mvhd0(90000, 0xffffffff))}, nil), 0},
		{"over a week", bytes.Join([][]byte{ftyp, box("moov", mvhd1(1, 8*24*3600))}, nil), 0},
		{"mvhd cut short", bytes.Join([][]byte{ftyp, box("moov", box("mvhd", make([]byte, 10)))}, nil), 0},
		{"version 1 cut short", bytes.Join([][]byte{ftyp, box("moov", box("mvhd", shortV1()))}, nil), 0},
		{"a box larger than what holds it", bytes.Join([][]byte{ftyp, box("moov", overlong(mvhd0(1000, 1500))), make([]byte, 200)}, nil), 0},
		{"box larger than the file", append(binary.BigEndian.AppendUint32(nil, 1<<30), "moov"...), 0},
		{"box smaller than its header", append(binary.BigEndian.AppendUint32(nil, 4), "moov"...), 0},
		{"64-bit size past the end", bytes.Join([][]byte{ftyp, binary.BigEndian.AppendUint64(append(binary.BigEndian.AppendUint32(nil, 1), "mdat"...), 1<<40)}, nil), 0},
		{"empty", nil, 0},
		{"a JPEG", []byte(PhotoTaken("2024:11:07 10:00:00")), 0},
	}
	for _, c := range cases {
		if got := durationOf(c.file); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

// Whatever is uploaded, reading it ends, and without a panic.
func TestVideoDurationOnNoise(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	base := []byte(VideoOf(1000))
	for range 3000 {
		b := append([]byte(nil), base...)
		for range 1 + r.Intn(8) {
			b[r.Intn(len(b))] = byte(r.Intn(256))
		}
		_ = durationOf(b[:r.Intn(len(b)+1)])
		noise := make([]byte, r.Intn(64))
		r.Read(noise)
		_ = durationOf(noise)
	}
}

// A version 1 header that stops inside the duration.
func shortV1() []byte {
	b := make([]byte, 28)
	b[0] = 1
	binary.BigEndian.PutUint32(b[20:], 0xffffffff) // read whole, 1<<32 of these would be one second
	binary.BigEndian.PutUint32(b[24:], 1)
	return b
}

// overlong says the box is 100 bytes longer than it is.
func overlong(b []byte) []byte {
	c := append([]byte(nil), b...)
	binary.BigEndian.PutUint32(c, uint32(len(c)+100))
	return c
}

// VideoMade is an MP4 made at a Unix time.
func VideoMade(unix int64) string {
	h := make([]byte, 100)
	binary.BigEndian.PutUint32(h[4:], uint32(unix+2082844800))
	binary.BigEndian.PutUint32(h[12:], 1000)
	binary.BigEndian.PutUint32(h[16:], 5000)
	return string(bytes.Join([][]byte{box("ftyp", []byte("isom")), box("moov", box("mvhd", h))}, nil))
}

func TestVideoDateIsReadAndNonsenseIsNot(t *testing.T) {
	read := func(s string) int64 {
		_, made := videoHeader(bytes.NewReader([]byte(s)), int64(len(s)))
		return made
	}
	if got := read(VideoMade(1700000000)); got != 1700000000000 {
		t.Fatalf("%d", got)
	}
	if got := read(VideoOf(1000)); got != 0 {
		t.Fatalf("an unset clock (1904) gave %d", got)
	}
}
