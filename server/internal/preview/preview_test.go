package preview

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nwaples/rardecode/v2"
)

func newService(t *testing.T) *Service {
	return New(t.TempDir(), 2, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func tmpFile(t *testing.T, name string, data []byte) *os.File {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func encodePNG(img image.Image) []byte {
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func solid(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func decodeJPEG(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func near(c color.Color, r, g, b uint8) bool {
	cr, cg, cb, _ := c.RGBA()
	d := func(a uint32, want uint8) bool { x := int(a>>8) - int(want); return x > -24 && x < 24 }
	return d(cr, r) && d(cg, g) && d(cb, b)
}

// --- Thumbnails --------------------------------------------------------------

func TestThumbnailScalesDownAndCaches(t *testing.T) {
	s := newService(t)
	src := tmpFile(t, "wide.png", encodePNG(solid(2000, 1000, color.RGBA{200, 30, 30, 255})))
	path, err := s.Thumbnail(context.Background(), "n1-1", 256, src)
	if err != nil {
		t.Fatal(err)
	}
	b := decodeJPEG(t, path).Bounds()
	if b.Dx() != 256 || b.Dy() != 128 {
		t.Fatalf("size %v, want 256x128", b)
	}
	// Second call must not decode again: it works even with a closed source.
	src.Close()
	if p2, err := s.Thumbnail(context.Background(), "n1-1", 256, src); err != nil || p2 != path {
		t.Fatalf("cache miss: %v", err)
	}
}

func TestThumbnailDoesNotUpscale(t *testing.T) {
	s := newService(t)
	src := tmpFile(t, "small.png", encodePNG(solid(40, 30, color.RGBA{0, 0, 255, 255})))
	path, err := s.Thumbnail(context.Background(), "n2-1", 1024, src)
	if err != nil {
		t.Fatal(err)
	}
	if b := decodeJPEG(t, path).Bounds(); b.Dx() != 40 || b.Dy() != 30 {
		t.Fatalf("size %v", b)
	}
}

func TestThumbnailCompositesTransparencyOnWhite(t *testing.T) {
	s := newService(t)
	src := tmpFile(t, "clear.png", encodePNG(image.NewRGBA(image.Rect(0, 0, 64, 64)))) // fully transparent
	path, err := s.Thumbnail(context.Background(), "n3-1", 256, src)
	if err != nil {
		t.Fatal(err)
	}
	if c := decodeJPEG(t, path).At(10, 10); !near(c, 255, 255, 255) {
		t.Fatalf("transparent area is %v, want white", c)
	}
}

// exifJPEG makes a JPEG whose EXIF orientation tag is o.
func exifJPEG(t *testing.T, img image.Image, o uint16) []byte {
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	// TIFF (little endian) with one IFD entry: tag 0x0112, SHORT, count 1.
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(o), byte(o >> 8), 0, 0, 0, 0, 0, 0}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	app1 := append([]byte{0xFF, 0xE1, byte((len(seg) + 2) >> 8), byte(len(seg) + 2)}, seg...)
	b := raw.Bytes()
	return append(append(append([]byte{}, b[:2]...), app1...), b[2:]...)
}

func TestThumbnailAppliesExifOrientation(t *testing.T) {
	// Stored sideways: a wide image whose left half is red, right half blue.
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			if x < 100 {
				img.Set(x, y, color.RGBA{255, 0, 0, 255})
			} else {
				img.Set(x, y, color.RGBA{0, 0, 255, 255})
			}
		}
	}
	s := newService(t)
	// Orientation 6: rotate 90° clockwise to display. Red (left) ends up on top.
	src := tmpFile(t, "phone.jpg", exifJPEG(t, img, 6))
	path, err := s.Thumbnail(context.Background(), "n4-1", 256, src)
	if err != nil {
		t.Fatal(err)
	}
	out := decodeJPEG(t, path)
	if b := out.Bounds(); b.Dx() != 100 || b.Dy() != 200 {
		t.Fatalf("size %v, want 100x200 (turned upright)", b)
	}
	if c := out.At(50, 20); !near(c, 255, 0, 0) {
		t.Fatalf("top is %v, want red", c)
	}
	if c := out.At(50, 180); !near(c, 0, 0, 255) {
		t.Fatalf("bottom is %v, want blue", c)
	}
}

func TestOrientAllEightCases(t *testing.T) {
	// 3×2 image, each pixel a distinct red value: index = y*3+x.
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := 0; i < 6; i++ {
		src.Set(i%3, i/3, color.RGBA{uint8(i * 40), 0, 0, 255})
	}
	// Expected output as rows of source indexes.
	want := map[int][][]int{
		1: {{0, 1, 2}, {3, 4, 5}},
		2: {{2, 1, 0}, {5, 4, 3}},
		3: {{5, 4, 3}, {2, 1, 0}},
		4: {{3, 4, 5}, {0, 1, 2}},
		5: {{0, 3}, {1, 4}, {2, 5}},
		6: {{3, 0}, {4, 1}, {5, 2}},
		7: {{5, 2}, {4, 1}, {3, 0}},
		8: {{2, 5}, {1, 4}, {0, 3}},
	}
	for o, rows := range want {
		out := orient(src, o)
		if out.Bounds().Dy() != len(rows) || out.Bounds().Dx() != len(rows[0]) {
			t.Errorf("orientation %d: size %v", o, out.Bounds())
			continue
		}
		for y, row := range rows {
			for x, idx := range row {
				if got := int(out.RGBAAt(x, y).R) / 40; got != idx {
					t.Errorf("orientation %d at (%d,%d): source %d, want %d", o, x, y, got, idx)
				}
			}
		}
	}
}

func TestMalformedExifIsIgnored(t *testing.T) {
	cases := [][]byte{nil, {0xFF}, {0xFF, 0xD8}, {0xFF, 0xD8, 0xFF, 0xE1, 0x00}, {0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF, 'E'},
		append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x10}, []byte("Exif\x00\x00II*\x00\xff\xff\xff\xff")...)}
	for i, c := range cases {
		if o := jpegOrientation(bytes.NewReader(c)); o != 1 {
			t.Errorf("case %d: orientation %d", i, o)
		}
	}
}

// pngHeader returns the start of a valid PNG that claims to be w×h pixels.
func pngHeader(w, h uint32) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2 // 8-bit truecolour
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	binary.Write(&b, binary.BigEndian, uint32(13))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

func TestDecompressionBombIsRefusedBeforeDecoding(t *testing.T) {
	s := newService(t)
	src := tmpFile(t, "bomb.png", pngHeader(60000, 60000)) // 3.6 gigapixels
	_, err := s.Thumbnail(context.Background(), "n5-1", 256, src)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v, want ErrTooLarge", err)
	}
}

func TestThumbnailRejectsNonImages(t *testing.T) {
	s := newService(t)
	for name, data := range map[string][]byte{
		"text":      []byte("just some text"),
		"empty":     {},
		"truncated": encodePNG(solid(50, 50, color.White))[:60],
		"garbage":   bytes.Repeat([]byte{0xFF, 0xD8, 0xFF}, 100),
	} {
		_, err := s.Thumbnail(context.Background(), "k-"+name[:1], 256, tmpFile(t, name, data))
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: got %v, want ErrUnsupported", name, err)
		}
	}
}

func TestThumbnailRejectsBadKeysAndSizes(t *testing.T) {
	s := newService(t)
	src := tmpFile(t, "a.png", encodePNG(solid(10, 10, color.White)))
	for _, key := range []string{"", "../escape", "a/b", "a.b"} {
		if _, err := s.Thumbnail(context.Background(), key, 256, src); err == nil {
			t.Errorf("key %q accepted", key)
		}
	}
	if _, err := s.Thumbnail(context.Background(), "ok", 999, src); err == nil {
		t.Error("arbitrary size accepted")
	}
}

func TestThumbnailCleanup(t *testing.T) {
	s := newService(t)
	src := tmpFile(t, "a.png", encodePNG(solid(10, 10, color.White)))
	keep, _ := s.Thumbnail(context.Background(), "AAA-3", 256, src)
	stale, _ := s.Thumbnail(context.Background(), "BBB-1", 256, src)
	gone, _ := s.Thumbnail(context.Background(), "CCC-1", 256, src)
	s.Cleanup(func(id string) (int64, bool) {
		switch id {
		case "AAA":
			return 3, true
		case "BBB":
			return 2, true // changed since
		}
		return 0, false
	})
	if !isFile(keep) || isFile(stale) || isFile(gone) {
		t.Fatalf("keep=%v stale=%v gone=%v", isFile(keep), isFile(stale), isFile(gone))
	}
}

func TestForgetTakesEveryThumbnailOfAFileAndNoOther(t *testing.T) {
	s := newService(t)
	made := func(key string, size int) string {
		t.Helper()
		p, err := s.Thumbnail(context.Background(), key, size, tmpFile(t, "a.png", encodePNG(solid(10, 10, color.White))))
		if err != nil || !isFile(p) {
			t.Fatal(key, err)
		}
		return p
	}
	old, big, other := made("AAA-1", 256), made("AAA-2", 1024), made("AAAB-1", 256)
	s.Forget("AAA")
	if isFile(old) || isFile(big) || !isFile(other) {
		t.Fatalf("old=%v big=%v other=%v", isFile(old), isFile(big), isFile(other))
	}
}

// --- Text --------------------------------------------------------------------

func TestReadText(t *testing.T) {
	if s, trunc, _, err := ReadText(strings.NewReader("héllo\nwörld")); err != nil || trunc || s != "héllo\nwörld" {
		t.Fatalf("%q %v %v", s, trunc, err)
	}
	if s, _, bom, err := ReadText(strings.NewReader("\xEF\xBB\xBFwith bom")); err != nil || !bom || s != "with bom" {
		t.Fatalf("BOM not stripped: %q", s)
	}
	for name, data := range map[string]string{"nul": "ab\x00cd", "latin1": "caf\xe9", "png": "\x89PNG\r\n\x1a\n"} {
		if _, _, _, err := ReadText(strings.NewReader(data)); !errors.Is(err, ErrNotText) {
			t.Errorf("%s: %v", name, err)
		}
	}
	big := strings.Repeat("é", MaxText) // 2 MB of two-byte characters
	s, trunc, _, err := ReadText(strings.NewReader(big))
	if err != nil || !trunc || len(s) > MaxText || len(s) < MaxText-4 {
		t.Fatalf("truncation: len=%d trunc=%v err=%v", len(s), trunc, err)
	}
}

// --- Archives ----------------------------------------------------------------

func zipBytes(t *testing.T, files map[string]string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, content := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(content))
	}
	w.Close()
	return b.Bytes()
}

func read(t *testing.T, rc io.ReadCloser) string {
	t.Helper()
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func paths(l Listing) string {
	var p []string
	for _, e := range l.Entries {
		p = append(p, e.Path)
	}
	return strings.Join(p, ",")
}

func TestKind(t *testing.T) {
	for name, want := range map[string]string{"a.zip": "zip", "A.ZIP": "zip", "b.tar.gz": "tgz", "b.TGZ": "tgz", "c.tar": "tar",
		"d.7z": "7z", "e.rar": "rar", "f.docx": "", "g.jar": "", "h.gz": "", "zip": ""} {
		if got := Kind(name); got != want {
			t.Errorf("Kind(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestZipListAndOpen(t *testing.T) {
	f := tmpFile(t, "a.zip", zipBytes(t, map[string]string{"readme.txt": "hello", "sub/deep/file.bin": "12345", "../../etc/evil": "x"}))
	l, err := List(f, "zip")
	if err != nil || len(l.Entries) != 3 || l.Truncated {
		t.Fatalf("%v %+v", err, l)
	}
	// Hostile names are only listed, never used as a path.
	if !strings.Contains(paths(l), "../../etc/evil") {
		t.Fatal("entry missing from listing")
	}
	rc, size, err := OpenEntry(f, "zip", "sub/deep/file.bin")
	if err != nil || size != 5 || read(t, rc) != "12345" {
		t.Fatalf("open: %v %d", err, size)
	}
	if _, _, err := OpenEntry(f, "zip", "nope"); !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("missing entry: %v", err)
	}
}

func TestZipListingIsTruncated(t *testing.T) {
	files := map[string]string{}
	for i := 0; i < MaxEntries+25; i++ {
		files[fmt.Sprintf("f%05d", i)] = ""
	}
	l, err := List(tmpFile(t, "many.zip", zipBytes(t, files)), "zip")
	if err != nil || len(l.Entries) != MaxEntries || !l.Truncated {
		t.Fatalf("%v %d %v", err, len(l.Entries), l.Truncated)
	}
}

func TestZipEncryptedEntryIsFlagged(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	h := &zip.FileHeader{Name: "secret.txt", Method: zip.Store, Flags: 0x1}
	f, _ := w.CreateRaw(h)
	f.Write([]byte("ciphertext"))
	w.Close()
	file := tmpFile(t, "enc.zip", b.Bytes())
	l, err := List(file, "zip")
	if err != nil || !l.Entries[0].Encrypted {
		t.Fatalf("%v %+v", err, l)
	}
	if _, _, err := OpenEntry(file, "zip", "secret.txt"); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("got %v", err)
	}
}

func TestNotAnArchive(t *testing.T) {
	f := tmpFile(t, "x.zip", []byte("this is not a zip file at all"))
	for _, kind := range []string{"zip", "tgz", "tar", "7z", "rar"} {
		if _, err := List(f, kind); !errors.Is(err, ErrNotArchive) {
			t.Errorf("%s: got %v", kind, err)
		}
	}
}

func tarBytes(t *testing.T, gz bool, files map[string]string) []byte {
	var raw bytes.Buffer
	var w io.Writer = &raw
	var gw *gzip.Writer
	if gz {
		gw = gzip.NewWriter(&raw)
		w = gw
	}
	tw := tar.NewWriter(w)
	tw.WriteHeader(&tar.Header{Name: "dir/", Typeflag: tar.TypeDir, Mode: 0o755})
	for name, content := range files {
		tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(content))})
		tw.Write([]byte(content))
	}
	tw.WriteHeader(&tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	tw.Close()
	if gw != nil {
		gw.Close()
	}
	return raw.Bytes()
}

func TestTarAndTgz(t *testing.T) {
	for _, kind := range []string{"tar", "tgz"} {
		f := tmpFile(t, "a."+kind, tarBytes(t, kind == "tgz", map[string]string{"dir/one.txt": "first", "two.txt": "second"}))
		l, err := List(f, kind)
		if err != nil || len(l.Entries) != 4 || l.Truncated || !l.Entries[0].Dir {
			t.Fatalf("%s: %v %+v", kind, err, l)
		}
		rc, _, err := OpenEntry(f, kind, "two.txt")
		if err != nil || read(t, rc) != "second" {
			t.Fatalf("%s open: %v", kind, err)
		}
		// Links and folders can be listed but never downloaded.
		for _, p := range []string{"link", "dir/"} {
			if _, _, err := OpenEntry(f, kind, p); !errors.Is(err, ErrEntryNotFound) {
				t.Errorf("%s %s: got %v", kind, p, err)
			}
		}
	}
}

func TestGzipBombStopsAtTheBudget(t *testing.T) {
	old := maxDecompressed
	maxDecompressed = 64 << 10
	defer func() { maxDecompressed = old }()

	// A tar.gz whose single entry is 8 MB of zeros: tiny on disk, huge when unpacked.
	var raw bytes.Buffer
	gw := gzip.NewWriter(&raw)
	tw := tar.NewWriter(gw)
	for i := 0; i < 3; i++ {
		tw.WriteHeader(&tar.Header{Name: fmt.Sprintf("big%d", i), Typeflag: tar.TypeReg, Mode: 0o644, Size: 8 << 20})
		tw.Write(make([]byte, 8<<20))
	}
	tw.Close()
	gw.Close()
	f := tmpFile(t, "bomb.tgz", raw.Bytes())

	l, err := List(f, "tgz")
	if err != nil {
		t.Fatal(err)
	}
	if !l.Truncated || len(l.Entries) != 1 {
		t.Fatalf("listing should stop early: truncated=%v entries=%d", l.Truncated, len(l.Entries))
	}
	// Once found, an entry streams in full, but never beyond its declared size.
	rc, size, err := OpenEntry(f, "tgz", "big0")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := io.Copy(io.Discard, rc); err != nil || n != size || size != 8<<20 {
		t.Fatalf("copied %d of %d bytes, err=%v", n, size, err)
	}
	rc.Close()
	// Reaching an entry behind more than the budget of other data is refused.
	if _, _, err := OpenEntry(f, "tgz", "big2"); !errors.Is(err, ErrBudget) {
		t.Fatalf("got %v, want ErrBudget", err)
	}
}

func TestZipWithTooManyEntriesIsRefusedBeforeLoading(t *testing.T) {
	old := maxZipRecords
	maxZipRecords = 100
	defer func() { maxZipRecords = old }()
	files := map[string]string{}
	for i := 0; i < 150; i++ {
		files[fmt.Sprintf("f%d", i)] = ""
	}
	f := tmpFile(t, "many.zip", zipBytes(t, files))
	if _, err := List(f, "zip"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("list: %v", err)
	}
	if _, _, err := OpenEntry(f, "zip", "f1"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("open: %v", err)
	}
}

func TestZipDirectoryCheckAcceptsNormalAndRejectsGarbage(t *testing.T) {
	ok := tmpFile(t, "ok.zip", zipBytes(t, map[string]string{"a": "b"}))
	st, _ := ok.Stat()
	if err := checkZipDirectory(ok, st.Size()); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"empty": {}, "short": []byte("PK"), "noeocd": bytes.Repeat([]byte("x"), 1000),
		"badzip64": append(bytes.Repeat([]byte("x"), 30), []byte("PK\x05\x06\x00\x00\x00\x00\xff\xff\xff\xff\xff\xff\xff\xff\x00\x00\x00\x00\x00\x00")...)} {
		f := tmpFile(t, name, data)
		st, _ := f.Stat()
		if err := checkZipDirectory(f, st.Size()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSevenZipHugeHeaderIsRefused(t *testing.T) {
	old := max7zHeader
	max7zHeader = 8
	defer func() { max7zHeader = old }()
	f, err := os.Open("testdata/sample.7z")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := List(f, "7z"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("got %v", err)
	}
}

func TestEntryNeverExceedsDeclaredSize(t *testing.T) {
	// A zip header that lies about being small: the stream is cut at the declared size.
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, _ := w.Create("liar.txt")
	f.Write(bytes.Repeat([]byte("A"), 1000))
	w.Close()
	data := b.Bytes()
	file := tmpFile(t, "liar.zip", data)
	rc, size, err := OpenEntry(file, "zip", "liar.txt")
	if err != nil || size != 1000 {
		t.Fatal(err, size)
	}
	if got := read(t, rc); len(got) > 1000 {
		t.Fatalf("delivered %d bytes", len(got))
	}
}

func TestSevenZip(t *testing.T) {
	f, err := os.Open("testdata/sample.7z")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	l, err := List(f, "7z")
	if err != nil {
		t.Fatal(err)
	}
	got := paths(l)
	if !strings.Contains(got, "hello.txt") || !strings.Contains(got, "dir/inner.txt") {
		t.Fatalf("entries: %s", got)
	}
	rc, size, err := OpenEntry(f, "7z", "dir/inner.txt")
	if err != nil || size != int64(len("inner file")) || read(t, rc) != "inner file" {
		t.Fatalf("open: %v %d", err, size)
	}
	if _, _, err := OpenEntry(f, "7z", "missing"); !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestSevenZipEncryptedContents(t *testing.T) {
	f, err := os.Open("testdata/secret-files.7z")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	l, err := List(f, "7z") // headers are readable: the listing works
	if err != nil || len(l.Entries) != 1 {
		t.Fatalf("%v %+v", err, l)
	}
	if _, _, err := OpenEntry(f, "7z", "hello.txt"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("got %v, want ErrUnreadable", err)
	}
}

func TestSevenZipEncryptedHeaders(t *testing.T) {
	f, err := os.Open("testdata/secret.7z")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := List(f, "7z"); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("got %v, want ErrEncrypted", err)
	}
}

// --- RAR5 (stored) -----------------------------------------------------------
//
// No RAR writer or sample archive is available here, so archives are built
// by hand following the RAR 5 format description. Files are stored without
// compression: this exercises our code and the library's container parsing,
// but not RAR's compression methods, which rely on the upstream library.

func vint(n uint64) []byte {
	var b []byte
	for n >= 0x80 {
		b = append(b, byte(n)|0x80)
		n >>= 7
	}
	return append(b, byte(n))
}

func rarBlock(typ, flags uint64, dataSize uint64, fields []byte) []byte {
	h := append(vint(typ), vint(flags)...)
	if flags&2 != 0 {
		h = append(h, vint(dataSize)...)
	}
	h = append(h, fields...)
	body := append(vint(uint64(len(h))), h...)
	crc := make([]byte, 4)
	binary.LittleEndian.PutUint32(crc, crc32.ChecksumIEEE(body))
	return append(crc, body...)
}

func rarFile(name, content string, dir bool) []byte {
	var f []byte
	fileFlags := uint64(0x4) // CRC32 present
	if dir {
		fileFlags = 0x1
	}
	f = append(f, vint(fileFlags)...)
	f = append(f, vint(uint64(len(content)))...) // unpacked size
	f = append(f, vint(0)...)                    // attributes
	if !dir {
		crc := make([]byte, 4)
		binary.LittleEndian.PutUint32(crc, crc32.ChecksumIEEE([]byte(content)))
		f = append(f, crc...)
	}
	f = append(f, vint(0)...) // compression: version 0, stored
	f = append(f, vint(1)...) // host OS: unix
	f = append(f, vint(uint64(len(name)))...)
	f = append(f, name...)
	if dir {
		return rarBlock(2, 0, 0, f)
	}
	return append(rarBlock(2, 2, uint64(len(content)), f), content...)
}

func rarBytes(files ...[]byte) []byte {
	out := []byte("Rar!\x1a\x07\x01\x00")
	out = append(out, rarBlock(1, 0, 0, vint(0))...) // main header
	for _, f := range files {
		out = append(out, f...)
	}
	return append(out, rarBlock(5, 0, 0, vint(0))...) // end of archive
}

func TestRar5Stored(t *testing.T) {
	data := rarBytes(rarFile("docs", "", true), rarFile("docs/note.txt", "rar content", false), rarFile("top.bin", "0123456789", false))
	f := tmpFile(t, "a.rar", data)
	l, err := List(f, "rar")
	if err != nil {
		t.Fatal(err)
	}
	if paths(l) != "docs,docs/note.txt,top.bin" || !l.Entries[0].Dir || l.Entries[2].Size != 10 {
		t.Fatalf("%+v", l.Entries)
	}
	rc, size, err := OpenEntry(f, "rar", "docs/note.txt")
	if err != nil || size != 11 || read(t, rc) != "rar content" {
		t.Fatalf("open: %v %d", err, size)
	}
	if _, _, err := OpenEntry(f, "rar", "docs"); !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("folder: %v", err)
	}
	if _, _, err := OpenEntry(f, "rar", "missing"); !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestRarRejectsTruncatedAndCorrupt(t *testing.T) {
	data := rarBytes(rarFile("a.txt", "content", false))
	for name, d := range map[string][]byte{"cut": data[:20], "flipped": append(append([]byte{}, data[:12]...), 0xFF, 0xFF, 0xFF)} {
		if _, err := List(tmpFile(t, name+".rar", d), "rar"); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// archive/zip reads central directory headers until it meets something else,
// whatever the end record claims: it compares only the low 16 bits of the
// count, and does not use the directory size to stop. So the end record can
// say "10 entries, 100 bytes" for a directory of 65,546 entries.
func TestZipDirectoryCannotLieAboutItsSize(t *testing.T) {
	oldRecords, oldBytes := maxZipRecords, maxZipDirBytes
	maxZipRecords, maxZipDirBytes = 1000, 1<<20
	defer func() { maxZipRecords, maxZipDirBytes = oldRecords, oldBytes }()

	const n = 65536 + 10
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < n; i++ {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%06d", i), Method: zip.Store}); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	i := bytes.LastIndex(data, []byte("PK\x05\x06"))
	binary.LittleEndian.PutUint16(data[i+8:], n%65536)  // records on this disk
	binary.LittleEndian.PutUint16(data[i+10:], n%65536) // records in total: not 0xFFFF, so no zip64
	binary.LittleEndian.PutUint32(data[i+12:], 100)     // directory size: a lie
	f := tmpFile(t, "liar.zip", data)

	if z, err := zip.NewReader(f, int64(len(data))); err != nil || len(z.File) != n {
		t.Fatalf("precondition: archive/zip should load all %d entries: %v", n, err)
	}
	if _, err := List(f, "zip"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("list: %v", err)
	}
	if _, _, err := OpenEntry(f, "zip", "000001"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("open: %v", err)
	}
}

// The cap is on loading the directory only: entries larger than it still
// stream in full.
func TestZipDirectoryCapDoesNotLimitEntries(t *testing.T) {
	old := maxZipDirBytes
	maxZipDirBytes = 1 << 10
	defer func() { maxZipDirBytes = old }()
	big := strings.Repeat("0123456789", 100_000) // 1 MB, stored uncompressed
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "big.txt", Method: zip.Store})
	io.WriteString(w, big)
	zw.Close()
	f := tmpFile(t, "big.zip", buf.Bytes())
	if l, err := List(f, "zip"); err != nil || len(l.Entries) != 1 {
		t.Fatalf("list: %v %v", l, err)
	}
	rc, size, err := OpenEntry(f, "zip", "big.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	got, err := io.ReadAll(rc)
	if err != nil || size != int64(len(big)) || string(got) != big {
		t.Fatalf("entry: %d bytes of %d, %v", len(got), size, err)
	}
}

// pngHeaderOf is a PNG with only its header, of any depth and colour type.
func pngHeaderOf(w, h uint32, depth, colorType byte) []byte {
	chunk := func(typ string, data []byte) []byte {
		var b bytes.Buffer
		binary.Write(&b, binary.BigEndian, uint32(len(data)))
		b.WriteString(typ)
		b.Write(data)
		binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(typ), data...)))
		return b.Bytes()
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = depth, colorType
	out := []byte("\x89PNG\r\n\x1a\n")
	out = append(out, chunk("IHDR", ihdr)...)
	return append(out, chunk("IEND", nil)...)
}

// The limit is on memory, not only pixels: a 16-bit RGBA PNG decodes to 8
// bytes per pixel, so 36 megapixels would need 288 MB, twice what 40
// megapixels of ordinary 8-bit colour take.
func TestImageMemoryIsBoundedNotOnlyPixels(t *testing.T) {
	for _, tc := range []struct {
		name         string
		depth, ctype byte
		want         error
	}{
		{"16-bit RGBA, 36 MP", 16, 6, ErrTooLarge},
		{"16-bit RGB, 36 MP", 16, 2, ErrTooLarge},
		{"8-bit RGBA, 36 MP", 8, 6, ErrUnsupported}, // within the budget: decoding is tried (and fails: no data)
		{"16-bit grey, 36 MP", 16, 0, ErrUnsupported},
	} {
		_, err := render(context.Background(), bytes.NewReader(pngHeaderOf(6000, 6000, tc.depth, tc.ctype)), 256)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
}

// countingSeeker counts the bytes actually read.
type countingSeeker struct {
	r    *bytes.Reader
	read int64
}

func (c *countingSeeker) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += int64(n)
	return n, err
}

func (c *countingSeeker) Seek(off int64, whence int) (int64, error) { return c.r.Seek(off, whence) }

// The RAR library skips file contents only if it can seek, and our deadline
// wrapper sits in between: without Seek, listing a 1.5 GB archive read all of
// it (25 seconds in practice).
func TestRarListingSkipsFileContents(t *testing.T) {
	big := strings.Repeat("x", 8<<20)
	data := rarBytes(rarFile("big.bin", big, false), rarFile("after.txt", "hello", false))
	src := &countingSeeker{r: bytes.NewReader(data)}
	rr, err := rardecode.NewReader(&guard{r: src, deadline: time.Now().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for {
		h, err := rr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
	}
	if len(names) != 2 || names[1] != "after.txt" {
		t.Fatalf("names %v", names)
	}
	if src.read > 1<<20 {
		t.Fatalf("read %d of %d bytes to list two names", src.read, len(data))
	}
}

// The deadline still applies to skipping.
func TestGuardSeekHonoursTheDeadline(t *testing.T) {
	g := &guard{r: bytes.NewReader([]byte("abc")), deadline: time.Now().Add(-time.Second)}
	if _, err := g.Seek(1, io.SeekStart); !errors.Is(err, ErrDeadline) {
		t.Fatalf("seek past the deadline: %v", err)
	}
	if _, err := (&guard{r: strings.NewReader("abc"), deadline: time.Now().Add(time.Minute), off: true}).Seek(1, io.SeekStart); err != nil {
		t.Fatal(err)
	}
}

func TestListingCache(t *testing.T) {
	c := newListingCache(2)
	c.put("a", Listing{Format: "zip"})
	c.put("b", Listing{Format: "rar"})
	if l, ok := c.get("a"); !ok || l.Format != "zip" {
		t.Fatal("a")
	}
	c.put("c", Listing{Format: "7z"}) // the oldest goes
	if _, ok := c.get("a"); ok {
		t.Fatal("a should have gone")
	}
	if _, ok := c.get("b"); !ok {
		t.Fatal("b")
	}
}

// A video's picture came from a phone before this size existed: it is made from what is kept, as the
// file itself cannot be read.
func TestASizeNewerThanAStoredPicture(t *testing.T) {
	s := New(t.TempDir(), 1, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 1000, 500)), nil); err != nil {
		t.Fatal(err)
	}
	if err := s.save(s.cachePath("v-1", 1024), jpg.Bytes()); err != nil {
		t.Fatal(err)
	}
	notAPicture := strings.NewReader("not a picture at all")
	path, err := s.Thumbnail(context.Background(), "v-1", 512, notAPicture)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil || cfg.Width != 512 || cfg.Height != 256 {
		t.Fatalf("%+v %v", cfg, err)
	}
	// With nothing kept it is still refused.
	if _, err := s.Thumbnail(context.Background(), "other-1", 512, strings.NewReader("no")); err == nil {
		t.Fatal("made a picture from nothing")
	}
}

func TestAllSizesAreOffered(t *testing.T) {
	for _, n := range []int{256, 512, 768, 1024, 2048} {
		if !ValidSize(n) {
			t.Errorf("%d", n)
		}
	}
	for _, n := range []int{0, 100, 4096} {
		if ValidSize(n) {
			t.Errorf("%d", n)
		}
	}
}

// A reader that fails, to show the original was not needed.
type noOriginal struct{}

func (noOriginal) Read([]byte) (int, error)       { return 0, errors.New("the original was read") }
func (noOriginal) Seek(int64, int) (int64, error) { return 0, errors.New("the original was read") }

func photoJPEG(t *testing.T, w, h int) *bytes.Reader {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(200), uint8(x * 255 / w), uint8(y * 255 / h), 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b.Bytes())
}

func TestPrepareMakesWhatIsLookedAtAhead(t *testing.T) {
	s := New(t.TempDir(), 2, slog.Default())
	ctx := context.Background()
	hash, err := s.Prepare(ctx, "n1-1", photoJPEG(t, 3000, 2000))
	if err != nil {
		t.Fatal(err)
	}
	if len(hash) < 6 || len(hash) > 40 {
		t.Fatalf("a thumbhash is a few bytes: %d", len(hash))
	}
	// From here on nothing asks for the original, whichever size is wanted.
	for _, size := range Sizes {
		path, err := s.Thumbnail(ctx, "n1-1", size, noOriginal{})
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := jpeg.DecodeConfig(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if got := max(cfg.Width, cfg.Height); got != size {
			t.Fatalf("size %d came out %d", size, got)
		}
	}
	again, err := s.Prepare(ctx, "n1-1", noOriginal{})
	if err != nil {
		t.Fatalf("made twice: %v", err)
	}
	if !bytes.Equal(again[:3], hash[:3]) {
		t.Fatalf("not the same picture: %x and %x", again, hash)
	}
}

func TestPrepareOfWhatTheServerCannotRead(t *testing.T) {
	s := New(t.TempDir(), 2, slog.Default())
	ctx := context.Background()
	notAPicture := strings.NewReader("a video, as far as the server can tell")
	if _, err := s.Prepare(ctx, "v1-1", notAPicture); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("no picture of it yet: %v", err)
	}
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.StoreThumbnail(ctx, "v1-1", b.Bytes()); err != nil {
		t.Fatal(err)
	}
	if _, err := notAPicture.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if hash, err := s.Prepare(ctx, "v1-1", notAPicture); err != nil || len(hash) == 0 {
		t.Fatalf("from the picture a client sent: %x %v", hash, err)
	}
}

// No quota counts previews, so a picture somebody sends stops at what is left on the disk.
func TestAPictureSentIsRefusedOnAFullDisk(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 1, slog.Default())
	full := errors.New("full")
	s.Full = func() error { return full }
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 640, 360)), nil); err != nil {
		t.Fatal(err)
	}
	if err := s.StoreThumbnail(t.Context(), "v1-1", b.Bytes()); !errors.Is(err, full) {
		t.Errorf("%v", err)
	}
	if in, _ := os.ReadDir(dir); len(in) != 0 {
		t.Errorf("kept: %v", in)
	}
	full = nil
	if err := s.StoreThumbnail(t.Context(), "v1-1", b.Bytes()); err != nil {
		t.Error(err)
	}
}

func TestPrepareRefusesBadKeys(t *testing.T) {
	s := New(t.TempDir(), 1, slog.Default())
	for _, key := range []string{"", "../x", "a/b", `a\b`, "a.b"} {
		if _, err := s.Prepare(context.Background(), key, photoJPEG(t, 10, 10)); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("key %q: %v", key, err)
		}
	}
}

// The app decodes these: test/thumbhash_test.dart checks this very value.
func TestThumbhashOfAKnownPicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			img.Set(x, y, color.RGBA{uint8(x * 6), 40, uint8(y * 12), 255})
		}
	}
	got := base64.StdEncoding.EncodeToString(Thumbhash(img))
	const want = "1pYKZJhwd3eAiHh4h4eEjweIdw=="
	if got != want {
		t.Fatalf("got %s", got)
	}
}

// Photos over the usual limit (a 108-megapixel phone photo is 12000 × 9000) get a preview as long as
// they are JPEGs within the big limit, the machine has the memory, and only one is decoded at a time.
// The limits are made small here instead of building huge images.
func TestBigPhotosAreDecodedOneAtATimeWhereThereIsMemory(t *testing.T) {
	was := [...]int64{pixelLimit, byteLimit, bigPixelLimit, bigByteLimit}
	allowed := bigAllowed
	t.Cleanup(func() {
		pixelLimit, byteLimit, bigPixelLimit, bigByteLimit = was[0], was[1], was[2], was[3]
		bigAllowed, whileBig = allowed, nil
	})
	pixelLimit, byteLimit, bigPixelLimit, bigByteLimit = 100, 400, 10_000, 40_000
	jpg := func(w, h int) []byte {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, solid(w, h, color.RGBA{200, 100, 50, 255}), nil); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	bigAllowed = func() bool { return true }

	if _, err := render(context.Background(), bytes.NewReader(jpg(60, 60)), 256); err != nil {
		t.Fatalf("a big JPEG within the big limit: %v", err)
	}
	if _, err := render(context.Background(), bytes.NewReader(jpg(120, 120)), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("over the big limit: %v, want ErrTooLarge", err)
	}
	if _, err := render(context.Background(), bytes.NewReader(encodePNG(solid(60, 60, color.White))), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("a PNG of the same size: %v, want ErrTooLarge", err)
	}
	bigAllowed = func() bool { return false }
	if _, err := render(context.Background(), bytes.NewReader(jpg(60, 60)), 256); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("on a small machine: %v, want ErrTooLarge", err)
	}

	// Four at once: never two in memory together.
	bigAllowed = func() bool { return true }
	var mu sync.Mutex
	inside, most := 0, 0
	whileBig = func() {
		mu.Lock()
		inside++
		most = max(most, inside)
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		inside--
		mu.Unlock()
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := render(context.Background(), bytes.NewReader(jpg(60, 60)), 256); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if most != 1 {
		t.Fatalf("%d big photos were decoded at once", most)
	}
}
