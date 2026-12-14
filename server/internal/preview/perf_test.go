package preview

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"runtime"
	"testing"
	"time"
)

// Opt-in: KEPT_PERF=1 go test -run ThumbnailPerformance -v ./internal/preview/
func TestThumbnailPerformance(t *testing.T) {
	if os.Getenv("KEPT_PERF") == "" {
		t.Skip("set KEPT_PERF=1 to run")
	}
	img := image.NewRGBA(image.Rect(0, 0, 4000, 3000)) // 12 MP, like a phone photo
	for y := 0; y < 3000; y++ {
		for x := 0; x < 4000; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), uint8(x ^ y), 255})
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	f := tmpFile(t, "big.jpg", b.Bytes())
	s := newService(t)

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	if _, err := s.Thumbnail(context.Background(), "perf-1", 256, f); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	t.Logf("12 MP JPEG (%d KB) -> 256px thumbnail: %v, %d MB allocated in total", b.Len()/1024, took.Round(time.Millisecond), (after.TotalAlloc-before.TotalAlloc)>>20)
	start = time.Now()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prepare(context.Background(), "perf-2", f); err != nil {
		t.Fatal(err)
	}
	t.Logf("Prepare, 2048 and %d from one decode: %v", GridSize, time.Since(start).Round(time.Millisecond))
	start = time.Now()
	if _, err := s.Thumbnail(context.Background(), "perf-2", 512, noOriginal{}); err != nil {
		t.Fatal(err)
	}
	t.Logf("512 from a size already made: %v", time.Since(start).Round(time.Millisecond))
}
