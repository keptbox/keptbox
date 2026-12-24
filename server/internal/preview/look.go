package preview

import (
	"image"
	"image/jpeg"
	"math"
	"os"
	"slices"
)

// Look is what a photo says about itself for cleaning up (ADR 0068): whether another is nearly the same, and
// whether it is blurred. Both from its prepared preview, by plain arithmetic: no model, and nothing leaves the
// server.
type Look struct {
	Hash  uint64 // its rough light and dark: close for photos that look alike
	Sharp int    // 0 (nothing in it is sharp) to 1000; Unsaid where nothing in it could tell
}

const (
	// Unsaid is the sharpness of a picture with nothing in it that has an edge.
	Unsaid = -1
	// SameLook is how many of the 64 bits of Hash may differ between two photos of one series.
	SameLook = 10
	// BlurredBelow is the sharpness below which a photo is offered as a blurred one.
	BlurredBelow = 450
)

// lookSize is the longer side a photo is looked at in: big enough to see a shaken hand, small enough that the
// grain of a dark photo is gone and does not pass for sharpness.
const lookSize = 1024

// LookAt looks at a picture that stands upright.
func LookAt(img image.Image) Look {
	b := img.Bounds()
	if b.Dx() < 1 || b.Dy() < 1 {
		return Look{Sharp: Unsaid}
	}
	if max(b.Dx(), b.Dy()) > lookSize {
		img = scaled(img, lookSize)
	}
	g := greyOf(img)
	return Look{Hash: g.hash(), Sharp: g.sharp()}
}

// grey is a picture's light alone, 0 to 255.
type grey struct {
	w, h int
	v    []float32
}

func greyOf(img image.Image) grey {
	b := img.Bounds()
	g := grey{b.Dx(), b.Dy(), make([]float32, b.Dx()*b.Dy())}
	switch m := img.(type) {
	case *image.RGBA:
		for y := range g.h {
			row := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			for x := range g.w {
				g.v[y*g.w+x] = .299*float32(row[x*4]) + .587*float32(row[x*4+1]) + .114*float32(row[x*4+2])
			}
		}
	default:
		for y := range g.h {
			for x := range g.w {
				cr, cg, cb, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				g.v[y*g.w+x] = (.299*float32(cr) + .587*float32(cg) + .114*float32(cb)) / 257
			}
		}
	}
	return g
}

// hash is a difference hash: the picture as 9 by 8 fields, and for each whether the next one is lighter.
func (g grey) hash() uint64 {
	var fields [8][9]float32
	for y := range 8 {
		for x := range 9 {
			x0, y0 := x*g.w/9, y*g.h/8
			x1, y1 := max(x0+1, (x+1)*g.w/9), max(y0+1, (y+1)*g.h/8)
			var sum float32
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					sum += g.v[yy*g.w+xx]
				}
			}
			fields[y][x] = sum / float32((x1-x0)*(y1-y0))
		}
	}
	var out uint64
	for y := range 8 {
		for x := range 8 {
			out <<= 1
			if fields[y][x+1] > fields[y][x] {
				out |= 1
			}
		}
	}
	return out
}

// sharp blurs the picture once more and asks how much of its edges that took: much from a sharp one, little from
// one that was blurred already (after Crété-Roffet and others, 2007). So a dim photo is not taken for a blurred
// one. It is asked field by field, and the sharpest fields answer: what is in focus counts, not the background.
func (g grey) sharp() int {
	const side = 64 // of a field
	if g.w < side/2 || g.h < side/2 {
		return Unsaid
	}
	var fields []float64
	for y := 0; y+side/2 <= g.h; y += side {
		for x := 0; x+side/2 <= g.w; x += side {
			f := image.Rect(x, y, min(g.w, x+side), min(g.h, y+side))
			across, okA := g.lost(f, 1, 0)
			down, okD := g.lost(f, 0, 1)
			switch {
			case okA && okD:
				fields = append(fields, min(across, down)) // a hand shakes in one direction
			case okA:
				fields = append(fields, across)
			case okD:
				fields = append(fields, down)
			}
		}
	}
	if len(fields) < 3 {
		return Unsaid
	}
	slices.Sort(fields)
	return int(math.Round(1000 * fields[len(fields)-1-len(fields)/12]))
}

// lost is how much of the steps from one point to the next, in one direction, a further blur takes away: 0 to 1.
// Not ok where there are no steps worth the name.
func (g grey) lost(f image.Rectangle, dx, dy int) (float64, bool) {
	const reach = 4 // the further blur: nine points in a row
	at := func(x, y int) float32 {
		return g.v[min(g.h-1, max(0, y))*g.w+min(g.w-1, max(0, x))]
	}
	var steps, taken float64
	big := 0
	for y := f.Min.Y; y < f.Max.Y; y++ {
		for x := f.Min.X; x < f.Max.X; x++ {
			step := math.Abs(float64(at(x, y) - at(x-dx, y-dy)))
			// The means of nine around two neighbours differ by the two at the ends.
			after := math.Abs(float64(at(x+reach*dx, y+reach*dy)-at(x-(reach+1)*dx, y-(reach+1)*dy))) / (2*reach + 1)
			steps += step
			taken += max(0, step-after)
			if step >= 6 {
				big++
			}
		}
	}
	if points := f.Dx() * f.Dy(); steps < 1.2*float64(points) && big*100 < points {
		return 0, false
	}
	return taken / steps, true
}

// Look looks at the prepared preview of key; ok is false when there is none.
func (s *Service) Look(key string) (look Look, ok bool) {
	path, ok := s.PreparedPath(key)
	if !ok {
		if path = s.cachePath(key, GridSize); !isFile(path) {
			return Look{}, false
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return Look{}, false
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		return Look{}, false
	}
	return LookAt(img), true
}
