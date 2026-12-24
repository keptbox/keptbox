package preview

import (
	"image"
	"image/color"
	"math"
	"math/bits"
	"math/rand/v2"
	"testing"
)

// scene is a made-up photo: soft light, and shapes with hard edges, the same for the same seed.
func scene(seed uint64, w, h int) *image.RGBA {
	r := rand.New(rand.NewPCG(seed, 7))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	a, b := r.Float64()*6, r.Float64()*6
	for y := range h {
		for x := range w {
			v := uint8(120 + 60*math.Sin(a+3*float64(x)/float64(w)) + 50*math.Cos(b+4*float64(y)/float64(h)))
			img.SetRGBA(x, y, color.RGBA{v, v / 2, 255 - v, 255})
		}
	}
	for range 25 {
		x0, y0 := r.IntN(w), r.IntN(h)
		c := color.RGBA{uint8(r.IntN(256)), uint8(r.IntN(256)), uint8(r.IntN(256)), 255}
		for y := y0; y < min(h, y0+h/8); y++ {
			for x := x0; x < min(w, x0+w/9); x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	return img
}

// changed is the photo with every point moved and made lighter, as the next picture of a series is.
func changed(m *image.RGBA, dx, light int) *image.RGBA {
	b := m.Bounds()
	out := image.NewRGBA(b)
	for y := range b.Dy() {
		for x := range b.Dx() {
			c := m.RGBAAt(min(b.Dx()-1, x+dx), y)
			up := func(v uint8) uint8 { return uint8(min(255, int(v)+light)) }
			out.SetRGBA(x, y, color.RGBA{up(c.R), up(c.G), up(c.B), 255})
		}
	}
	return out
}

// smeared is the photo out of focus: each point the mean of those up to r away, three times over.
func smeared(m *image.RGBA, r int) *image.RGBA {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	for range 3 {
		for _, across := range []bool{true, false} {
			out := image.NewRGBA(b)
			for y := range h {
				for x := range w {
					var s [3]int
					for d := -r; d <= r; d++ {
						c := m.RGBAAt(min(w-1, max(0, x+d)), y)
						if !across {
							c = m.RGBAAt(x, min(h-1, max(0, y+d)))
						}
						s[0], s[1], s[2] = s[0]+int(c.R), s[1]+int(c.G), s[2]+int(c.B)
					}
					n := 2*r + 1
					out.SetRGBA(x, y, color.RGBA{uint8(s[0] / n), uint8(s[1] / n), uint8(s[2] / n), 255})
				}
			}
			m = out
		}
	}
	return m
}

func apart(a, b Look) int { return bits.OnesCount64(a.Hash ^ b.Hash) }

func TestLookKnowsThePicturesOfASeries(t *testing.T) {
	for seed := range uint64(20) {
		one := scene(seed, 640, 480)
		a := LookAt(one)
		if got := apart(a, LookAt(changed(one, 6, 12))); got > SameLook {
			t.Errorf("scene %d: the next of the series is %d apart", seed, got)
		}
		if got := apart(a, LookAt(scaled(one, 320))); got > SameLook {
			t.Errorf("scene %d: a smaller copy is %d apart", seed, got)
		}
		if got := apart(a, LookAt(scene(seed+100, 640, 480))); got <= SameLook {
			t.Errorf("scene %d: another photo is only %d apart", seed, got)
		}
	}
}

func TestLookKnowsABlurredPicture(t *testing.T) {
	for seed := range uint64(3) {
		one := scene(seed, 1200, 900)
		if s := LookAt(one).Sharp; s < BlurredBelow {
			t.Errorf("scene %d is sharp, and got %d", seed, s)
		}
		if s := LookAt(smeared(one, 7)).Sharp; s >= BlurredBelow || s < 0 {
			t.Errorf("scene %d is blurred, and got %d", seed, s)
		}
		// A sharp face before a soft background is a good photo.
		part := smeared(one, 7)
		for y := 300; y < 600; y++ {
			for x := 400; x < 800; x++ {
				part.SetRGBA(x, y, one.RGBAAt(x, y))
			}
		}
		if s := LookAt(part).Sharp; s < BlurredBelow {
			t.Errorf("scene %d is sharp in its middle, and got %d", seed, s)
		}
	}
}

// A clear sky, a wall, a black picture: nothing in it says whether it is sharp, so nobody is told it is not.
func TestLookSaysNothingOfAnEmptyPicture(t *testing.T) {
	flat := image.NewRGBA(image.Rect(0, 0, 800, 600))
	sky := image.NewRGBA(flat.Bounds())
	for y := range 600 {
		for x := range 800 {
			flat.SetRGBA(x, y, color.RGBA{30, 30, 30, 255})
			sky.SetRGBA(x, y, color.RGBA{uint8(90 + y/20), uint8(140 + y/20), 230, 255})
		}
	}
	for name, img := range map[string]image.Image{"flat": flat, "sky": sky, "tiny": image.NewRGBA(image.Rect(0, 0, 3, 2))} {
		if s := LookAt(img).Sharp; s != Unsaid {
			t.Errorf("%s: %d", name, s)
		}
	}
}

func TestLookOfOddSizes(t *testing.T) {
	for _, s := range [][2]int{{1, 1}, {1, 4000}, {4000, 1}, {17, 9}, {0, 0}} {
		LookAt(image.NewRGBA(image.Rect(0, 0, s[0], s[1])))
	}
	LookAt(image.NewYCbCr(image.Rect(5, 5, 90, 71), image.YCbCrSubsampleRatio420).SubImage(image.Rect(11, 13, 60, 44)))
}
