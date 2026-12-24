package preview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"sync"
	"testing"
	"time"
)

// The picture inside a song may be megabytes and is held whole: however many ask at once, a few are held.
func TestPicturesInsideFilesAreHeldAFewAtATime(t *testing.T) {
	s := newService(t)
	cover := encodePNG(solid(40, 40, color.White))
	var mu sync.Mutex
	held, most := 0, 0
	read := func() []byte {
		mu.Lock()
		held++
		most = max(most, held)
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		held--
		mu.Unlock()
		return cover
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if _, err := s.Inside(context.Background(), fmt.Sprintf("song%d-1", i), 256, read); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if most > insideAtOnce {
		t.Fatalf("%d were read at once, want at most %d", most, insideAtOnce)
	}
	if _, err := s.Inside(context.Background(), "none-1", 256, func() []byte { return nil }); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("a file without one: %v", err)
	}
	if _, err := s.Inside(context.Background(), "odd-1", 256, func() []byte { return bytes.Repeat([]byte("x"), 100) }); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("one that is no picture: %v", err)
	}
}

// Whoever went away while waiting is not read for.
func TestWaitingForAPictureInsideEndsWithWhoAsked(t *testing.T) {
	s := newService(t)
	for range insideAtOnce {
		s.inside <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.Inside(ctx, "song-1", 256, func() []byte { t.Error("read"); return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
