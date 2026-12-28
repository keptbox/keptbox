package preview

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"testing"
	"time"
)

// manyScans is a progressive JPEG that walks through its whole picture as many times as is said: each walk is some 50 bytes in the file, and
// 40 ms of work with 48 megapixels.
func manyScans(w, h, scans int) []byte {
	out := []byte{0xff, 0xd8}
	seg := func(kind byte, b ...byte) {
		out = append(out, 0xff, kind)
		out = binary.BigEndian.AppendUint16(out, uint16(len(b)+2))
		out = append(out, b...)
	}
	one := append([]byte{1}, make([]byte, 15)...)
	seg(0xdb, append([]byte{0}, bytes.Repeat([]byte{1}, 64)...)...)
	seg(0xc2, 8, byte(h>>8), byte(h), byte(w>>8), byte(w), 1, 1, 0x11, 0)
	seg(0xc4, append(append([]byte{0x00}, one...), 0x00)...) // the only code: nothing changes
	seg(0xc4, append(append([]byte{0x10}, one...), 0xe0)...) // the only code: a run of empty blocks, 14 bits of length follow
	blocks := ((w + 7) / 8) * ((h + 7) / 8)
	seg(0xda, 1, 1, 0, 0, 0, 0)
	out = append(out, make([]byte, blocks/8+1)...)
	var run []byte // "0" and fourteen times "1", for each 32,767 blocks
	var held, n uint32
	for range (blocks + 32766) / 32767 {
		held, n = held<<15|0x3fff, n+15
		for ; n >= 8; n -= 8 {
			if run = append(run, byte(held>>(n-8))); run[len(run)-1] == 0xff {
				run = append(run, 0)
			}
		}
	}
	run = append(run, byte(held<<(8-n))|byte(1<<(8-n)-1))
	if run[len(run)-1] == 0xff {
		run = append(run, 0)
	}
	for range scans - 1 {
		seg(0xda, 1, 1, 0, 1, 63, 0)
		out = append(out, run...)
	}
	return append(out, 0xff, 0xd9)
}

// 1.5 MB kept a processor busy for 13 minutes, nobody asking any more; 100 MB would have for days. Real ones have about ten walks.
func TestAPhotoIsNotWalkedThroughWithoutEnd(t *testing.T) {
	s := newService(t)
	for _, scans := range []int{1, 10, mostScans} {
		if _, err := s.Thumbnail(context.Background(), "fine", 256, bytes.NewReader(manyScans(640, 480, scans))); err != nil {
			t.Fatalf("%d walks: %v", scans, err)
		}
	}
	bomb := bytes.NewReader(manyScans(8000, 6000, 400))
	start := time.Now()
	if _, err := s.Thumbnail(context.Background(), "bomb", 256, bomb); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("the thumbnail: %v", err)
	}
	bomb.Seek(0, io.SeekStart)
	if _, err := s.Prepare(context.Background(), "bomb", bomb); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("made ahead: %v", err)
	}
	if err := s.StoreThumbnail(context.Background(), "sent", manyScans(2048, 2048, 400)); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("sent by a browser: %v", err)
	}
	t.Log("all refused after", time.Since(start).Round(time.Millisecond))
}

// Whoever asked is gone, or it takes longer than any photo does: the work ends too, and not only the waiting.
func TestDecodingEndsWithTheOneWhoAsked(t *testing.T) {
	photo := manyScans(8000, 6000, mostScans)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, _, _, err := decodeUpright(ctx, bytes.NewReader(photo)); err == nil || time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("still decoded after %v: %v", time.Since(start), err)
	}
	was := decodeTime
	decodeTime = 100 * time.Millisecond
	defer func() { decodeTime = was }()
	start = time.Now()
	if _, _, _, err := decodeUpright(context.Background(), bytes.NewReader(photo)); !errors.Is(err, ErrTooLarge) || time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("not stopped after %v: %v", time.Since(start), err)
	}
}
