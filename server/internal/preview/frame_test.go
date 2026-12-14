package preview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Pictures of videos and PDFs from ffmpeg and pdftoppm (K115). They read untrusted files: a "video" must not
// make ffmpeg read anything but itself.

func service(t *testing.T) *Service {
	t.Helper()
	return New(t.TempDir(), 2, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func opened(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func needFFmpeg(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg here")
	}
	return p
}

// film makes a short test video with ffmpeg itself, in the format asked.
func film(t *testing.T, ffmpeg, path, format string) {
	t.Helper()
	out, err := exec.Command(ffmpeg, "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=160x120:rate=10", "-t", "2", "-pix_fmt", "yuv420p", "-f", format, path).CombinedOutput()
	if err != nil {
		t.Skipf("this ffmpeg cannot make a test film: %v %s", err, out)
	}
}

func TestAFilmGetsAPictureFromFFmpeg(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	s := service(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "VID-20241006-WA0020.mp4")
	film(t, ffmpeg, path, "mp4")
	if !s.CanFrame("VID-20241006-WA0020.mp4", "video/mp4") {
		t.Fatal("ffmpeg is here, yet no picture can be made")
	}
	if err := s.Frame(context.Background(), "v1-1", "VID-20241006-WA0020.mp4", "video/mp4", opened(t, path)); err != nil {
		t.Fatal(err)
	}
	if !s.HasThumbnail("v1-1") {
		t.Fatal("no picture kept")
	}
	// Every size is there, made from it.
	for _, size := range Sizes {
		if _, err := os.Stat(s.cachePath("v1-1", size)); err != nil {
			t.Errorf("size %d: %v", size, err)
		}
	}
}

// An HLS playlist named as a video, pointing at a film elsewhere on the disk: ffmpeg would play that one
// and the picture would show it. Only real video containers are opened.
func TestAPlaylistDressedAsAFilmReadsNothingElse(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	s := service(t)
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret.ts")
	film(t, ffmpeg, secret, "mpegts")
	playlist := filepath.Join(dir, "innocent.mp4")
	body := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:2.0,\nfile:" + secret + "\n#EXT-X-ENDLIST\n"
	if err := os.WriteFile(playlist, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	err := s.Frame(context.Background(), "p1-1", "innocent.mp4", "video/mp4", opened(t, playlist))
	if !errors.Is(err, ErrNoFrame) {
		t.Fatalf("a playlist was opened: %v", err)
	}
	if s.HasThumbnail("p1-1") {
		t.Fatal("a picture of another file was kept")
	}
	// The same with ffmpeg's concat list.
	concat := filepath.Join(dir, "also.mp4")
	if err := os.WriteFile(concat, []byte("ffconcat version 1.0\nfile '"+secret+"'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(context.Background(), "c1-1", "also.mp4", "video/mp4", opened(t, concat)); !errors.Is(err, ErrNoFrame) {
		t.Fatalf("a concat list was opened: %v", err)
	}
}

// ffmpeg 9 refuses a playlist by itself; an older one would follow it. Every call asks for the file protocol
// alone and real video containers alone, before the file, and the file is named as a file.
func TestFFmpegIsAlwaysAskedToOpenTheFileAlone(t *testing.T) {
	args := ffmpegArgs("1", "/data/files/a.mp4")
	index := func(s string) int {
		for i, a := range args {
			if a == s {
				return i
			}
		}
		return -1
	}
	input := index("-i")
	if p := index("-protocol_whitelist"); p < 0 || p > input || args[p+1] != "file" {
		t.Errorf("protocols: %v", args)
	}
	f := index("-format_whitelist")
	if f < 0 || f > input {
		t.Fatalf("formats: %v", args)
	}
	for _, name := range strings.Split(args[f+1], ",") {
		if name == "hls" || name == "concat" || name == "image2" || name == "lavfi" || name == "tty" {
			t.Errorf("%s may be opened", name)
		}
	}
	if args[input+1] != "file:/data/files/a.mp4" {
		t.Errorf("input: %q", args[input+1])
	}
}

func TestWhatIsNotAFilmOrAPDFIsLeftAlone(t *testing.T) {
	s := service(t)
	s.framers.Store(&framers{ffmpeg: "/bin/false", pdftoppm: "/bin/false"})
	if s.CanFrame("notes.txt", "text/plain") {
		t.Error("a text file")
	}
	if err := s.Frame(context.Background(), "t1-1", "notes.txt", "text/plain", opened(t, "/dev/null")); !errors.Is(err, ErrUnsupported) {
		t.Errorf("a text file: %v", err)
	}
	if err := s.Frame(context.Background(), "../x", "a.mp4", "video/mp4", opened(t, "/dev/null")); !errors.Is(err, ErrUnsupported) {
		t.Errorf("a key that leaves the cache: %v", err)
	}
	if err := s.Frame(context.Background(), "r1-1", "a.mp4", "video/mp4", nil); !errors.Is(err, ErrUnsupported) {
		t.Errorf("no file: %v", err)
	}
	// A program that fails gives no picture, and no error but that.
	if err := s.Frame(context.Background(), "f1-1", "a.mp4", "video/mp4", opened(t, "/dev/null")); !errors.Is(err, ErrNoFrame) {
		t.Errorf("a failing program: %v", err)
	}
}

func TestWithoutThePrograms(t *testing.T) {
	s := service(t)
	s.framers.Store(&framers{})
	if s.CanFrame("a.mp4", "video/mp4") || s.CanFrame("a.pdf", "application/pdf") {
		t.Error("nothing installed, yet it says it can")
	}
}

func TestAPDFGetsItsFirstPage(t *testing.T) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("no pdftoppm here")
	}
	s := service(t)
	path := filepath.Join(t.TempDir(), "rapor.pdf")
	if err := os.WriteFile(path, onePagePDF(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(context.Background(), "d1-1", "rapor.pdf", "application/pdf", opened(t, path)); err != nil {
		t.Fatal(err)
	}
	if !s.HasThumbnail("d1-1") {
		t.Fatal("no picture of the first page")
	}
}

// The path leads elsewhere by the time the program starts: the picture is still of the file that was opened.
func TestTheProgramGetsTheFileAndNotItsPath(t *testing.T) {
	dir := t.TempDir()
	mine, secret := filepath.Join(dir, "mine.mp4"), filepath.Join(dir, "secret.mp4")
	program, got := filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "got")
	for path, text := range map[string]string{mine: "mine", secret: "secret",
		program: "#!/bin/sh\nfor a; do case \"$a\" in file:*) cat \"${a#file:}\" >> " + got + ";; esac; done\nexit 1\n"} {
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f := opened(t, mine)
	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, mine); err != nil {
		t.Fatal(err)
	}
	s := service(t)
	s.framers.Store(&framers{ffmpeg: program})
	s.Frame(context.Background(), "v1-1", "mine.mp4", "video/mp4", f)
	if b, _ := os.ReadFile(got); string(b) != "minemine" { // from a second in, and from the start
		t.Errorf("it read %q", b)
	}
}

// Without pdftoppm, the fetched python draws the page with pdfium (K1717): its script is given the PDF and
// where to write, and what it writes is the picture. The fetched ffmpeg takes the installed one's place;
// KEPT_FRAMES=off keeps both off.
func TestTheFetchedHelpersDrawPDFs(t *testing.T) {
	dir := t.TempDir()
	var page bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	jpeg.Encode(&page, img, nil)
	jpg := filepath.Join(dir, "page.jpg")
	os.WriteFile(jpg, page.Bytes(), 0o600)
	// A stand-in for the fetched python: it checks it was given the script, the PDF and an output, and
	// writes the page there.
	python := filepath.Join(dir, "python3")
	os.WriteFile(python, []byte("#!/bin/sh\n[ \"$1\" = /k/pdfpage.py ] && [ -f \"$2\" ] && cp "+jpg+" \"$3\"\n"), 0o755)
	pdf := filepath.Join(dir, "rapor.pdf")
	os.WriteFile(pdf, onePagePDF(), 0o600)

	s := service(t)
	s.framers.Store(&framers{})
	s.UseHelpers("/k/ffmpeg", python, "/k/pdfpage.py")
	if f := s.framers.Load(); f.ffmpeg != "/k/ffmpeg" || f.pdfPython != python {
		t.Fatalf("taken: %+v", f)
	}
	if !s.CanFrame("rapor.pdf", "application/pdf") || !s.CanFrame("a.mp4", "video/mp4") {
		t.Fatal("cannot, with the helpers")
	}
	if err := s.Frame(context.Background(), "p1-1", "rapor.pdf", "application/pdf", opened(t, pdf)); err != nil {
		t.Fatal(err)
	}
	if !s.HasThumbnail("p1-1") {
		t.Fatal("no picture of the page")
	}

	// pdftoppm installed: it stays the one for PDFs.
	s.framers.Store(&framers{pdftoppm: "/usr/bin/pdftoppm"})
	s.UseHelpers("/k/ffmpeg", python, "/k/pdfpage.py")
	if f := s.framers.Load(); f.pdfPython != "" || f.pdftoppm != "/usr/bin/pdftoppm" {
		t.Fatalf("pdftoppm replaced: %+v", f)
	}

	t.Setenv("KEPT_FRAMES", "off")
	s.framers.Store(&framers{})
	s.UseHelpers("/k/ffmpeg", python, "/k/pdfpage.py")
	if s.CanFrame("a.mp4", "video/mp4") || s.CanFrame("rapor.pdf", "application/pdf") {
		t.Fatal("KEPT_FRAMES=off, yet on")
	}
}

// With the real fetched set (KEPT_HELPERS_PYTHON: its python; the script beside this package's helpers).
func TestTheRealPDFHelper(t *testing.T) {
	python := os.Getenv("KEPT_HELPERS_PYTHON")
	if python == "" {
		t.Skip("KEPT_HELPERS_PYTHON not set")
	}
	script, _ := filepath.Abs("../helpers/pdfpage.py")
	s := service(t)
	s.framers.Store(&framers{})
	s.UseHelpers("", python, script)
	path := filepath.Join(t.TempDir(), "rapor.pdf")
	os.WriteFile(path, onePagePDF(), 0o600)
	if err := s.Frame(context.Background(), "r1-1", "rapor.pdf", "application/pdf", opened(t, path)); err != nil {
		t.Fatal(err)
	}
	if !s.HasThumbnail("r1-1") {
		t.Fatal("no picture")
	}
}

// onePagePDF is a page with a square on it, with the table of where each part is that poppler needs.
func onePagePDF() []byte {
	parts := []string{
		"<</Type/Catalog/Pages 2 0 R>>",
		"<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]/Contents 4 0 R>>",
		"<</Length 28>>stream\n0 0 1 rg 50 50 100 100 re f\nendstream",
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	at := make([]int, len(parts))
	for i, p := range parts {
		at[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, p)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(parts)+1)
	for _, o := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(parts)+1, xref)
	return []byte(b.String())
}

func TestFramesCanBeLeftToTheClients(t *testing.T) {
	t.Setenv("KEPT_FRAMES", "off")
	if f := findFramers(); f.ffmpeg != "" || f.pdftoppm != "" {
		t.Fatalf("still: %+v", f)
	}
}
