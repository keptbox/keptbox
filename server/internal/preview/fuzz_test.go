package preview

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"io"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// As beside internal/drive: files nobody would make, for what opens archives, pictures and texts.

var archiveKinds = []string{"zip", "tar", "tgz", "7z", "rar"}

func FuzzArchive(f *testing.F) {
	z := map[string]string{"a.txt": "hello", "dir/b.txt": "there", "../up.txt": "out"}
	f.Add(uint8(0), zipSample(z))
	f.Add(uint8(1), []byte(strings.Repeat("\x00", 1024)))
	for _, name := range []string{"sample.7z", "secret.7z"} {
		if b, err := os.ReadFile("testdata/" + name); err == nil {
			f.Add(uint8(3), b)
		}
	}
	f.Add(uint8(4), rarBytes(rarFile("a.txt", "hello", false), rarFile("dir", "", true)))
	f.Fuzz(func(t *testing.T, k uint8, b []byte) {
		kind, from := archiveKinds[int(k)%len(archiveKinds)], time.Now()
		l, err := List(tmpFile(t, "a", b), kind)
		if err == nil {
			names := 0
			for i, e := range l.Entries {
				names += len(e.Path)
				if !utf8.ValidString(e.Path) {
					t.Fatalf("a name that is no text: %q", e.Path)
				}
				if i < 3 {
					r, _, err := OpenEntry(tmpFile(t, "a", b), kind, e.Path)
					if err != nil {
						continue
					}
					n, _ := io.Copy(io.Discard, io.LimitReader(r, 64<<20))
					r.Close()
					if n >= 64<<20 {
						t.Fatalf("%q gives 64 MB out of %d bytes", e.Path, len(b))
					}
				}
			}
			if len(l.Entries) > MaxEntries || names > maxNames {
				t.Fatalf("%d entries, %d bytes of names", len(l.Entries), names)
			}
		}
		if d := time.Since(from); d > 5*time.Second {
			t.Fatalf("%v for %d bytes", d, len(b))
		}
	})
}

func FuzzThumbnail(f *testing.F) {
	f.Add(encodePNG(image.NewRGBA(image.Rect(0, 0, 9, 7))))
	f.Add(flatJPEG(32, 16, false, 3, [2]int{2, 2}, [2]int{1, 1}, [2]int{1, 1}))
	f.Add(flatJPEG(32, 16, true, 3, [2]int{2, 2}, [2]int{1, 1}, [2]int{1, 1}))
	f.Add(pngHeader(50_000, 50_000))
	f.Add([]byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"))
	// A picture in it that has no width, though the file says it is 12336 wide.
	f.Add([]byte("GIF87a000\x00\x8000000000,00 \x00\x00\x00\x01\x000\x02\x00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		from := time.Now()
		if out, err := render(context.Background(), bytes.NewReader(b), 256); err == nil {
			c, _, err := image.DecodeConfig(bytes.NewReader(out))
			if err != nil || c.Width > 256 || c.Height > 256 || c.Width < 1 || c.Height < 1 {
				t.Fatalf("%+v %v", c, err)
			}
		}
		if d := time.Since(from); d > 5*time.Second {
			t.Fatalf("%v for %d bytes", d, len(b))
		}
	})
}

func FuzzReadText(f *testing.F) {
	f.Add([]byte("hello"))
	f.Add([]byte("\xff\xfeh\x00i\x00"))
	f.Add([]byte("\xef\xbb\xbfhi"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if s, _, _, err := ReadText(bytes.NewReader(b)); err == nil && (!utf8.ValidString(s) || len(s) > MaxText) {
			t.Fatalf("%d bytes, valid %v", len(s), utf8.ValidString(s))
		}
	})
}

func zipSample(files map[string]string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for n, s := range files {
		if e, err := w.Create(n); err == nil {
			_, _ = e.Write([]byte(s))
		}
	}
	_ = w.Close()
	return b.Bytes()
}
