package preview

import (
	"image"
	"image/draw"
	"math"
	"math/bits"
)

// shrink makes img w×h by averaging what each new pixel covers, over white, or answers nil for what it does
// not do: pictures barely made smaller, where the average blurs, and kinds no camera or screen makes. Those go
// the general way, which took 1.25 s for a phone's photo to 2048 and 0.6 s to the grid's size, most of the
// time a preview took (ADR 0052). This reads each plane of a JPEG once, in whole numbers.
func shrink(img image.Image, w, h int) *image.RGBA {
	b := img.Bounds()
	if b.Min != (image.Point{}) || w <= 0 || h <= 0 || b.Dx()*10 < w*13 || b.Dy()*10 < h*13 {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	switch src := img.(type) {
	case *image.YCbCr:
		cw, ch := chromaSize(src)
		if cw == 0 || len(src.Y) < src.YStride*(b.Dy()-1)+b.Dx() || len(src.Cb) < src.CStride*(ch-1)+cw || len(src.Cr) < src.CStride*(ch-1)+cw {
			return nil
		}
		small := image.NewYCbCr(dst.Rect, image.YCbCrSubsampleRatio444)
		average(small.Y, src.Y, 1, small.YStride, src.YStride, w, h, b.Dx(), b.Dy())
		average(small.Cb, src.Cb, 1, small.CStride, src.CStride, w, h, cw, ch)
		average(small.Cr, src.Cr, 1, small.CStride, src.CStride, w, h, cw, ch)
		draw.Draw(dst, dst.Rect, small, image.Point{}, draw.Src)
		return dst
	case *image.NRGBA:
		// What is clear must not colour what is beside it: multiplied first, as RGBA keeps it.
		whole := image.NewRGBA(b)
		draw.Draw(whole, b, src, image.Point{}, draw.Src)
		return shrink(whole, w, h)
	case *image.RGBA:
		for c := range 4 {
			average(dst.Pix[c:], src.Pix[c:], 4, dst.Stride, src.Stride, w, h, b.Dx(), b.Dy())
		}
		for i := 0; i < len(dst.Pix); i += 4 { // over white: JPEG has no transparency
			if a := dst.Pix[i+3]; a != 255 {
				for c := range 3 {
					dst.Pix[i+c] = uint8(min(255, int(dst.Pix[i+c])+255-int(a)))
				}
				dst.Pix[i+3] = 255
			}
		}
		return dst
	}
	return nil
}

// chromaSize is how big a JPEG's colour planes are, 0 for a kind not known here.
func chromaSize(m *image.YCbCr) (w, h int) {
	w, h = m.Rect.Dx(), m.Rect.Dy()
	switch m.SubsampleRatio {
	case image.YCbCrSubsampleRatio444:
		return w, h
	case image.YCbCrSubsampleRatio422:
		return (w + 1) / 2, h
	case image.YCbCrSubsampleRatio420:
		return (w + 1) / 2, (h + 1) / 2
	case image.YCbCrSubsampleRatio440:
		return w, (h + 1) / 2
	}
	return 0, 0
}

// average makes a plane of sw×sh into one of dw×dh, each new value the average of the area it covers, the
// pixels at its edges by the part of them inside. step is how far apart the plane's values are in a row.
// Counted in parts of a pixel: an old one is dw parts wide and a new one sw, so nothing is rounded but the end.
func average(dst, src []uint8, step, dstStride, srcStride, dw, dh, sw, sh int) {
	// Across: for each new pixel, its first old one, its last, and how much of those two is in it.
	type span struct{ first, last, head, tail uint32 }
	spans := make([]span, dw)
	for x := range spans {
		from, to := x*sw, (x+1)*sw // in parts of 1/dw of an old pixel
		first, last := from/dw, (to-1)/dw
		s := span{first: uint32(first), last: uint32(last), head: uint32(min((first+1)*dw, to) - from), tail: uint32(to - last*dw)}
		if first == last {
			s.tail = 0
		}
		spans[x] = s
	}
	row := make([]uint64, dw)
	sum := make([]uint64, dw)
	area := uint64(sw) * uint64(sh)
	part := math.MaxUint64/area + 1
	read := -1
	across := func(y int) {
		if y == read {
			return
		}
		read = y
		line := src[y*srcStride:]
		full := uint32(dw)
		for x, s := range spans {
			v := uint32(line[int(s.first)*step]) * s.head
			if s.last > s.first {
				var mid uint32
				for i := int(s.first+1) * step; i < int(s.last)*step; i += step {
					mid += uint32(line[i])
				}
				v += mid*full + uint32(line[int(s.last)*step])*s.tail
			}
			row[x] = uint64(v)
		}
	}
	for y := range dh {
		from, to := y*sh, (y+1)*sh
		clear(sum)
		for at := from; at < to; {
			line := at / dh
			end := min((line+1)*dh, to)
			across(line)
			tall := uint64(end - at)
			for x, v := range row {
				sum[x] += v * tall
			}
			at = end
		}
		out := dst[y*dstStride:]
		for x, v := range sum {
			// v/area, without a division for each: exact, as v is below 2^36 and area below 2^28.
			q, _ := bits.Mul64(v+area/2, part)
			out[x*step] = uint8(q)
		}
	}
}
