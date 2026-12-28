package preview

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"io"
	"time"
)

// maxJPEGHeaderBytes bounds how much of a JPEG we scan before the first scan (SOS)
// so a huge file with no SOS cannot hold a preview worker scanning gigabytes of zeroes.
const maxJPEGHeaderBytes = 4 << 20

// jpegHeader holds what the markers before the first scan say about a JPEG:
// its EXIF orientation, whether it is progressive (SOF2), and each component's
// sampling factors. Go's image/jpeg allocates DCT coefficient buffers for every
// 8x8 block of a progressive JPEG until the whole picture is read.
type jpegHeader struct {
	orientation int
	progressive bool
	comps       int
	hs, vs      [4]int
	rgb         bool
	jfif        bool
	adobe       bool
	adobeTrans  byte
	sawSOS      bool
}

type ctxLimitReader struct {
	ctx  context.Context
	r    io.Reader
	left int64
	err  error
}

func (l *ctxLimitReader) Read(p []byte) (int, error) {
	if l.err != nil {
		return 0, l.err
	}
	if err := l.ctx.Err(); err != nil {
		l.err = err
		return 0, err
	}
	if l.left <= 0 {
		l.err = ErrUnsupported
		return 0, ErrUnsupported
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	return n, err
}

// scanJPEGHeader reads JPEG markers up to the first scan (SOS) or end of image (EOI),
// stopping if ctx ends or more than maxJPEGHeaderBytes pass without seeing SOS.
func scanJPEGHeader(ctx context.Context, r io.Reader) (jpegHeader, error) {
	h := jpegHeader{orientation: 1}
	lr := &ctxLimitReader{ctx: ctx, r: r, left: maxJPEGHeaderBytes}
	br := bufio.NewReader(lr)
	var soi [2]byte
	if _, err := io.ReadFull(br, soi[:]); err != nil || soi != [2]byte{0xFF, 0xD8} {
		return h, lr.err
	}
	for {
		b, err := br.ReadByte()
		if err != nil {
			return h, lr.err
		}
		if b != 0xFF {
			continue // extraneous bytes before a marker, skipped as image/jpeg does
		}
		marker, err := br.ReadByte()
		for err == nil && marker == 0xFF { // fill bytes
			marker, err = br.ReadByte()
		}
		if err != nil {
			return h, lr.err
		}
		if marker == 0xDA { // SOS
			h.sawSOS = true
			return h, nil
		}
		if marker == 0xD9 { // EOI
			return h, nil
		}
		if marker == 0x00 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		var l [2]byte
		if _, err := io.ReadFull(br, l[:]); err != nil {
			return h, lr.err
		}
		n := int(binary.BigEndian.Uint16(l[:])) - 2
		if n < 0 {
			return h, lr.err
		}
		switch marker {
		case 0xC0, 0xC1, 0xC2: // SOF0 (baseline), SOF1 (extended), SOF2 (progressive)
			if n < 6 {
				return h, lr.err
			}
			segLen := min(n, 18)
			var seg [18]byte
			if _, err := io.ReadFull(br, seg[:segLen]); err != nil {
				return h, lr.err
			}
			if n > segLen {
				if _, err := br.Discard(n - segLen); err != nil {
					return h, lr.err
				}
			}
			if seg[0] != 8 {
				continue
			}
			nc := int(seg[5])
			if (nc != 1 && nc != 3 && nc != 4) || n < 6+3*nc {
				continue
			}
			var ids [4]byte
			var hs, vs [4]int
			maxH, maxV := 1, 1
			ok := true
			for i := range nc {
				ids[i] = seg[6+3*i]
				hv := seg[7+3*i]
				hi, vi := int(hv>>4), int(hv&0x0f)
				if hi < 1 || hi > 4 || vi < 1 || vi > 4 {
					ok = false
					break
				}
				if nc == 1 {
					// image/jpeg treats grayscale as non-interleaved 1x1 regardless of H/V.
					hi, vi = 1, 1
				}
				hs[i], vs[i] = hi, vi
				maxH, maxV = max(maxH, hi), max(maxV, vi)
			}
			if ok && nc > 1 {
				for i := range nc {
					if maxH%hs[i] != 0 || maxV%vs[i] != 0 {
						ok = false
						break
					}
				}
			}
			if ok {
				h.comps = nc
				h.progressive = marker == 0xC2
				h.hs, h.vs = hs, vs
				h.rgb = nc == 3 && ids[0] == 'R' && ids[1] == 'G' && ids[2] == 'B'
			}
		case 0xE0: // APP0 (JFIF): non-JFIF APP0 clears jfif, matching image/jpeg.processApp0Marker
			if n < 5 {
				if _, err := br.Discard(n); err != nil {
					return h, lr.err
				}
				continue
			}
			var seg [5]byte
			if _, err := io.ReadFull(br, seg[:]); err != nil {
				return h, lr.err
			}
			if n > 5 {
				if _, err := br.Discard(n - 5); err != nil {
					return h, lr.err
				}
			}
			h.jfif = string(seg[:]) == "JFIF\x00"
		case 0xE1: // APP1 (EXIF)
			if h.orientation == 1 && n >= 14 && n <= 64<<10 {
				seg := make([]byte, n)
				if _, err := io.ReadFull(br, seg); err != nil {
					return h, lr.err
				}
				if o := exifOrientation(seg); o != 0 {
					h.orientation = o
				}
			} else if _, err := br.Discard(n); err != nil {
				return h, lr.err
			}
		case 0xEE: // APP14 (Adobe)
			if n < 12 {
				if _, err := br.Discard(n); err != nil {
					return h, lr.err
				}
				continue
			}
			var seg [12]byte
			if _, err := io.ReadFull(br, seg[:]); err != nil {
				return h, lr.err
			}
			if n > 12 {
				if _, err := br.Discard(n - 12); err != nil {
					return h, lr.err
				}
			}
			if string(seg[:5]) == "Adobe" {
				h.adobe = true
				h.adobeTrans = seg[11]
			}
		default:
			if _, err := br.Discard(n); err != nil {
				return h, lr.err
			}
		}
	}
}

// isRGB matches Go's image/jpeg.decoder.isRGB(): non-JFIF 3-component JPEGs with either
// Adobe APP14 transform 0 or component IDs 'R','G','B' allocate an extra 4 B/px RGBA buffer.
func (j jpegHeader) isRGB() bool {
	if j.comps != 3 || j.jfif {
		return false
	}
	return (j.adobe && j.adobeTrans == 0) || j.rgb
}

// decodeBytes bounds the memory Go's image/jpeg allocates for a w×h image with this header,
// including progressive coefficient buffers ([64]int32 per 8x8 block per component),
// Go 1.27 flex-mode 4:4:4 subsampling, and RGB/CMYK conversion buffers held alongside them.
func (j jpegHeader) decodeBytes(w, h int) int64 {
	if j.comps == 0 {
		return 0
	}
	maxH, maxV := 1, 1
	if j.comps > 1 {
		for i := range j.comps {
			maxH = max(maxH, j.hs[i])
			maxV = max(maxV, j.vs[i])
		}
	}
	mxx := int64((w + 8*maxH - 1) / (8 * maxH))
	myy := int64((h + 8*maxV - 1) / (8 * maxV))
	base := (mxx * int64(8*maxH)) * (myy * int64(8*maxV))

	var imgBytes int64
	switch j.comps {
	case 1:
		imgBytes = base
	case 3:
		// Go 1.27 enters flex mode (allocating YCbCrSubsampleRatio444 = 3 B/px) for any
		// sampling factors outside the six standard ratios.
		bppNum := int64(3 * maxH * maxV)
		if j.hs[1] == j.hs[2] && j.vs[1] == j.vs[2] && j.hs[0] == maxH && j.vs[0] == maxV {
			switch (maxH/j.hs[1])<<4 | (maxV / j.vs[1]) {
			case 0x11, 0x12, 0x21, 0x22, 0x41, 0x42:
				bppNum = int64(j.hs[0]*j.vs[0] + 2*j.hs[1]*j.vs[1])
			}
		}
		imgBytes = base * bppNum / int64(maxH*maxV)
		if j.isRGB() {
			imgBytes += int64(w) * int64(h) * 4
		}
	case 4:
		imgBytes = base*3 + base*int64(j.hs[3]*j.vs[3])/int64(maxH*maxV) + int64(w)*int64(h)*4
	}
	var progBytes int64
	if j.progressive {
		for i := range j.comps {
			progBytes += mxx * myy * int64(j.hs[i]) * int64(j.vs[i]) * 256
		}
	}
	return imgBytes + progBytes
}

type jpegGuardState int

const (
	guardSOI0 jpegGuardState = iota
	guardSOI1
	guardScan
	guardFF
	guardLen0
	guardLen1
	guardSkip
	guardDone
)

// mostScans is how often a JPEG may walk through its whole picture. Those that are shown coarse at first have about ten walks, the most tightly
// packed about twenty. A walk that changes nothing takes a few bytes of the file and as long as any other.
const mostScans = 64

// decodeTime is how long a picture may take: the largest one on a small computer takes a fraction of it.
var decodeTime = 2 * time.Minute // a variable for tests

// decodeGuard is what a decoder reads a picture through. It ends with the one who asked, or when it has taken too long: a decoder cannot be
// told to stop, but it goes on reading to the end. A JPEG may have only so many walks. And with narrow, a crafted APP0 or APP14 marker
// placed after SOS cannot flip image/jpeg into convertToRGB() (+4 B/px) past our memory limit.
type decodeGuard struct {
	ctx          context.Context
	until        time.Time
	r            io.Reader
	jpeg, narrow bool
	scans        int

	state     jpegGuardState
	sawSOS    bool
	curMarker byte
	segLen    int
	skip      int
	tripped   bool
}

func (g *decodeGuard) Read(p []byte) (int, error) {
	if err := g.ctx.Err(); err != nil {
		return 0, err
	}
	if g.tripped = g.tripped || time.Now().After(g.until); g.tripped {
		return 0, ErrTooLarge
	}
	n, err := g.r.Read(p)
	for i := 0; g.jpeg && i < n; i++ {
		switch g.state {
		case guardScan: // most of a photo, and only 0xFF says anything there
			next := bytes.IndexByte(p[i:n], 0xFF)
			if next < 0 {
				return n, err
			}
			i += next
		case guardSkip:
			past := min(g.skip, n-i) - 1
			g.skip -= past
			i += past
		case guardDone:
			return n, err
		}
		if !g.step(p[i]) {
			g.tripped = true
			return 0, ErrTooLarge
		}
	}
	return n, err
}

func (g *decodeGuard) step(b byte) bool {
	switch g.state {
	case guardSOI0:
		if b == 0xFF {
			g.state = guardSOI1
		}
	case guardSOI1:
		if b == 0xD8 {
			g.state = guardScan
		} else if b != 0xFF {
			g.state = guardSOI0
		}
	case guardScan:
		if b == 0xFF {
			g.state = guardFF
		}
	case guardFF:
		switch {
		case b == 0xFF:
			// fill byte
		case b == 0x00 || (b >= 0xD0 && b <= 0xD7):
			g.state = guardScan
		case b == 0xD9:
			g.state = guardDone
		default:
			if g.narrow && g.sawSOS && (b == 0xE0 || b == 0xEE) {
				return false
			}
			g.curMarker = b
			g.state = guardLen0
		}
	case guardLen0:
		g.segLen = int(b) << 8
		g.state = guardLen1
	case guardLen1:
		g.segLen |= int(b)
		if g.curMarker == 0xDA {
			g.sawSOS = true
			if g.scans++; g.scans > mostScans {
				return false
			}
		}
		if g.segLen <= 2 {
			g.state = guardScan
		} else {
			g.skip = g.segLen - 2
			g.state = guardSkip
		}
	case guardSkip:
		g.skip--
		if g.skip == 0 {
			g.state = guardScan
		}
	case guardDone:
	}
	return true
}

// jpegOrientation returns the EXIF orientation (1–8) of a JPEG, or 1 when
// there is none. Phones store photos "sideways" and record how to turn them.
func jpegOrientation(r io.Reader) int {
	h, _ := scanJPEGHeader(context.Background(), r)
	return h.orientation
}

// exifOrientation reads the orientation tag from an APP1 segment, or returns 0.
func exifOrientation(seg []byte) int {
	if len(seg) < 14 || string(seg[:6]) != "Exif\x00\x00" {
		return 0
	}
	t := seg[6:]
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	if bo.Uint16(t[2:4]) != 42 {
		return 0
	}
	off := int(bo.Uint32(t[4:8]))
	if off < 8 || off+2 > len(t) {
		return 0
	}
	count := int(bo.Uint16(t[off:]))
	for i := range count {
		e := off + 2 + i*12
		if e+12 > len(t) {
			return 0
		}
		if bo.Uint16(t[e:]) != 0x0112 {
			continue
		}
		if bo.Uint16(t[e+2:]) != 3 || bo.Uint32(t[e+4:]) != 1 { // one SHORT
			return 0
		}
		if v := int(bo.Uint16(t[e+8:])); v >= 1 && v <= 8 {
			return v
		}
		return 0
	}
	return 0
}

// orient returns img turned the way the EXIF orientation o asks for.
func orient(img *image.RGBA, o int) *image.RGBA {
	if o <= 1 || o > 8 {
		return img
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			var sx, sy int
			switch o {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			si := img.PixOffset(sx, sy)
			di := out.PixOffset(x, y)
			copy(out.Pix[di:di+4], img.Pix[si:si+4])
		}
	}
	return out
}
