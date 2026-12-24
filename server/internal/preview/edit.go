package preview

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
)

// Editing a photo is turning it and cutting it, nothing more. What comes out is a new version of the file (ADR 0066).

// Crop is what stays of a picture, in parts of its width and height as it is shown after it was turned.
type Crop struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// maxEditBytes bounds the file, which is in memory while it is worked on.
const maxEditBytes = 128 << 20

// editMark is put into every JPEG that was only turned. Without it such a file would be exactly as long as the original
// on somebody's phone, and phones take a file of the same name and length for the same one.
const editMark = "KeptBox"

// Edit turns a picture by quarters, clockwise, and cuts it. A JPEG that is only turned keeps every pixel as it was, and
// what else is in the file. One that is cut is written anew, with what the camera wrote about it and its colour
// profile, but without a film or anything else behind the picture: they would show what was cut away.
func Edit(ctx context.Context, src io.ReadSeeker, turns int, crop *Crop) ([]byte, error) {
	turns = ((turns % 4) + 4) % 4
	if crop != nil && (crop.W >= 1 && crop.H >= 1) {
		crop = nil
	}
	if turns == 0 && crop == nil || crop != nil && !crop.valid() {
		return nil, ErrBadEdit
	}
	file, err := io.ReadAll(io.LimitReader(src, maxEditBytes+1))
	if err != nil {
		return nil, err
	}
	if len(file) > maxEditBytes {
		return nil, ErrTooLarge
	}
	isJPEG, isPNG := bytes.HasPrefix(file, []byte{0xff, 0xd8}), bytes.HasPrefix(file, []byte("\x89PNG\r\n\x1a\n"))
	// An animated PNG would come out as its first picture alone.
	if !isJPEG && !isPNG || isPNG && bytes.Contains(file[:min(len(file), 4096)], []byte("acTL")) {
		return nil, ErrNotEditable
	}
	if isJPEG && crop == nil {
		if out, ok := turnedJPEG(file, turns); ok {
			// Only if it is a picture at all.
			if _, _, err := image.DecodeConfig(bytes.NewReader(out)); err != nil {
				return nil, ErrUnsupported
			}
			return out, nil
		}
	}
	img, orientation, done, err := decodeUpright(ctx, bytes.NewReader(file))
	if err != nil {
		return nil, err
	}
	defer done()
	for range turns {
		orientation = quarter[orientation]
	}
	cut := cutOut(ctx, img, orientation, crop)
	if err := ctx.Err(); err != nil {
		return nil, err // whoever asked is gone, and a large picture takes seconds
	}
	var out bytes.Buffer
	if isPNG {
		if err := png.Encode(&out, cut); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	if err := jpeg.Encode(&out, cut, &jpeg.Options{Quality: 95}); err != nil {
		return nil, err
	}
	return withFacts(file, out.Bytes(), cut.Bounds().Size()), nil
}

func (c Crop) valid() bool {
	for _, v := range []float64{c.X, c.Y, c.W, c.H} {
		if math.IsNaN(v) || v < 0 || v > 1 {
			return false
		}
	}
	return c.W > 0 && c.H > 0 && c.X+c.W <= 1.0001 && c.Y+c.H <= 1.0001
}

// quarter is the EXIF orientation of a picture turned once more, clockwise.
var quarter = [9]int{1: 6, 6: 3, 3: 8, 8: 1, 2: 7, 7: 4, 4: 5, 5: 2}

// from is where the pixel at x, y of a picture turned as o asks lies in the picture itself, w by h.
func from(o, x, y, w, h int) (int, int) {
	switch o {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6:
		return y, h - 1 - x
	case 7:
		return w - 1 - y, h - 1 - x
	case 8:
		return w - 1 - y, x
	}
	return x, y
}

// cutOut is the part of img that stays, turned as o asks, with nothing larger than it in memory beside img.
func cutOut(ctx context.Context, img image.Image, o int, crop *Crop) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	part := image.Rect(0, 0, ow, oh)
	if crop != nil {
		at := func(v float64, of int) int { return int(math.Round(v * float64(of))) }
		part = image.Rect(at(crop.X, ow), at(crop.Y, oh), at(crop.X+crop.W, ow), at(crop.Y+crop.H, oh)).Intersect(part)
		if part.Dx() < 1 || part.Dy() < 1 { // never nothing: the pixel it began at
			x, y := min(at(crop.X, ow), ow-1), min(at(crop.Y, oh), oh-1)
			part = image.Rect(x, y, max(x+1, part.Max.X), max(y+1, part.Max.Y)).Intersect(image.Rect(0, 0, ow, oh))
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, part.Dx(), part.Dy()))
	quick, _ := img.(image.RGBA64Image)
	for y := range part.Dy() {
		if ctx.Err() != nil {
			return out
		}
		for x := range part.Dx() {
			sx, sy := from(o, part.Min.X+x, part.Min.Y+y, w, h)
			i := out.PixOffset(x, y)
			if quick != nil {
				c := quick.RGBA64At(b.Min.X+sx, b.Min.Y+sy)
				out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(c.R>>8), uint8(c.G>>8), uint8(c.B>>8), uint8(c.A>>8)
				continue
			}
			r, g, bl, a := img.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r>>8), uint8(g>>8), uint8(bl>>8), uint8(a>>8)
		}
	}
	return out
}

type segment struct {
	kind     byte
	from, to int // with its marker and its length
}

// segments are a JPEG's, up to its picture.
func segments(file []byte) (out []segment, ok bool) {
	at := 2
	for at+4 <= len(file) {
		if file[at] != 0xff {
			return out, false
		}
		kind := file[at+1]
		if kind == 0xff {
			at++
			continue
		}
		if kind == 0xda {
			return out, true
		}
		if kind == 0 || kind >= 0xd0 && kind <= 0xd9 {
			return out, false
		}
		to := at + 2 + int(binary.BigEndian.Uint16(file[at+2:]))
		if to < at+4 || to > len(file) {
			return out, false
		}
		out = append(out, segment{kind, at, to})
		at = to
	}
	return out, false
}

const exifName = "Exif\x00\x00"

func asSegment(kind byte, data []byte) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xff, kind}, uint16(len(data)+2)), data...)
}

// turnedJPEG changes only what the file says about which way is up. False where that cannot be said without writing
// what the camera wrote anew.
func turnedJPEG(file []byte, turns int) ([]byte, bool) {
	segs, ok := segments(file)
	if !ok {
		return nil, false
	}
	put, marked := 2, false // where a segment of ours goes: after the file's first words, before what counts its places
	var exif *segment
	for i, s := range segs {
		data := file[s.from+4 : s.to]
		if s.kind == 0xe0 && i == 0 {
			put = s.to
		}
		if s.kind == 0xe1 && exif == nil && bytes.HasPrefix(data, []byte(exifName)) {
			exif, put = &segs[i], s.to
		}
		marked = marked || s.kind == 0xfe && string(data) == editMark
	}
	var ours []byte
	orientation := 1
	var value []byte // where the orientation stands, in the copy
	out := make([]byte, 0, len(file)+64)
	out = append(out, file[:put]...)
	if exif != nil {
		t := tiffOf(out[exif.from+4+len(exifName) : exif.to])
		e := t.entry(t.first(), 0x0112)
		if e == nil || t.order.Uint16(e[2:]) != 3 || t.order.Uint32(e[4:]) != 1 {
			return nil, false
		}
		value = e[8:10]
		if v := int(t.order.Uint16(value)); v >= 1 && v <= 8 {
			orientation = v
		}
		for range turns {
			orientation = quarter[orientation]
		}
		t.order.PutUint16(value, uint16(orientation))
	} else {
		for range turns {
			orientation = quarter[orientation]
		}
		b := []byte(exifName + "MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00")
		ours = asSegment(0xe1, append(b, byte(orientation), 0, 0, 0, 0, 0, 0))
	}
	if !marked {
		ours = append(ours, asSegment(0xfe, []byte(editMark))...)
	}
	return append(append(out, ours...), file[put:]...), true
}

// withFacts puts the camera's words and the colours' profile of the old file into a new one.
func withFacts(old, made []byte, size image.Point) []byte {
	segs, _ := segments(old)
	out := append(make([]byte, 0, len(made)+1<<16), made[:2]...)
	exif := false
	for _, s := range segs {
		data := old[s.from+4 : s.to]
		switch {
		case s.kind == 0xe1 && !exif && bytes.HasPrefix(data, []byte(exifName)):
			copied := bytes.Clone(data)
			if upright(copied[len(exifName):], size) {
				out, exif = append(out, asSegment(0xe1, copied)...), true
			}
		case s.kind == 0xe2 && bytes.HasPrefix(data, []byte("ICC_PROFILE\x00")):
			out = append(out, old[s.from:s.to]...)
		}
	}
	return append(out, made[2:]...)
}

// upright makes EXIF true of a picture written anew: nothing to turn, its own size, and no small picture of the old one,
// which would still show what was cut away.
func upright(b []byte, size image.Point) bool {
	t := tiffOf(b)
	first := t.first()
	if first == 0 {
		return false
	}
	set := func(e []byte, v int) {
		if e == nil {
			return
		}
		if t.order.Uint16(e[2:]) == 3 {
			t.order.PutUint16(e[8:], uint16(v))
		} else {
			t.order.PutUint32(e[8:], uint32(v))
		}
	}
	set(t.entry(first, 0x0112), 1)
	if sub := t.entry(first, 0x8769); sub != nil {
		at := int(t.order.Uint32(sub[8:]))
		set(t.entry(at, 0xa002), size.X)
		set(t.entry(at, 0xa003), size.Y)
	}
	next := first + 2 + int(t.order.Uint16(b[first:]))*12
	if next+4 > len(b) {
		return true
	}
	if small := int(t.order.Uint32(b[next:])); small != 0 {
		at, long := t.entry(small, 0x0201), t.entry(small, 0x0202)
		if at != nil && long != nil {
			from, n := int(t.order.Uint32(at[8:])), int(t.order.Uint32(long[8:]))
			if from > 0 && n > 0 && from < len(b) && n <= len(b)-from {
				clear(b[from : from+n])
			}
		}
		t.order.PutUint32(b[next:], 0)
	}
	return true
}

type tiffBlock struct {
	b     []byte
	order binary.ByteOrder
}

func tiffOf(b []byte) tiffBlock {
	if len(b) >= 8 {
		switch string(b[:4]) {
		case "II\x2a\x00":
			return tiffBlock{b, binary.LittleEndian}
		case "MM\x00\x2a":
			return tiffBlock{b, binary.BigEndian}
		}
	}
	return tiffBlock{}
}

// first is where the first list begins, or 0.
func (t tiffBlock) first() int {
	if t.order == nil {
		return 0
	}
	at := int(t.order.Uint32(t.b[4:]))
	if at < 8 || at+2 > len(t.b) {
		return 0
	}
	return at
}

// entry is the twelve bytes of a tag in the list at, or nil.
func (t tiffBlock) entry(at int, tag uint16) []byte {
	if t.order == nil || at < 8 || at+2 > len(t.b) {
		return nil
	}
	for i := range int(t.order.Uint16(t.b[at:])) {
		e := at + 2 + i*12
		if e+12 > len(t.b) {
			return nil
		}
		if t.order.Uint16(t.b[e:]) == tag {
			return t.b[e : e+12]
		}
	}
	return nil
}
