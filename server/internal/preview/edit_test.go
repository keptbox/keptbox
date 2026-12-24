package preview

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"testing"
)

// marked is a picture whose every eight pixels say where they are, so that turning and cutting can be checked.
func marked(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x / 8 * 32), uint8(y / 8 * 32), 128, 255})
		}
	}
	return img
}

// exifBlock is a camera's: an orientation, its own size in a list below, and a small picture behind.
func exifBlock(orientation int, small []byte) []byte {
	be := binary.BigEndian
	b := []byte("MM\x00\x2a\x00\x00\x00\x08")
	entry := func(tag, kind uint16, n, v uint32) {
		b = be.AppendUint32(be.AppendUint16(be.AppendUint16(b, tag), kind), n)
		if kind == 3 {
			v <<= 16
		}
		b = be.AppendUint32(b, v)
	}
	b = be.AppendUint16(b, 2)
	entry(0x0112, 3, 1, uint32(orientation))
	entry(0x8769, 4, 1, 38)
	b = be.AppendUint32(b, 68) // the small picture's list
	b = be.AppendUint16(b, 2)  // at 38
	entry(0xa002, 4, 1, 64)
	entry(0xa003, 3, 1, 32)
	b = be.AppendUint32(b, 0)
	b = be.AppendUint16(b, 2) // at 68
	entry(0x0201, 4, 1, 98)
	entry(0x0202, 4, 1, uint32(len(small)))
	b = be.AppendUint32(b, 0)
	return append(b, small...)
}

const smallPicture = "THE-WHOLE-OF-IT-SMALL"

func photo(t *testing.T, img image.Image, orientation int, behind string) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 98}); err != nil {
		t.Fatal(err)
	}
	out := append([]byte{0xff, 0xd8}, asSegment(0xe1, append([]byte(exifName), exifBlock(orientation, []byte(smallPicture))...))...)
	out = append(out, asSegment(0xe1, []byte("http://ns.adobe.com/xap/1.0/\x00<x/>"))...)
	out = append(out, asSegment(0xe2, []byte("ICC_PROFILE\x00\x01\x01profile"))...)
	return append(append(out, b.Bytes()[2:]...), behind...)
}

// shown is how anyone sees a file: decoded, and turned as it asks.
func shown(t *testing.T, file []byte) *image.RGBA {
	t.Helper()
	img, o, done, err := decodeUpright(context.Background(), bytes.NewReader(file))
	defer done()
	if err != nil {
		t.Fatal(err)
	}
	return cutOut(context.Background(), img, o, nil)
}

func same(t *testing.T, what string, got, want *image.RGBA) {
	t.Helper()
	if got.Bounds() != want.Bounds() {
		t.Fatalf("%s: %v, want %v", what, got.Bounds(), want.Bounds())
	}
	for i := range got.Pix {
		if d := int(got.Pix[i]) - int(want.Pix[i]); d > 24 || d < -24 {
			t.Fatalf("%s: pixel %d is %d, want %d", what, i/4, got.Pix[i], want.Pix[i])
		}
	}
}

func edit(file []byte, turns int, crop *Crop) ([]byte, error) {
	return Edit(context.Background(), bytes.NewReader(file), turns, crop)
}

func TestATurnedJPEGKeepsEveryPixel(t *testing.T) {
	for o := 1; o <= 8; o++ {
		file := photo(t, marked(64, 32), o, "and a film behind it")
		before := shown(t, file)
		for turns := 1; turns <= 3; turns++ {
			out, err := edit(file, turns, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := before
			for range turns {
				want = orient(want, 6)
			}
			same(t, "turned", shown(t, out), want)
			at := bytes.Index(file, []byte("ICC_PROFILE"))
			if !bytes.HasSuffix(out, file[at:]) {
				t.Fatalf("orientation %d, %d turns: the picture was written anew", o, turns)
			}
			if len(out) == len(file) {
				t.Fatal("as long as the original: a phone would take one for the other")
			}
		}
	}
	// One no camera wrote anything about, and one that says it is JFIF first.
	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, marked(64, 32), nil); err != nil {
		t.Fatal(err)
	}
	jfif := append(append([]byte{0xff, 0xd8}, asSegment(0xe0, []byte("JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00"))...), plain.Bytes()[2:]...)
	for name, file := range map[string][]byte{"plain": plain.Bytes(), "jfif": jfif} {
		out, err := edit(file, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		same(t, name, shown(t, out), orient(shown(t, file), 6))
		again, err := edit(out, 3, nil)
		if err != nil {
			t.Fatal(err)
		}
		same(t, name+", back", shown(t, again), shown(t, file))
	}
}

func TestACroppedPictureHoldsNothingOfWhatWasCutAway(t *testing.T) {
	for o := 1; o <= 8; o++ {
		file := photo(t, marked(128, 64), o, "FILM")
		turned := orient(shown(t, file), 6)
		w, h := turned.Bounds().Dx(), turned.Bounds().Dy()
		out, err := edit(file, 1, &Crop{.25, .5, .5, .25})
		if err != nil {
			t.Fatal(err)
		}
		want := image.NewRGBA(image.Rect(0, 0, w/2, h/4))
		for y := range h / 4 {
			for x := range w / 2 {
				want.Set(x, y, turned.At(w/4+x, h/2+y))
			}
		}
		same(t, "cut", shown(t, out), want)
		for _, left := range []string{smallPicture, "FILM", "ns.adobe.com"} {
			if bytes.Contains(out, []byte(left)) {
				t.Errorf("%q is still in it", left)
			}
		}
		if !bytes.Contains(out, []byte("ICC_PROFILE\x00\x01\x01profile")) {
			t.Error("its colours lost their profile")
		}
		segs, _ := segments(out)
		x := tiffOf(out[segs[0].from+4+len(exifName) : segs[0].to])
		wide, high := x.entry(38, 0xa002), x.entry(38, 0xa003)
		if int(x.order.Uint32(wide[8:])) != w/2 || int(x.order.Uint16(high[8:])) != h/4 {
			t.Errorf("it says it is %d by %d", x.order.Uint32(wide[8:]), x.order.Uint16(high[8:]))
		}
	}
}

func TestAPNGStaysAPNGAndSeeThrough(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for x := range 40 {
		for y := range 20 {
			img.Set(x, y, color.NRGBA{200, 100, 50, uint8(x * 6)})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	out, err := edit(b.Bytes(), 1, &Crop{0, .5, 1, .5})
	if err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(bytes.NewReader(out))
	if err != nil || got.Bounds().Dx() != 20 || got.Bounds().Dy() != 20 {
		t.Fatalf("%v %v", got.Bounds(), err)
	}
	if _, _, _, a := got.At(3, 5).RGBA(); a>>8 != 25*6 {
		t.Errorf("seen through: %d", a>>8)
	}
}

func TestWhatCannotBeEditedIsSaid(t *testing.T) {
	good := photo(t, marked(64, 32), 1, "")
	nan := math.NaN()
	for name, c := range map[string]*Crop{"nothing": nil, "all": {0, 0, 1, 1}, "outside": {.5, 0, .6, 1}, "before": {-.1, 0, .5, 1}, "no width": {0, 0, 0, 1}, "no number": {nan, 0, .5, .5}, "endless": {0, 0, math.Inf(1), .5}} {
		if _, err := edit(good, 0, c); !errors.Is(err, ErrBadEdit) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, file := range map[string][]byte{"gif": []byte("GIF89a......"), "empty": nil, "text": []byte("hello")} {
		if _, err := edit(file, 1, nil); !errors.Is(err, ErrNotEditable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := edit([]byte{0xff, 0xd8, 0xff, 0xd9}, 1, nil); err == nil {
		t.Error("two marks and no picture were turned")
	}
	// The smallest part there is, at the very corner.
	if out, err := edit(good, 0, &Crop{.9999, .9999, .0001, .0001}); err != nil {
		t.Error(err)
	} else if b := shown(t, out).Bounds(); b.Dx() != 1 || b.Dy() != 1 {
		t.Errorf("%v", b)
	}
	px := pixelLimit
	defer func(big func() bool) { pixelLimit, bigAllowed = px, big }(bigAllowed)
	pixelLimit, bigAllowed = 1000, func() bool { return false }
	if _, err := edit(good, 0, &Crop{0, 0, .5, .5}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over the limit: %v", err)
	}
}

func FuzzEdit(f *testing.F) {
	px, big := pixelLimit, bigPixelLimit
	f.Cleanup(func() { pixelLimit, bigPixelLimit = px, big })
	pixelLimit, bigPixelLimit = 1<<20, 1<<20 // what is wrong, not what is slow
	var b bytes.Buffer
	_ = jpeg.Encode(&b, marked(16, 8), nil)
	f.Add(append(append([]byte{0xff, 0xd8}, asSegment(0xe1, append([]byte(exifName), exifBlock(6, []byte("s"))...))...), b.Bytes()[2:]...), 1, .1, .5)
	f.Add(b.Bytes(), 0, .0, .3)
	f.Fuzz(func(t *testing.T, file []byte, turns int, at, wide float64) {
		for _, c := range []*Crop{nil, {at, at, wide, wide}} {
			out, err := edit(file, turns%100, c)
			if err == nil && len(out) == 0 {
				t.Fatal("nothing, and no word of it")
			}
		}
	})
}

// asksWhile is a context that is asked, at every row that is cut, whether the one place for a big photo is still held.
type asksWhile struct {
	context.Context
	ask func()
}

func (c asksWhile) Err() error {
	c.ask()
	return c.Context.Err()
}

// A big photo stays in memory while a part is cut out of it and written, so its place is kept until then: two
// edits at once must not hold two of them.
func TestABigPhotoKeepsItsPlaceUntilTheEditIsMade(t *testing.T) {
	was := [...]int64{pixelLimit, byteLimit, bigPixelLimit, bigByteLimit}
	allowed := bigAllowed
	t.Cleanup(func() {
		pixelLimit, byteLimit, bigPixelLimit, bigByteLimit = was[0], was[1], was[2], was[3]
		bigAllowed, whileBig = allowed, nil
	})
	pixelLimit, byteLimit, bigPixelLimit, bigByteLimit = 100, 400, 10_000, 40_000
	bigAllowed = func() bool { return true }
	decoding, rows, free := false, 0, 0
	whileBig = func() { decoding = true }
	ctx := asksWhile{context.Background(), func() {
		if decoding {
			rows++
			if len(bigLane) == 0 {
				free++
			}
		}
	}}
	var big bytes.Buffer
	if err := jpeg.Encode(&big, solid(60, 60, color.RGBA{200, 100, 50, 255}), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Edit(ctx, bytes.NewReader(big.Bytes()), 0, &Crop{X: 0, Y: 0, W: 0.5, H: 0.5}); err != nil {
		t.Fatal(err)
	}
	if rows < 30 || free != 0 {
		t.Fatalf("the place was free at %d of %d looks", free, rows)
	}
	if len(bigLane) != 0 {
		t.Fatal("the place was not given back")
	}
}
