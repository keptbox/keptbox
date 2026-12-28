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
			if facts := factsOf(data[len(exifName):], size); facts != nil {
				out, exif = append(out, asSegment(0xe1, append([]byte(exifName), facts...))...), true
			}
		case s.kind == 0xe2 && bytes.HasPrefix(data, []byte("ICC_PROFILE\x00")):
			out = append(out, old[s.from:s.to]...)
		}
	}
	return append(out, made[2:]...)
}

// What of a camera's words goes along into a picture that was cut: these, and nothing else. A camera keeps small pictures of the whole
// in places of its own, such as its maker's notes, whose form nobody else knows, and each would still show what was cut away.
var (
	factsTop = []uint16{0x010e, 0x010f, 0x0110, 0x0112, 0x011a, 0x011b, 0x0128, 0x0131, 0x0132, 0x013b, 0x0213, 0x8298}
	factsSub = []uint16{0x829a, 0x829d, 0x8822, 0x8827, 0x8830, 0x8831, 0x8832, 0x9000, 0x9003, 0x9004, 0x9010, 0x9011, 0x9012, 0x9201, 0x9202, 0x9203,
		0x9204, 0x9205, 0x9206, 0x9207, 0x9208, 0x9209, 0x920a, 0x9290, 0x9291, 0x9292, 0xa000, 0xa001, 0xa002, 0xa003, 0xa20e, 0xa20f, 0xa210, 0xa217,
		0xa300, 0xa301, 0xa401, 0xa402, 0xa403, 0xa404, 0xa405, 0xa406, 0xa407, 0xa408, 0xa409, 0xa40a, 0xa40c, 0xa430, 0xa431, 0xa432, 0xa433, 0xa434, 0xa435}
	factsPlace = []uint16{0, 1, 2, 3, 4, 5, 6, 7, 11, 12, 13, 14, 15, 16, 17, 18, 29, 31}
)

const (
	subAt   = 0x8769 // where the list of how it was taken is
	placeAt = 0x8825 // and that of where
	// mostOfAFact is more than any of them is long. Longer is something else under its name.
	mostOfAFact = 1 << 10
)

// kindSize is how long one of each kind of value is, by its number in TIFF.
var kindSize = [13]int{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8}

type fact struct {
	tag, kind uint16
	n         uint32
	data      []byte
}

// facts are those of the wanted tags in the list at.
func (t tiffBlock) facts(at int, wanted []uint16) (out []fact) {
	for _, tag := range wanted { // in order, as a list has to be
		e := t.entry(at, tag)
		if e == nil {
			continue
		}
		f := fact{tag: tag, kind: t.order.Uint16(e[2:]), n: t.order.Uint32(e[4:])}
		if f.kind == 0 || int(f.kind) >= len(kindSize) || f.n == 0 || f.n > mostOfAFact || int(f.n)*kindSize[f.kind] > mostOfAFact {
			continue
		}
		long := int(f.n) * kindSize[f.kind]
		if from := int(t.order.Uint32(e[8:])); long <= 4 {
			f.data = e[8 : 8+long]
		} else if from >= 8 && from <= len(t.b)-long {
			f.data = t.b[from : from+long]
		} else {
			continue
		}
		out = append(out, f)
	}
	return out
}

// factsOf is the camera's words written anew for a picture that is upright and of this size, or nil without any.
func factsOf(b []byte, size image.Point) []byte {
	t := tiffOf(b)
	first := t.first()
	if first == 0 {
		return nil
	}
	below := func(tag, kind uint16, wanted []uint16) []fact {
		if e := t.entry(first, tag); e != nil && t.order.Uint16(e[2:]) == kind {
			return t.facts(int(t.order.Uint32(e[8:])), wanted)
		}
		return nil
	}
	top, sub, place := t.facts(first, factsTop), below(subAt, 4, factsSub), below(placeAt, 4, factsPlace)
	set := func(list []fact, tag uint16, v int) {
		for i := range list {
			if f := &list[i]; f.tag == tag && f.n == 1 && (f.kind == 3 || f.kind == 4) {
				f.data = make([]byte, kindSize[f.kind])
				if f.kind == 3 {
					t.order.PutUint16(f.data, uint16(v))
				} else {
					t.order.PutUint32(f.data, uint32(v))
				}
			}
		}
	}
	set(top, 0x0112, 1)
	set(sub, 0xa002, size.X)
	set(sub, 0xa003, size.Y)
	out := append(make([]byte, 0, 4<<10), b[:4]...)
	out = append(out, 0, 0, 0, 8)
	t.order.PutUint32(out[4:], 8)
	// A list, then what is too long to stand in it. Pointers are filled in once it is known where they lead.
	write := func(list []fact) (at int) {
		at = len(out)
		out = append(out, make([]byte, 2+12*len(list)+4)...)
		t.order.PutUint16(out[at:], uint16(len(list)))
		for i, f := range list {
			e := at + 2 + 12*i
			t.order.PutUint16(out[e:], f.tag)
			t.order.PutUint16(out[e+2:], f.kind)
			t.order.PutUint32(out[e+4:], f.n)
			if len(f.data) <= 4 {
				copy(out[e+8:], f.data)
				continue
			}
			if len(out)%2 == 1 {
				out = append(out, 0)
			}
			t.order.PutUint32(out[e+8:], uint32(len(out)))
			out = append(out, f.data...)
		}
		if len(out)%2 == 1 {
			out = append(out, 0)
		}
		return at
	}
	for _, more := range []struct {
		tag  uint16
		list []fact
	}{{subAt, sub}, {placeAt, place}} {
		if len(more.list) > 0 {
			top = append(top, fact{more.tag, 4, 1, make([]byte, 4)})
		}
	}
	if len(top) == 0 {
		return nil
	}
	at := write(top)
	for _, more := range []struct {
		tag  uint16
		list []fact
	}{{subAt, sub}, {placeAt, place}} {
		if len(more.list) > 0 {
			to := write(more.list)
			t.order.PutUint32(tiffBlock{out, t.order}.entry(at, more.tag)[8:], uint32(to))
		}
	}
	return out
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
