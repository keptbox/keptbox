package preview

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

// flatJPEG builds a small, valid, solid-colour JPEG of w×h pixels.
// progressive selects SOF2 instead of SOF0. hv gives the (H, V) sampling factor of each component
// (1 component = Gray, 3 = YCbCr, 4 = Adobe CMYK).
func flatJPEG(w, h int, progressive bool, comps int, hv ...[2]int) []byte {
	var buf bytes.Buffer
	writeMarker := func(marker byte, payload []byte) {
		buf.Write([]byte{0xFF, marker, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)})
		buf.Write(payload)
	}
	buf.Write([]byte{0xFF, 0xD8}) // SOI
	if comps == 4 {
		// Adobe APP14, transform 0 (CMYK)
		writeMarker(0xEE, []byte{'A', 'd', 'o', 'b', 'e', 0, 100, 0, 0, 0, 0, 0})
	}
	// DQT: table 0, all 1s (8-bit)
	dqt := make([]byte, 1+64)
	dqt[0] = 0
	for i := 1; i < len(dqt); i++ {
		dqt[i] = 1
	}
	writeMarker(0xDB, dqt)

	// SOF0 (baseline) or SOF2 (progressive)
	sof := make([]byte, 6+3*comps)
	sof[0] = 8
	binary.BigEndian.PutUint16(sof[1:], uint16(h))
	binary.BigEndian.PutUint16(sof[3:], uint16(w))
	sof[5] = byte(comps)
	for i := range comps {
		sof[6+3*i] = byte(i + 1)
		if comps == 4 && i == 3 {
			sof[6+3*i] = 'K'
		}
		sof[7+3*i] = byte(hv[i][0]<<4 | hv[i][1])
		sof[8+3*i] = 0
	}
	sofMarker := byte(0xC0)
	if progressive {
		sofMarker = 0xC2
	}
	writeMarker(sofMarker, sof)

	// DHT: two complete 2-symbol tables (class 0 DC id 0, class 1 AC id 0).
	// Code '0' (1 bit) -> symbol 0x00 (DC diff 0 or AC EOB); code '1' -> 0x01.
	dht := make([]byte, 0, 2*(1+16+2))
	for _, tc := range []byte{0x00, 0x10} {
		dht = append(dht, tc)
		dht = append(dht, 2) // 2 codes of length 1
		for range 15 {
			dht = append(dht, 0)
		}
		dht = append(dht, 0x00, 0x01)
	}
	writeMarker(0xC4, dht)

	// Encode zero bit-stream of nbits zero bits with JPEG 0xFF byte stuffing.
	writeZeros := func(nbits int64) {
		nbytes := (nbits + 7) / 8
		chunk := bytes.Repeat([]byte{0x00}, 32<<10)
		for nbytes > 0 {
			k := min(nbytes, int64(len(chunk)))
			buf.Write(chunk[:k])
			nbytes -= k
		}
	}

	maxH, maxV := 1, 1
	if comps == 1 {
		hv = [][2]int{{1, 1}}
	} else {
		for i := range comps {
			maxH = max(maxH, hv[i][0])
			maxV = max(maxV, hv[i][1])
		}
	}
	mxx := int64((w + 8*maxH - 1) / (8 * maxH))
	myy := int64((h + 8*maxV - 1) / (8 * maxV))

	if !progressive {
		// Single interleaved scan: DC (1 zero bit) + AC EOB (1 zero bit) per block.
		sos := make([]byte, 1+2*comps+3)
		sos[0] = byte(comps)
		for i := range comps {
			if comps == 4 && i == 3 {
				sos[1+2*i] = 'K'
			} else {
				sos[1+2*i] = byte(i + 1)
			}
			sos[2+2*i] = 0x00
		}
		writeMarker(0xDA, sos)
		var blocks int64
		for i := range comps {
			blocks += mxx * myy * int64(hv[i][0]) * int64(hv[i][1])
		}
		writeZeros(blocks * 2)
	} else {
		// DC scan (interleaved if comps > 1, else single component): 1 zero bit per block.
		dc := make([]byte, 1+2*comps+3)
		dc[0] = byte(comps)
		for i := range comps {
			if comps == 4 && i == 3 {
				dc[1+2*i] = 'K'
			} else {
				dc[1+2*i] = byte(i + 1)
			}
			dc[2+2*i] = 0x00
		}
		writeMarker(0xDA, dc)
		var dcBlocks int64
		for i := range comps {
			dcBlocks += mxx * myy * int64(hv[i][0]) * int64(hv[i][1])
		}
		writeZeros(dcBlocks)

		// One AC scan per component: Ss=1, Se=63, Ah=0, Al=0; 1 EOB zero bit per block.
		for i := range comps {
			ac := make([]byte, 6)
			ac[0] = 1
			if comps == 4 && i == 3 {
				ac[1] = 'K'
			} else {
				ac[1] = byte(i + 1)
			}
			ac[2] = 0x00
			ac[3], ac[4] = 1, 63
			writeMarker(0xDA, ac)
			writeZeros(mxx * myy * int64(hv[i][0]) * int64(hv[i][1]))
		}
	}
	buf.Write([]byte{0xFF, 0xD9}) // EOI
	return buf.Bytes()
}

// A progressive JPEG holds DCT coefficients for every 8x8 block of every component until the whole
// picture is read: 15 B/px for 4:4:4 (600 MB at 40 MP), 7.5 B/px for 4:2:0, 5 B/px for Gray,
// 24 B/px for CMYK. Ordinary big photos (50 MP sequential JPEG, 12 MP progressive 4:2:0) still decode.
func TestProgressiveJPEGMemoryLimit(t *testing.T) {
	wasBig := bigAllowed
	t.Cleanup(func() { bigAllowed = wasBig })

	// Confirm our generator produces a genuinely decodable progressive 4:4:4 JPEG.
	small := flatJPEG(32, 32, true, 3, [2]int{1, 1}, [2]int{1, 1}, [2]int{1, 1})
	if img, err := jpeg.Decode(bytes.NewReader(small)); err != nil || img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
		t.Fatalf("test helper produced invalid progressive JPEG: %v", err)
	}

	// 40 MP (5000x8000) progressive 4:4:4: holds ~600 MB -> must be refused with ErrTooLarge.
	bigAllowed = func() bool { return true }
	bomb40 := flatJPEG(5000, 8000, true, 3, [2]int{1, 1}, [2]int{1, 1}, [2]int{1, 1})
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := render(context.Background(), bytes.NewReader(bomb40), 256)
	runtime.ReadMemStats(&after)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("40 MP progressive 4:4:4: got %v (allocated %d MB), want ErrTooLarge", err, (after.TotalAlloc-before.TotalAlloc)>>20)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 16<<20 {
		t.Errorf("40 MP progressive 4:4:4 allocated %d MB before refusal", took>>20)
	}

	// Same bomb with 100 COM markers before SOF2 must still be refused.
	var pad bytes.Buffer
	pad.Write(bomb40[:2])
	for range 100 {
		pad.Write([]byte{0xFF, 0xFE, 0x00, 0x02})
	}
	pad.Write(bomb40[2:])
	if _, err := render(context.Background(), bytes.NewReader(pad.Bytes()), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("40 MP progressive 4:4:4 with COM padding: got %v, want ErrTooLarge", err)
	}

	// 120 MP (12000x10000) progressive 4:4:4: ~1.8 GB -> must be refused even with bigAllowed.
	bomb120 := flatJPEG(12000, 10000, true, 3, [2]int{1, 1}, [2]int{1, 1}, [2]int{1, 1})
	if _, err := render(context.Background(), bytes.NewReader(bomb120), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("120 MP progressive 4:4:4: got %v, want ErrTooLarge", err)
	}

	// 40 MP progressive 4:2:0: ~300 MB -> over 160 MB normal limit, within 400 MB bigLane.
	prog420 := flatJPEG(5000, 8000, true, 3, [2]int{2, 2}, [2]int{1, 1}, [2]int{1, 1})
	bigAllowed = func() bool { return false }
	if _, err := render(context.Background(), bytes.NewReader(prog420), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("40 MP progressive 4:2:0 on small machine: got %v, want ErrTooLarge", err)
	}
	bigAllowed = func() bool { return true }
	if _, err := render(context.Background(), bytes.NewReader(prog420), 256); err != nil {
		t.Fatalf("40 MP progressive 4:2:0 on big machine: %v", err)
	}

	// 85 MP progressive Gray: 5 B/px = 425 MB -> refused even with bigAllowed.
	bombGray := flatJPEG(8500, 10000, true, 1, [2]int{1, 1})
	if _, err := render(context.Background(), bytes.NewReader(bombGray), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("85 MP progressive Gray: got %v, want ErrTooLarge", err)
	}

	// 25 MP progressive CMYK: 24 B/px = 600 MB -> refused even with bigAllowed.
	bombCMYK := flatJPEG(5000, 5000, true, 4, [2]int{1, 1}, [2]int{1, 1}, [2]int{1, 1}, [2]int{1, 1})
	if _, err := render(context.Background(), bytes.NewReader(bombCMYK), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("25 MP progressive CMYK: got %v, want ErrTooLarge", err)
	}

	// Ordinary 12 MP phone photo saved as progressive 4:2:0 (~90 MB <= 160 MB): allowed even on small machine.
	bigAllowed = func() bool { return false }
	phone12 := flatJPEG(4000, 3000, true, 3, [2]int{2, 2}, [2]int{1, 1}, [2]int{1, 1})
	if _, err := render(context.Background(), bytes.NewReader(phone12), 256); err != nil {
		t.Fatalf("12 MP progressive 4:2:0: %v", err)
	}

	// Ordinary 50 MP JPEG (8000x6250) sequential 4:2:0: allowed on >=2 GB machine.
	bigAllowed = func() bool { return true }
	photo50 := flatJPEG(8000, 6250, false, 3, [2]int{2, 2}, [2]int{1, 1}, [2]int{1, 1})
	if _, err := render(context.Background(), bytes.NewReader(photo50), 256); err != nil {
		t.Fatalf("50 MP sequential 4:2:0: %v", err)
	}
}

// A client that leaves while waiting for the big-photo lane must not keep waiting or decode.
func TestBigPhotoWaitHonoursContext(t *testing.T) {
	was := [...]int64{pixelLimit, byteLimit, bigPixelLimit, bigByteLimit}
	wasBig := bigAllowed
	t.Cleanup(func() {
		pixelLimit, byteLimit, bigPixelLimit, bigByteLimit = was[0], was[1], was[2], was[3]
		bigAllowed = wasBig
	})
	pixelLimit, byteLimit, bigPixelLimit, bigByteLimit = 100, 400, 10_000, 40_000
	bigAllowed = func() bool { return true }

	// Occupy bigLane so the next big decode has to wait; release after 300ms so a buggy wait fails cleanly.
	bigLane <- struct{}{}
	var once sync.Once
	release := func() { once.Do(func() { <-bigLane }) }
	stop := make(chan struct{})
	go func() {
		select {
		case <-stop:
		case <-time.After(300 * time.Millisecond):
			release()
		}
	}()
	defer func() {
		close(stop)
		release()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	s := newService(t)
	src := tmpFile(t, "big.jpg", flatJPEG(60, 60, false, 3, [2]int{1, 1}, [2]int{1, 1}, [2]int{1, 1}))
	start := time.Now()
	_, err := s.Thumbnail(ctx, "bigwait-1", 256, src)
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context error", err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatalf("waited %v despite cancelled context", time.Since(start))
	}
	if s.HasThumbnail("bigwait-1") {
		t.Fatal("decoded despite cancelled context")
	}
}

// A 100 MB PDF still gets its first page and is not refused by size.
func TestLargePDFIsNotRefusedBySize(t *testing.T) {
	s := service(t)
	if !s.CanFrame("big.pdf", "application/pdf") {
		t.Skip("no PDF renderer here")
	}
	path := filepath.Join(t.TempDir(), "big.pdf")
	if err := os.WriteFile(path, append(onePagePDF(), []byte("\n%")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 100<<20); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(context.Background(), "bigpdf-1", "big.pdf", "application/pdf", opened(t, path)); err != nil {
		t.Fatalf("100 MB PDF: %v", err)
	}
	if !s.HasThumbnail("bigpdf-1") {
		t.Fatal("no picture kept for 100 MB PDF")
	}
}

type jpegBuildOpts struct {
	jfif         bool
	nonJFIFApp0  bool
	adobe        bool
	adobeTrans   byte
	rgbIDs       bool
	postSOSApp0  bool
	postSOSAdobe bool
}

// customJPEG builds a valid flat-colour JPEG with explicit APP0/APP14/component-ID/post-SOS options.
func customJPEG(w, h int, progressive bool, hv [][2]int, opts jpegBuildOpts) []byte {
	comps := len(hv)
	var buf bytes.Buffer
	writeMarker := func(marker byte, payload []byte) {
		buf.Write([]byte{0xFF, marker, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)})
		buf.Write(payload)
	}
	buf.Write([]byte{0xFF, 0xD8}) // SOI
	if opts.jfif {
		writeMarker(0xE0, []byte{'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0})
	}
	if opts.nonJFIFApp0 {
		writeMarker(0xE0, []byte{'J', 'F', 'X', 'X', 0, 0x10})
	}
	if opts.adobe {
		writeMarker(0xEE, []byte{'A', 'd', 'o', 'b', 'e', 0, 100, 0, 0, 0, 0, opts.adobeTrans})
	}
	dqt := make([]byte, 1+64)
	dqt[0] = 0
	for i := 1; i < len(dqt); i++ {
		dqt[i] = 1
	}
	writeMarker(0xDB, dqt)

	ids := [4]byte{1, 2, 3, 'K'}
	if opts.rgbIDs && comps == 3 {
		ids = [4]byte{'R', 'G', 'B', 0}
	}
	sof := make([]byte, 6+3*comps)
	sof[0] = 8
	binary.BigEndian.PutUint16(sof[1:], uint16(h))
	binary.BigEndian.PutUint16(sof[3:], uint16(w))
	sof[5] = byte(comps)
	for i := range comps {
		sof[6+3*i] = ids[i]
		sof[7+3*i] = byte(hv[i][0]<<4 | hv[i][1])
		sof[8+3*i] = 0
	}
	sofMarker := byte(0xC0)
	if progressive {
		sofMarker = 0xC2
	}
	writeMarker(sofMarker, sof)

	dht := make([]byte, 0, 2*(1+16+2))
	for _, tc := range []byte{0x00, 0x10} {
		dht = append(dht, tc, 2)
		for range 15 {
			dht = append(dht, 0)
		}
		dht = append(dht, 0x00, 0x01)
	}
	writeMarker(0xC4, dht)

	writeZeros := func(nbits int64) {
		nbytes := (nbits + 7) / 8
		chunk := bytes.Repeat([]byte{0x00}, 32<<10)
		for nbytes > 0 {
			k := min(nbytes, int64(len(chunk)))
			buf.Write(chunk[:k])
			nbytes -= k
		}
	}

	maxH, maxV := 1, 1
	for i := range comps {
		maxH = max(maxH, hv[i][0])
		maxV = max(maxV, hv[i][1])
	}
	mxx := int64((w + 8*maxH - 1) / (8 * maxH))
	myy := int64((h + 8*maxV - 1) / (8 * maxV))

	if !progressive {
		sos := make([]byte, 1+2*comps+3)
		sos[0] = byte(comps)
		for i := range comps {
			sos[1+2*i] = ids[i]
			sos[2+2*i] = 0x00
		}
		writeMarker(0xDA, sos)
		var blocks int64
		for i := range comps {
			blocks += mxx * myy * int64(hv[i][0]) * int64(hv[i][1])
		}
		writeZeros(blocks * 2)
	} else {
		dc := make([]byte, 1+2*comps+3)
		dc[0] = byte(comps)
		for i := range comps {
			dc[1+2*i] = ids[i]
			dc[2+2*i] = 0x00
		}
		writeMarker(0xDA, dc)
		var dcBlocks int64
		for i := range comps {
			dcBlocks += mxx * myy * int64(hv[i][0]) * int64(hv[i][1])
		}
		writeZeros(dcBlocks)
		for i := range comps {
			ac := make([]byte, 6)
			ac[0] = 1
			ac[1] = ids[i]
			ac[2] = 0x00
			ac[3], ac[4] = 1, 63
			writeMarker(0xDA, ac)
			writeZeros(mxx * myy * int64(hv[i][0]) * int64(hv[i][1]))
		}
	}
	if opts.postSOSApp0 {
		writeMarker(0xE0, []byte{'J', 'F', 'X', 'X', 0, 0x10})
	}
	if opts.postSOSAdobe {
		writeMarker(0xEE, []byte{'A', 'd', 'o', 'b', 'e', 0, 100, 0, 0, 0, 0, 0})
	}
	buf.Write([]byte{0xFF, 0xD9}) // EOI
	return buf.Bytes()
}

// JPEG memory accounting must match Go 1.27's image/jpeg for Adobe APP14 RGB conversion buffers,
// RGB component IDs with non-zero Adobe transform, non-JFIF APP0 resetting jfif, post-SOS APP0/APP14
// markers, and Go 1.27 flex-mode subsampling ratios.
func TestJPEGAdobeRGBFlexAndPostSOSAccounting(t *testing.T) {
	wasBig := bigAllowed
	t.Cleanup(func() { bigAllowed = wasBig })

	hv444 := [][2]int{{1, 1}, {1, 1}, {1, 1}}
	hvFlex24 := [][2]int{{2, 4}, {1, 1}, {1, 1}}

	// Sanity check: confirm Go 1.27 really decodes each tricky variant into RGBA / 444 YCbCr.
	if img, err := jpeg.Decode(bytes.NewReader(customJPEG(32, 32, false, hv444, jpegBuildOpts{adobe: true, adobeTrans: 0}))); err != nil {
		t.Fatalf("small Adobe RGB: %v", err)
	} else if _, ok := img.(*image.RGBA); !ok {
		t.Fatalf("small Adobe RGB decoded as %T, want *image.RGBA", img)
	}
	if img, err := jpeg.Decode(bytes.NewReader(customJPEG(32, 32, false, hv444, jpegBuildOpts{jfif: true, postSOSApp0: true, postSOSAdobe: true}))); err != nil {
		t.Fatalf("small post-SOS Adobe RGB: %v", err)
	} else if _, ok := img.(*image.RGBA); !ok {
		t.Fatalf("small post-SOS Adobe RGB decoded as %T, want *image.RGBA", img)
	}
	if img, err := jpeg.Decode(bytes.NewReader(customJPEG(32, 32, false, hvFlex24, jpegBuildOpts{}))); err != nil {
		t.Fatalf("small flex 0x24: %v", err)
	} else if ycbcr, ok := img.(*image.YCbCr); !ok || ycbcr.SubsampleRatio != image.YCbCrSubsampleRatio444 {
		t.Fatalf("small flex 0x24 decoded as %T, want 444 YCbCr", img)
	}

	// 1. 40 MP sequential 4:4:4 with IDs 1,2,3 and APP14 Adobe transform 0: 120 + 160 = 280 MB > 160 MB.
	bigAllowed = func() bool { return false }
	adobe40 := customJPEG(5000, 8000, false, hv444, jpegBuildOpts{adobe: true, adobeTrans: 0})
	if _, err := render(context.Background(), bytes.NewReader(adobe40), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("40 MP Adobe RGB (IDs 1,2,3) on small machine: got %v, want ErrTooLarge", err)
	}

	// 120 MP sequential 4:4:4 with APP14 transform 0: 360 + 480 = 840 MB > 400 MB.
	bigAllowed = func() bool { return true }
	adobe120 := customJPEG(12000, 10000, false, hv444, jpegBuildOpts{adobe: true, adobeTrans: 0})
	if _, err := render(context.Background(), bytes.NewReader(adobe120), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("120 MP Adobe RGB on big machine: got %v, want ErrTooLarge", err)
	}

	// 2. 40 MP sequential 4:4:4 with IDs 'R','G','B' and APP14 transform 1 (Go still treats as RGB): 280 MB > 160 MB.
	bigAllowed = func() bool { return false }
	rgbTrans1 := customJPEG(5000, 8000, false, hv444, jpegBuildOpts{rgbIDs: true, adobe: true, adobeTrans: 1})
	if _, err := render(context.Background(), bytes.NewReader(rgbTrans1), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("40 MP RGB IDs + Adobe transform 1: got %v, want ErrTooLarge", err)
	}

	// 3. 40 MP sequential 4:4:4 with JFIF APP0 followed by non-JFIF APP0 (JFXX) + APP14 transform 0: 280 MB > 160 MB.
	jfifReset := customJPEG(5000, 8000, false, hv444, jpegBuildOpts{jfif: true, nonJFIFApp0: true, adobe: true, adobeTrans: 0})
	if _, err := render(context.Background(), bytes.NewReader(jfifReset), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("40 MP JFIF reset by JFXX + Adobe RGB: got %v, want ErrTooLarge", err)
	}

	// 4. 40 MP sequential 4:4:4 with JFIF before SOS, then post-SOS JFXX + APP14 transform 0: must not exceed 160 MB.
	postSOS40 := customJPEG(5000, 8000, false, hv444, jpegBuildOpts{jfif: true, postSOSApp0: true, postSOSAdobe: true})
	if _, err := render(context.Background(), bytes.NewReader(postSOS40), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("40 MP post-SOS APP0/APP14 RGB: got %v, want ErrTooLarge", err)
	}

	// 5. Go 1.27 flex-mode subsampling (0x24): 60 MP sequential allocates 180 MB (4:4:4) > 160 MB on small machine,
	// and 60 MP progressive + APP14 transform 0 allocates 180 + 300 + 240 = 720 MB > 400 MB on big machine.
	flexSeq60 := customJPEG(10000, 6000, false, hvFlex24, jpegBuildOpts{})
	if _, err := render(context.Background(), bytes.NewReader(flexSeq60), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("60 MP flex 0x24 sequential on small machine: got %v, want ErrTooLarge", err)
	}
	bigAllowed = func() bool { return true }
	flexProg60 := customJPEG(10000, 6000, true, hvFlex24, jpegBuildOpts{adobe: true, adobeTrans: 0})
	if _, err := render(context.Background(), bytes.NewReader(flexProg60), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("60 MP flex 0x24 progressive + Adobe RGB on big machine: got %v, want ErrTooLarge", err)
	}
}

// paddedZeroReader serves prefix bytes followed by tailZeros zero bytes while counting total bytes read.
type paddedZeroReader struct {
	prefix    []byte
	tailZeros int64
	pos       int64
	bytesRead int64
}

func (r *paddedZeroReader) Read(p []byte) (int, error) {
	total := int64(len(r.prefix)) + r.tailZeros
	if r.pos >= total {
		return 0, io.EOF
	}
	var n int
	if r.pos < int64(len(r.prefix)) {
		n = copy(p, r.prefix[r.pos:])
	} else {
		rem := total - r.pos
		if int64(len(p)) > rem {
			p = p[:rem]
		}
		clear(p)
		n = len(p)
	}
	r.pos += int64(n)
	r.bytesRead += int64(n)
	return n, nil
}

func (r *paddedZeroReader) Seek(offset int64, whence int) (int64, error) {
	total := int64(len(r.prefix)) + r.tailZeros
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.pos + offset
	case io.SeekEnd:
		next = total + offset
	default:
		return 0, errors.New("invalid whence")
	}
	if next < 0 {
		return 0, errors.New("negative seek")
	}
	r.pos = next
	return next, nil
}

// Oversized pixel dimensions must be rejected before scanJPEGHeader scans the file,
// and a JPEG with no SOS marker must stop after a bounded number of header bytes.
func TestScanJPEGHeaderBoundedAndChecksBigPixelLimitFirst(t *testing.T) {
	makeHeader := func(w, h uint16) []byte {
		var buf bytes.Buffer
		buf.Write([]byte{0xFF, 0xD8})
		// APP0 JFIF (so image.DecodeConfig returns right after SOF0)
		jfif := []byte{'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0}
		buf.Write([]byte{0xFF, 0xE0, 0, byte(len(jfif) + 2)})
		buf.Write(jfif)
		// SOF0 3-component
		sof := []byte{8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), 3, 1, 0x11, 0, 2, 0x11, 0, 3, 0x11, 0}
		buf.Write([]byte{0xFF, 0xC0, 0, byte(len(sof) + 2)})
		buf.Write(sof)
		return buf.Bytes()
	}

	// 1. 65000x65000 JPEG with 50 MiB of zeroes and no SOS: must be rejected before scanning the tail.
	huge := &paddedZeroReader{prefix: makeHeader(65000, 65000), tailZeros: 50 << 20}
	if _, _, _, err := decodeUpright(context.Background(), huge); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("65000x65000 JPEG: got %v, want ErrTooLarge", err)
	}
	if huge.bytesRead > 64<<10 {
		t.Fatalf("65000x65000 JPEG read %d bytes before ErrTooLarge, want <= 64 KiB", huge.bytesRead)
	}

	// 2. 100x100 JPEG with 50 MiB of zeroes and no SOS: scanJPEGHeader must cap bytes scanned.
	noSOS := &paddedZeroReader{prefix: makeHeader(100, 100), tailZeros: 50 << 20}
	if _, _, _, err := decodeUpright(context.Background(), noSOS); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("100x100 JPEG without SOS: got %v, want ErrUnsupported", err)
	}
	if noSOS.bytesRead > 8<<20 {
		t.Fatalf("100x100 JPEG without SOS read %d MB, want <= 8 MB", noSOS.bytesRead>>20)
	}
}
