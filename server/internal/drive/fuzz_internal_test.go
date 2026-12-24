package drive

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"testing"
	"time"
	"unicode/utf8"
)

// What reads files anybody can upload, given files nobody would make (threat model, open point 3). With go test each runs
// over its samples; go test -fuzz=FuzzDetails ./internal/drive goes on looking.

// inTime says so when a file of a few kilobytes keeps the server busy.
func inTime(t *testing.T, from time.Time, size int) {
	if d := time.Since(from); d > 5*time.Second {
		t.Fatalf("%v for %d bytes", d, size)
	}
}

func FuzzDetails(f *testing.F) {
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		f.Add(jpegOf(pixel(bo, 6), 4000, 3000), "a.jpg")
		f.Add(jpegWith(exifBlock(bo, "2024:05:06 07:08:09", nil)), "a.jpg")
	}
	f.Add([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x10\x00\x00\x00\x10\x00\x08\x06\x00\x00\x00"), "a.png")
	f.Add(append(box("ftyp", []byte("isom")), box("moov", box("mvhd", mvhd0(1000, 5000)), box("trak", box("tkhd", tkhd(0, 1920, 1080, 0, 1))))...), "a.mp4")
	f.Fuzz(func(t *testing.T, b []byte, name string) {
		from := time.Now()
		d := detailsOf(b, name)
		if d.Width < 0 || d.Height < 0 || d.DurationMs < 0 || d.ISO < 0 {
			t.Fatalf("less than nothing: %+v", d)
		}
		if d.Lat != nil && math.Abs(*d.Lat) > 90 || d.Lon != nil && math.Abs(*d.Lon) > 180 {
			t.Fatalf("not on this earth: %v %v", *d.Lat, *d.Lon)
		}
		if _, err := json.Marshal(d); err != nil { // not a number: the whole answer would fail
			t.Fatalf("%+v: %v", d, err)
		}
		facts := readPhotoFacts(bytes.NewReader(b))
		if facts.hasPlace && (math.IsNaN(facts.lat) || math.IsNaN(facts.lon) || math.Abs(facts.lat) > 90 || math.Abs(facts.lon) > 180) {
			t.Fatalf("a place that is none: %v %v", facts.lat, facts.lon)
		}
		inTime(t, from, len(b))
	})
}

func FuzzVideoHeader(f *testing.F) {
	f.Add(box("moov", box("mvhd", mvhd0(1000, 5000))))
	f.Add(box("moov", box("mvhd", mvhd1(90000, 1<<40))))
	f.Add(shortV1())
	f.Add(overlong(box("moov", box("mvhd", mvhd0(1, 1)))))
	f.Fuzz(func(t *testing.T, b []byte) {
		from := time.Now()
		if d, _ := videoHeader(bytes.NewReader(b), int64(len(b))); d < 0 {
			t.Fatalf("a length of %d", d)
		}
		inTime(t, from, len(b))
	})
}

func FuzzDocumentText(f *testing.F) {
	f.Add(zipWithXML("<w:t>Hello</w:t><w:p/><w:t>there</w:t>"))
	f.Add(zipWithXML("<a><b><c>&lt;&#x41;</c></b>"))
	f.Fuzz(func(t *testing.T, b []byte) {
		from := time.Now()
		for _, inner := range []string{"word/document.xml", "content.xml"} {
			s, err := documentText(bytes.NewReader(b), int64(len(b)), inner)
			if err != nil {
				t.Fatal(err) // a broken document is an empty one, or it is read again and again
			}
			if len(s) > maxIndexedText+maxXMLTextBytes || !utf8.ValidString(s) {
				t.Fatalf("%d bytes, valid %v", len(s), utf8.ValidString(s))
			}
		}
		inTime(t, from, len(b))
	})
}
