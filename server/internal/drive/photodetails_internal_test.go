package drive

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"strings"
	"testing"
)

// tiffOf builds a TIFF with a top directory pointing to an Exif directory.
func tiffOf(bo binary.ByteOrder, top, sub []entry) []byte {
	var out, data bytes.Buffer
	if bo == binary.ByteOrder(binary.LittleEndian) {
		out.WriteString("II")
	} else {
		out.WriteString("MM")
	}
	u16 := func(v uint16) { binary.Write(&out, bo, v) }
	u32 := func(v uint32) { binary.Write(&out, bo, v) }
	u16(42)
	u32(8)
	dirSize := func(n int) uint32 { return uint32(2 + 12*n + 4) }
	topAt := uint32(8)
	subAt := topAt + dirSize(len(top)+1)
	dataAt := subAt + dirSize(len(sub))
	ptr := make([]byte, 4)
	bo.PutUint32(ptr, subAt)
	top = append([]entry{{0x8769, 4, 1, ptr}}, top...)
	dir := func(entries []entry) {
		u16(uint16(len(entries)))
		for _, e := range entries {
			u16(e.tag)
			u16(e.kind)
			u32(e.count)
			if len(e.value) <= 4 {
				out.Write(append(append([]byte{}, e.value...), make([]byte, 4-len(e.value))...))
			} else {
				u32(dataAt + uint32(data.Len()))
				data.Write(e.value)
			}
		}
		u32(0)
	}
	dir(top)
	dir(sub)
	out.Write(data.Bytes())
	return out.Bytes()
}

func ascii(tag uint16, s string) entry {
	return entry{tag, 2, uint32(len(s) + 1), append([]byte(s), 0)}
}

func short(bo binary.ByteOrder, tag uint16, v uint16) entry {
	b := make([]byte, 2)
	bo.PutUint16(b, v)
	return entry{tag, 3, 1, b}
}

func long(bo binary.ByteOrder, tag uint16, v uint32) entry {
	b := make([]byte, 4)
	bo.PutUint32(b, v)
	return entry{tag, 4, 1, b}
}

func rat(bo binary.ByteOrder, tag uint16, num, den uint32) entry {
	return entry{tag, 5, 1, rational(bo, num, den)}
}

// jpegOf is a JPEG with an EXIF block (when given) and a frame of w × h, then the picture.
func jpegOf(exif []byte, w, h uint16) []byte {
	var b bytes.Buffer
	b.Write([]byte{0xff, 0xd8})
	seg := func(kind byte, body []byte) {
		b.Write([]byte{0xff, kind})
		binary.Write(&b, binary.BigEndian, uint16(len(body)+2))
		b.Write(body)
	}
	seg(0xe0, []byte("JFIF\x00\x01\x02\x00\x00\x01\x00\x01\x00\x00"))
	if exif != nil {
		seg(0xe1, append([]byte("Exif\x00\x00"), exif...))
	}
	frame := []byte{8, 0, 0, 0, 0, 3, 1, 0x22, 0, 2, 0x11, 1, 3, 0x11, 1}
	binary.BigEndian.PutUint16(frame[1:], h)
	binary.BigEndian.PutUint16(frame[3:], w)
	seg(0xc0, frame)
	seg(0xda, []byte{3, 1, 0, 2, 0x11, 3, 0x11, 0, 0x3f, 0})
	b.Write([]byte{0x12, 0x34, 0xff, 0xd9})
	return b.Bytes()
}

func pixel(bo binary.ByteOrder, orientation uint16) []byte {
	return tiffOf(bo,
		[]entry{ascii(0x010f, "Google"), ascii(0x0110, "Pixel 8"), short(bo, 0x0112, orientation)},
		[]entry{
			rat(bo, 0x829a, 1, 120), rat(bo, 0x829d, 168, 100), short(bo, 0x8827, 125),
			ascii(0x9003, "2026:07:14 18:30:05"), rat(bo, 0x920a, 690, 100),
			long(bo, 0xa002, 4000), long(bo, 0xa003, 3000), short(bo, 0xa405, 25), ascii(0xa434, "Pixel 8 back camera 6.9mm f/1.68"),
		})
}

func detailsOf(b []byte, name string) PhotoDetails {
	return readDetails(bytes.NewReader(b), Node{Name: name, Size: int64(len(b))})
}

func TestDetailsOfAPhoto(t *testing.T) {
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		d := detailsOf(jpegOf(pixel(bo, 1), 4000, 3000), "a.jpg")
		if d.Make != "Google" || d.Model != "Pixel 8" || d.Lens != "Pixel 8 back camera 6.9mm f/1.68" {
			t.Errorf("%v camera: %+v", bo, d)
		}
		if d.ISO != 125 || d.FNumber != 1.68 || d.Exposure != 1.0/120 || d.FocalLength != 6.9 || d.FocalLength35 != 25 {
			t.Errorf("%v settings: %+v", bo, d)
		}
		if d.Width != 4000 || d.Height != 3000 {
			t.Errorf("%v size: %dx%d", bo, d.Width, d.Height)
		}
		if d.TakenAt == nil || *d.TakenAt != 1784053805000 {
			t.Errorf("%v taken: %v", bo, d.TakenAt)
		}
	}
	// Taken upright, stored on its side: shown as it is seen.
	if d := detailsOf(jpegOf(pixel(binary.LittleEndian, 6), 4000, 3000), "a.jpg"); d.Width != 3000 || d.Height != 4000 {
		t.Errorf("turned: %dx%d", d.Width, d.Height)
	}
	// The frame is the picture itself: what EXIF says of its size gives way to it.
	if d := detailsOf(jpegOf(pixel(binary.LittleEndian, 1), 1600, 1200), "a.jpg"); d.Width != 1600 || d.Height != 1200 {
		t.Errorf("resized after it was taken: %dx%d", d.Width, d.Height)
	}
	// No EXIF at all: the size still.
	if d := detailsOf(jpegOf(nil, 640, 480), "a.jpg"); d.Width != 640 || d.Height != 480 || d.Make != "" || d.TakenAt != nil {
		t.Errorf("without EXIF: %+v", d)
	}
}

func TestDetailsLeaveOutWhatMakesNoSense(t *testing.T) {
	bo := binary.LittleEndian
	exif := tiffOf(bo,
		[]entry{ascii(0x010f, "Evil\x1b[31m‮Cam\x00"), ascii(0x0110, strings.Repeat("M", 300))},
		[]entry{
			rat(bo, 0x829a, 1, 0), rat(bo, 0x829d, 0, 0), short(bo, 0x8827, 0), rat(bo, 0x920a, 7, 0),
			long(bo, 0xa002, 4_000_000_000), long(bo, 0xa003, 3), entry{0xa405, 2, 4, []byte("abc\x00")},
			entry{0xa434, 3, 1, []byte{1, 0}}, // a lens that is not text
		})
	d := detailsOf(jpegOf(exif, 0, 0), "a.jpg")
	if strings.ContainsAny(d.Make, "\x1b‮") || d.Make != "Evil[31mCam" {
		t.Errorf("make: %q", d.Make)
	}
	if len([]rune(d.Model)) != 64 {
		t.Errorf("model kept %d characters", len([]rune(d.Model)))
	}
	if d.Exposure != 0 || d.FNumber != 0 || d.ISO != 0 || d.FocalLength != 0 || d.FocalLength35 != 0 || d.Lens != "" {
		t.Errorf("nonsense kept: %+v", d)
	}
	if d.Width != 0 || d.Height != 0 {
		t.Errorf("a size of nothing: %dx%d", d.Width, d.Height)
	}
}

// Anyone can upload anything: cut short or damaged anywhere, a file gives what it can and never more.
func TestDetailsSurviveDamage(t *testing.T) {
	whole := jpegOf(pixel(binary.BigEndian, 6), 4000, 3000)
	for n := range len(whole) {
		detailsOf(whole[:n], "a.jpg")
	}
	rng := rand.New(rand.NewSource(7))
	for range 3000 {
		b := append([]byte{}, whole...)
		for range 1 + rng.Intn(8) {
			b[2+rng.Intn(len(b)-2)] = byte(rng.Intn(256))
		}
		detailsOf(b, "a.jpg")
	}
	for range 500 {
		noise := make([]byte, rng.Intn(4096))
		rng.Read(noise)
		detailsOf(append([]byte{0xff, 0xd8}, noise...), "a.jpg")
		detailsOf(append([]byte("\x89PNG\r\n\x1a\n"), noise...), "a.png")
		detailsOf(noise, "a.mp4")
	}
}

// A segment that says it is longer than what is there, again and again, ends the walk: never a loop.
func TestDetailsOfEndlessSegments(t *testing.T) {
	b := []byte{0xff, 0xd8}
	for range 5000 {
		b = append(b, 0xff, 0xe2, 0, 2) // empty segments
	}
	if d := detailsOf(b, "a.jpg"); d.Width != 0 {
		t.Errorf("%+v", d)
	}
}

func TestDetailsOfAPNG(t *testing.T) {
	b := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x07\x80\x00\x00\x04\x38\x08\x06\x00\x00\x00")
	if d := detailsOf(b, "a.png"); d.Width != 1920 || d.Height != 1080 {
		t.Errorf("png: %+v", d)
	}
	bad := append([]byte{}, b...)
	copy(bad[16:], []byte{0xff, 0xff, 0xff, 0xff})
	if d := detailsOf(bad, "a.png"); d.Width != 0 {
		t.Errorf("a PNG four billion wide: %+v", d)
	}
}

// tkhd is a track header of version 0 or 1 with a size and a matrix (a, b: its first two values).
func tkhd(version byte, w, h uint32, a, b int32) []byte {
	matrix, wAt, size := 40, 76, 84
	if version == 1 {
		matrix, wAt, size = 52, 88, 96
	}
	out := make([]byte, size)
	out[0] = version
	binary.BigEndian.PutUint32(out[matrix:], uint32(a))
	binary.BigEndian.PutUint32(out[matrix+4:], uint32(b))
	binary.BigEndian.PutUint32(out[wAt:], w<<16)
	binary.BigEndian.PutUint32(out[wAt+4:], h<<16)
	return box("tkhd", out)
}

func TestDetailsOfAVideo(t *testing.T) {
	sound := box("trak", tkhd(0, 0, 0, 0x10000, 0))
	for _, version := range []byte{0, 1} {
		flat := box("moov", mvhd0(1000, 12_500), sound, box("trak", tkhd(version, 1920, 1080, 0x10000, 0)))
		d := detailsOf(append(box("ftyp", []byte("isom")), flat...), "v.mp4")
		if d.Width != 1920 || d.Height != 1080 || d.DurationMs != 12_500 {
			t.Errorf("v%d: %+v", version, d)
		}
		upright := box("moov", mvhd0(1000, 3000), sound, box("trak", tkhd(version, 1920, 1080, 0, 0x10000)))
		if d := detailsOf(upright, "v.mov"); d.Width != 1080 || d.Height != 1920 {
			t.Errorf("v%d upright: %+v", version, d)
		}
		turnedBack := box("moov", mvhd0(1000, 3000), box("trak", tkhd(version, 1920, 1080, 0, -0x10000)))
		if d := detailsOf(turnedBack, "v.mov"); d.Width != 1080 || d.Height != 1920 {
			t.Errorf("v%d turned the other way: %+v", version, d)
		}
	}
	// A header too short for its size, or a size of nonsense: the duration still, no size.
	short := box("moov", mvhd0(1000, 3000), box("trak", box("tkhd", make([]byte, 50))))
	if d := detailsOf(short, "v.mp4"); d.Width != 0 || d.DurationMs != 3000 {
		t.Errorf("short header: %+v", d)
	}
	huge := box("moov", mvhd0(1000, 3000), box("trak", tkhd(0, 0xffff, 0xffff, 0x10000, 0)))
	if d := detailsOf(huge, "v.mp4"); d.Width != 0 {
		t.Errorf("a size of nonsense: %+v", d)
	}
	// Not a video by its name or type: not read as one.
	if d := detailsOf(box("moov", mvhd0(1000, 3000)), "notes.txt"); d.DurationMs != 0 {
		t.Errorf("read a text file as a video: %+v", d)
	}
}
