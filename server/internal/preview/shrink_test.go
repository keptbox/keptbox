package preview

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"testing"

	xdraw "golang.org/x/image/draw"
)

func waves(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			s := math.Sin(float64(x)/23) * math.Cos(float64(y)/31)
			m.SetRGBA(x, y, color.RGBA{uint8(128 + 100*s), uint8(255 * x / w), uint8(255 * y / h), 255})
		}
	}
	return m
}

// farthest is the greatest difference of a channel, and the mean one.
func farthest(a, b *image.RGBA) (most int, mean float64) {
	for i := range a.Pix {
		d := int(a.Pix[i]) - int(b.Pix[i])
		d = max(d, -d)
		most = max(most, d)
		mean += float64(d)
	}
	return most, mean / float64(len(a.Pix))
}

// The quick way gives the picture the general one does, for every kind of JPEG and for what screens make.
func TestShrinkIsTheSamePicture(t *testing.T) {
	src := waves(1203, 901)
	kinds := map[string]image.Image{"RGBA": src}
	n := image.NewNRGBA(src.Rect)
	draw.Draw(n, n.Rect, src, image.Point{}, draw.Src)
	kinds["NRGBA"] = n
	var b bytes.Buffer
	jpeg.Encode(&b, src, &jpeg.Options{Quality: 95})
	photo, err := jpeg.Decode(&b)
	if err != nil {
		t.Fatal(err)
	}
	kinds["a photo, 4:2:0"] = photo
	for name, ratio := range map[string]image.YCbCrSubsampleRatio{"4:4:4": image.YCbCrSubsampleRatio444, "4:2:2": image.YCbCrSubsampleRatio422, "4:4:0": image.YCbCrSubsampleRatio440, "4:2:0": image.YCbCrSubsampleRatio420} {
		m := image.NewYCbCr(src.Rect, ratio)
		for y := range src.Rect.Dy() {
			for x := range src.Rect.Dx() {
				c := src.RGBAAt(x, y)
				yy, cb, cr := color.RGBToYCbCr(c.R, c.G, c.B)
				m.Y[m.YOffset(x, y)], m.Cb[m.COffset(x, y)], m.Cr[m.COffset(x, y)] = yy, cb, cr
			}
		}
		kinds[name] = m
	}
	for name, img := range kinds {
		for _, size := range [][2]int{{600, 450}, {301, 225}, {77, 58}, {1, 1}, {900, 600}} {
			got := shrink(img, size[0], size[1])
			if got == nil {
				t.Fatalf("%s to %v: not done", name, size)
			}
			want := image.NewRGBA(got.Rect)
			xdraw.CatmullRom.Scale(want, want.Rect, img, img.Bounds(), xdraw.Src, nil)
			if most, mean := farthest(got, want); mean > 2 || most > 24 {
				t.Errorf("%s to %v: off by %d at most, %.2f on average", name, size, most, mean)
			}
		}
	}
}

// A plain colour stays that colour to the last pixel, whatever the sizes.
func TestShrinkKeepsAColour(t *testing.T) {
	for _, s := range [][4]int{{4000, 3000, 2048, 1536}, {3001, 17, 100, 1}, {17, 3001, 1, 100}, {641, 479, 64, 47}, {12000, 9000, 768, 576}} {
		for _, v := range []uint8{0, 1, 127, 254, 255} {
			if s[0]*s[1] > 1<<20 && v != 255 {
				continue // the big ones once: the largest sums
			}
			m := image.NewYCbCr(image.Rect(0, 0, s[0], s[1]), image.YCbCrSubsampleRatio420)
			for i := range m.Y {
				m.Y[i] = v
			}
			for i := range m.Cb {
				m.Cb[i], m.Cr[i] = 128, 128
			}
			for i, p := range shrink(m, s[2], s[3]).Pix {
				if want := v; i%4 == 3 && p != 255 || i%4 != 3 && p != want {
					t.Fatalf("%v of %d: %d at %d", s, v, p, i)
				}
			}
		}
	}
}

// What is clear is white, and does not colour its edges.
func TestShrinkOverWhite(t *testing.T) {
	m := image.NewNRGBA(image.Rect(0, 0, 400, 400))
	for y := range 400 {
		for x := range 400 {
			c := color.NRGBA{255, 0, 0, 0} // clear, with red under it
			if x >= 200 {
				c = color.NRGBA{0, 0, 255, 255}
			}
			m.SetNRGBA(x, y, c)
		}
	}
	got := shrink(m, 101, 101)
	if c := got.RGBAAt(10, 50); c != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("clear: %v", c)
	}
	if c := got.RGBAAt(90, 50); c != (color.RGBA{0, 0, 255, 255}) {
		t.Errorf("blue: %v", c)
	}
	if c := got.RGBAAt(50, 50); c.R != c.G || c.B != 255 {
		t.Errorf("the edge took the red under what is clear: %v", c)
	}
}

// What it does not do, it leaves to the general way.
func TestShrinkLeavesTheRest(t *testing.T) {
	src := waves(100, 80)
	for name, img := range map[string]image.Image{
		"a part of a picture": src.SubImage(image.Rect(10, 10, 90, 70)),
		"grey":                image.NewGray(src.Rect),
		"4:1:1":               image.NewYCbCr(src.Rect, image.YCbCrSubsampleRatio411),
		"planes cut short":    &image.YCbCr{Y: make([]byte, 10), Cb: make([]byte, 10), Cr: make([]byte, 10), YStride: 100, CStride: 50, Rect: src.Rect, SubsampleRatio: image.YCbCrSubsampleRatio420},
	} {
		if shrink(img, 20, 16) != nil {
			t.Errorf("%s was done", name)
		}
	}
	if shrink(src, 99, 79) != nil || shrink(src, 200, 160) != nil {
		t.Error("barely smaller, or bigger, was done")
	}
}
