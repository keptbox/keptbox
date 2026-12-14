package drive

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"testing"
)

type entry struct {
	tag, kind uint16
	count     uint32
	value     []byte // goes after the directories if over four bytes
}

func rational(bo binary.ByteOrder, pairs ...uint32) []byte {
	b := make([]byte, 4*len(pairs))
	for i, p := range pairs {
		bo.PutUint32(b[i*4:], p)
	}
	return b
}

// exifBlock builds a TIFF with a top directory, an Exif and a GPS directory.
func exifBlock(bo binary.ByteOrder, date string, gps []entry) []byte {
	var out bytes.Buffer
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
	exifAt := topAt + dirSize(2)
	gpsAt := exifAt + dirSize(1)
	dataAt := gpsAt + dirSize(len(gps))
	var data bytes.Buffer
	dir := func(entries []entry) {
		u16(uint16(len(entries)))
		for _, e := range entries {
			u16(e.tag)
			u16(e.kind)
			u32(e.count)
			if len(e.value) <= 4 {
				out.Write(append(e.value, make([]byte, 4-len(e.value))...))
			} else {
				u32(dataAt + uint32(data.Len()))
				data.Write(e.value)
			}
		}
		u32(0)
	}
	ptr := func(v uint32) []byte { b := make([]byte, 4); bo.PutUint32(b, v); return b }
	dir([]entry{{0x8769, 4, 1, ptr(exifAt)}, {0x8825, 4, 1, ptr(gpsAt)}})
	dir([]entry{{0x9003, 2, uint32(len(date) + 1), append([]byte(date), 0)}})
	dir(gps)
	out.Write(data.Bytes())
	return out.Bytes()
}

func jpegWith(tiffBytes []byte) []byte {
	seg := append([]byte("Exif\x00\x00"), tiffBytes...)
	var b bytes.Buffer
	b.Write([]byte{0xff, 0xd8})
	b.Write([]byte{0xff, 0xe0, 0, 4, 1, 2}) // another segment first
	b.Write([]byte{0xff, 0xe1})
	binary.Write(&b, binary.BigEndian, uint16(len(seg)+2))
	b.Write(seg)
	b.Write([]byte{0xff, 0xda, 0, 2})
	return b.Bytes()
}

func istanbul(bo binary.ByteOrder) []entry {
	return []entry{
		{1, 2, 2, []byte("N\x00")},
		{2, 5, 3, rational(bo, 41, 1, 0, 1, 3600, 100)},
		{3, 2, 2, []byte("E\x00")},
		{4, 5, 3, rational(bo, 29, 1, 30, 1, 0, 1)},
	}
}

func TestPhotoFacts(t *testing.T) {
	for name, bo := range map[string]binary.ByteOrder{"little": binary.LittleEndian, "big": binary.BigEndian} {
		f := readPhotoFacts(bytes.NewReader(jpegWith(exifBlock(bo, "2021:11:07 18:30:05", istanbul(bo)))))
		if got := f.taken.Format("2006-01-02 15:04:05"); got != "2021-11-07 18:30:05" {
			t.Errorf("%s: taken %s", name, got)
		}
		if !f.hasPlace || f.lat < 41.009 || f.lat > 41.011 || f.lon != 29.5 {
			t.Errorf("%s: place %+v", name, f)
		}
	}
}

func TestPhotoFactsSouthAndWest(t *testing.T) {
	bo := binary.ByteOrder(binary.LittleEndian)
	gps := istanbul(bo)
	gps[0].value, gps[2].value = []byte("S\x00"), []byte("W\x00")
	f := readPhotoFacts(bytes.NewReader(jpegWith(exifBlock(bo, "2021:11:07 18:30:05", gps))))
	if f.lat >= 0 || f.lon >= 0 {
		t.Fatalf("%+v", f)
	}
}

func TestPhotoFactsLeavesOutWhatMakesNoSense(t *testing.T) {
	bo := binary.ByteOrder(binary.LittleEndian)
	for name, gps := range map[string][]entry{
		"no fix":       {{2, 5, 3, rational(bo, 0, 1, 0, 1, 0, 1)}, {4, 5, 3, rational(bo, 0, 1, 0, 1, 0, 1)}},
		"division":     {{2, 5, 3, rational(bo, 41, 0, 0, 1, 0, 1)}, {4, 5, 3, rational(bo, 29, 1, 0, 1, 0, 1)}},
		"off the map":  {{2, 5, 3, rational(bo, 91, 1, 0, 1, 0, 1)}, {4, 5, 3, rational(bo, 29, 1, 0, 1, 0, 1)}},
		"no longitude": {{2, 5, 3, rational(bo, 41, 1, 0, 1, 0, 1)}},
		"wrong kind":   {{2, 3, 3, []byte{1, 0, 2, 0, 3, 0}}, {4, 5, 3, rational(bo, 29, 1, 0, 1, 0, 1)}},
	} {
		if f := readPhotoFacts(bytes.NewReader(jpegWith(exifBlock(bo, "2021:11:07 18:30:05", gps)))); f.hasPlace {
			t.Errorf("%s: %+v", name, f)
		}
	}
	for _, date := range []string{"0000:00:00 00:00:00", "    :  :     :  :  ", "yesterday", "9999:01:01 00:00:00"} {
		if f := readPhotoFacts(bytes.NewReader(jpegWith(exifBlock(bo, date, nil)))); !f.taken.IsZero() {
			t.Errorf("%q: %v", date, f.taken)
		}
	}
}

// Whatever is uploaded, reading it must not panic or run away.
func TestPhotoFactsSurvivesDamage(t *testing.T) {
	bo := binary.ByteOrder(binary.BigEndian)
	whole := exifBlock(bo, "2021:11:07 18:30:05", istanbul(bo))
	for n := range len(whole) {
		parseExif(whole[:n])
		readPhotoFacts(bytes.NewReader(jpegWith(whole[:n])))
	}
	r := rand.New(rand.NewSource(7))
	for range 20000 {
		b := bytes.Clone(whole)
		for range 1 + r.Intn(6) {
			b[r.Intn(len(b))] = byte(r.Intn(256))
		}
		parseExif(b)
	}
	for _, input := range [][]byte{nil, {0xff}, {0xff, 0xd8}, {0xff, 0xd8, 0xff, 0xe1, 0, 0}, {0xff, 0xd8, 0xff, 0xe1, 0xff, 0xff}} {
		readPhotoFacts(bytes.NewReader(input))
	}
}

// PhotoTaken is a JPEG that says when and where it was taken, for the tests outside this package.
func PhotoTaken(date string) string {
	bo := binary.ByteOrder(binary.LittleEndian)
	return string(jpegWith(exifBlock(bo, date, istanbul(bo))))
}
