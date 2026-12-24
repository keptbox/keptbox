package preview

import (
	"bytes"
	"context"
)

// insideAtOnce is how many pictures out of files are in memory at the same time: each may be megabytes.
const insideAtOnce = 3

// Inside is Thumbnail for a picture that is inside another file, a song's cover; read takes it out, nil when
// there is none.
func (s *Service) Inside(ctx context.Context, key string, size int, read func() []byte) (string, error) {
	select {
	case s.inside <- struct{}{}:
		defer func() { <-s.inside }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if made, ok := s.Cached(key, size); ok { // for another who asked, while this one waited
		return made, nil
	}
	pic := read()
	if pic == nil {
		return "", ErrUnsupported
	}
	return s.Thumbnail(ctx, key, size, bytes.NewReader(pic))
}
