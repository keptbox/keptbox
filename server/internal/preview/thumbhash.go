package preview

import (
	"image"
	"math"
)

// Thumbhash is a very small picture of a picture: about 25 bytes that give its colours and rough shape,
// to draw at once where the real one is still on its way. The format is Evan Wallace's ThumbHash (MIT),
// without the alpha channel: previews are JPEG. It takes the small image it is given, up to 100 pixels.
func Thumbhash(img image.Image) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	l, p, q := make([]float64, w*h), make([]float64, w*h), make([]float64, w*h)
	for y := range h {
		for x := range w {
			cr, cg, cb, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			r, g, bl := float64(cr)/65535, float64(cg)/65535, float64(cb)/65535
			i := x + y*w
			l[i], p[i], q[i] = (r+g+bl)/3, (r+g)/2-bl, r-g
		}
	}
	lx := max(1, int(math.Round(7*float64(w)/float64(max(w, h)))))
	ly := max(1, int(math.Round(7*float64(h)/float64(max(w, h)))))
	channel := func(c []float64, nx, ny int) (float64, []float64, float64) {
		var dc, scale float64
		var ac []float64
		fx := make([]float64, w)
		for cy := range ny {
			for cx := 0; cx*ny < nx*(ny-cy); cx++ {
				var f float64
				for x := range w {
					fx[x] = math.Cos(math.Pi / float64(w) * float64(cx) * (float64(x) + .5))
				}
				for y := range h {
					fy := math.Cos(math.Pi / float64(h) * float64(cy) * (float64(y) + .5))
					for x := range w {
						f += c[x+y*w] * fx[x] * fy
					}
				}
				f /= float64(w * h)
				if cx > 0 || cy > 0 {
					ac = append(ac, f)
					scale = math.Max(scale, math.Abs(f))
				} else {
					dc = f
				}
			}
		}
		if scale > 0 {
			for i := range ac {
				ac[i] = .5 + .5/scale*ac[i]
			}
		}
		return dc, ac, scale
	}
	lDC, lAC, lScale := channel(l, max(3, lx), max(3, ly))
	pDC, pAC, pScale := channel(p, 3, 3)
	qDC, qAC, qScale := channel(q, 3, 3)
	round := func(f float64) uint32 { return uint32(math.Round(f)) }
	landscape, shorter := uint32(0), lx
	if w > h {
		landscape, shorter = 1, ly
	}
	h24 := round(63*lDC) | round(31.5+31.5*pDC)<<6 | round(31.5+31.5*qDC)<<12 | round(31*lScale)<<18
	h16 := uint32(shorter) | round(63*pScale)<<3 | round(63*qScale)<<9 | landscape<<15
	hash := []byte{byte(h24), byte(h24 >> 8), byte(h24 >> 16), byte(h16), byte(h16 >> 8)}
	at := 0
	for _, ac := range [][]float64{lAC, pAC, qAC} {
		for _, f := range ac {
			if at%2 == 0 {
				hash = append(hash, 0)
			}
			hash[5+at/2] |= byte(round(15*f) << ((at & 1) * 4))
			at++
		}
	}
	return hash
}
