package preview

import (
	"image"
	"image/jpeg"
	"os"
)

// What the faces need of the previews (ADR 0039): the prepared picture to read, and a face cut out of it.

// PreparedPath answers the 2048 preview of key, when it is made: what the faces helper reads, upright and
// of a known size whatever the original was.
func (s *Service) PreparedPath(key string) (string, bool) {
	p := s.cachePath(key, 2048)
	return p, isFile(p)
}

// FaceCrop answers a square picture of a face, with room around it, from the prepared preview of key. box
// is the face's place, each 0 to 1 of the picture.
func (s *Service) FaceCrop(key string, box [4]float64, size int) ([]byte, error) {
	if !ValidSize(size) {
		return nil, ErrUnsupported
	}
	path, ok := s.PreparedPath(key)
	if !ok {
		if path = s.cachePath(key, GridSize); !isFile(path) {
			return nil, ErrUnsupported
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		return nil, ErrUnsupported
	}
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	cx, cy := (box[0]+box[2]/2)*w, (box[1]+box[3]/2)*h
	side := max(box[2]*w, box[3]*h) * 1.6
	r := image.Rect(int(cx-side/2), int(cy-side/2), int(cx+side/2), int(cy+side/2)).Intersect(b)
	if r.Empty() {
		return nil, ErrUnsupported
	}
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil, ErrUnsupported
	}
	return encoded(scaled(sub.SubImage(r), size), size)
}
