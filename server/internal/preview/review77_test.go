package preview

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// A name in an archive may be a megabyte long, and takes next to nothing packed: a listing is bounded in
// what its names take, not only in how many there are (the review before the release, 04 #5).
func TestAListingIsBoundedInItsNames(t *testing.T) {
	long := strings.Repeat("<", 200<<10)
	make := map[string]func(w io.Writer) error{
		"tgz": func(w io.Writer) error {
			gz := gzip.NewWriter(w)
			tw := tar.NewWriter(gz)
			for i := range 500 {
				if err := tw.WriteHeader(&tar.Header{Name: fmt.Sprint(i, long), Format: tar.FormatPAX, Mode: 0o600}); err != nil {
					return err
				}
			}
			return errors.Join(tw.Close(), gz.Close())
		},
		"zip": func(w io.Writer) error {
			zw := zip.NewWriter(w)
			for i := range 300 {
				if _, err := zw.Create(fmt.Sprint(i, long[:60<<10])); err != nil {
					return err
				}
			}
			return zw.Close()
		},
	}
	for kind, write := range make {
		f, err := os.Create(filepath.Join(t.TempDir(), "a."+kind))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := write(f); err != nil {
			t.Fatal(err)
		}
		l, err := List(f, kind)
		if err != nil {
			t.Fatal(kind, err)
		}
		total := 0
		for _, e := range l.Entries {
			total += len(e.Path)
		}
		if total > maxNames || !l.Truncated || len(l.Entries) == 0 {
			t.Errorf("%s: %d entries with %d bytes of names, truncated %v", kind, len(l.Entries), total, l.Truncated)
		}
	}
	c := newListingCache(64)
	for i := range 64 {
		c.Put(fmt.Sprint(i), Listing{Entries: []Entry{{Path: strings.Repeat("a", 2<<20)}}})
	}
	kept := 0
	for i := range 64 {
		if l, ok := c.Get(fmt.Sprint(i)); ok {
			kept += len(l.Entries[0].Path)
		}
	}
	if _, ok := c.Get("63"); !ok || kept > maxCached {
		t.Errorf("%d bytes kept, the last one %v", kept, ok)
	}
}

// A picture with transparency takes as much memory as was counted for it, not a second copy (04 #6).
func TestAClearPictureIsNotCopiedWhole(t *testing.T) {
	const edge = 2000
	img := image.NewNRGBA(image.Rect(0, 0, edge, edge))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 200, uint8(i), 10, uint8(i>>8)
	}
	src := tmpFile(t, "clear.png", encodePNG(img))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := render(context.Background(), src, 256); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if took := after.TotalAlloc - before.TotalAlloc; took > edge*edge*4*3/2 {
		t.Errorf("took %d MB for a picture of %d MB", took>>20, edge*edge*4>>20)
	}
	// And it looks as it did: red at half strength over white.
	half := image.NewNRGBA(image.Rect(0, 0, 400, 400))
	for i := 0; i < len(half.Pix); i += 4 {
		half.Pix[i], half.Pix[i+3] = 255, 128
	}
	made, _, done, err := decodeUpright(context.Background(), tmpFile(t, "half.png", encodePNG(half)))
	defer done()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // each size is made from the same picture
		if got := scaled(made, 64).RGBAAt(30, 30); got != (color.RGBA{255, 127, 127, 255}) {
			t.Errorf("%v", got)
		}
	}
}

// Where no picture could be made, the program is not started again for everyone who asks (04 #7).
func TestAFilmWithoutAPictureIsTriedOnce(t *testing.T) {
	dir := t.TempDir()
	count, program := filepath.Join(dir, "count"), filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho x >> "+count+"\nsleep 0.1\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := service(t)
	s.framers.Store(&framers{ffmpeg: program})
	runs := func() int { b, _ := os.ReadFile(count); os.Remove(count); return len(b) / 2 }

	// One who leaves meanwhile says nothing about the film.
	gone, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	s.Frame(gone, "v1-1", "a.mp4", "video/mp4", opened(t, "/dev/null"))
	runs()

	var all sync.WaitGroup
	for range 20 {
		all.Add(1)
		go func() {
			defer all.Done()
			if err := s.Frame(context.Background(), "v1-1", "a.mp4", "video/mp4", opened(t, "/dev/null")); !errors.Is(err, ErrNoFrame) {
				t.Error(err)
			}
		}()
	}
	all.Wait()
	// It is tried from a second in and from the start; a few that began together each do that.
	if n := runs(); n == 0 || n > 4 {
		t.Errorf("started %d times", n)
	}
	s.Frame(context.Background(), "v1-1", "a.mp4", "video/mp4", opened(t, "/dev/null"))
	if n := runs(); n != 0 {
		t.Errorf("started %d times again", n)
	}
	s.Frame(context.Background(), "v1-2", "a.mp4", "video/mp4", opened(t, "/dev/null")) // it changed
	if n := runs(); n != 2 {
		t.Errorf("a changed film: started %d times", n)
	}
}

// Two entries of one name, as `zip` makes when asked twice: the list on screen is told apart by the names,
// and broke on the second (the review before the release, 07 #3).
func TestAnArchiveNamesAnEntryOnce(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "a.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, e := range []struct{ name, text string }{{"a.txt", "first"}, {"./a.txt", "second, longer"}, {"b.txt", "b"}, {"a.txt", "third"}} {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, e.text); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	l, err := List(f, "zip")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != 2 || l.Entries[0].Path != "a.txt" || l.Entries[0].Size != 5 || l.Entries[1].Path != "b.txt" || l.Truncated {
		t.Fatalf("want a.txt (the first, which is what opens) and b.txt: %+v", l.Entries)
	}
}
