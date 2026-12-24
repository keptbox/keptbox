package helpers

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name, body, link string
	kind             byte // tar's, or 0 for a plain file
	mode             int64
}

func tgz(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0o644, Typeflag: tar.TypeReg, Size: int64(len(e.body)), Linkname: e.link}
		if e.mode != 0 {
			h.Mode = e.mode
		}
		if e.kind != 0 {
			h.Typeflag, h.Size = e.kind, 0
			if e.kind == tar.TypeDir {
				h.Mode = 0o755
			}
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			w.Write([]byte(e.body))
		}
	}
	w.Close()
	gz.Close()
	return buf.Bytes()
}

func whl(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		mode := os.FileMode(0o644)
		if e.kind == tar.TypeSymlink {
			mode = os.ModeSymlink | 0o777
		}
		h.SetMode(mode)
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(e.body))
	}
	w.Close()
	return buf.Bytes()
}

// kit makes a Kit of the given files, served from memory; it counts what it fetched.
func kit(t *testing.T, dir string, files map[string][]byte) (*Kit, *int) {
	t.Helper()
	fetched := 0
	k := &Kit{dir: dir, fetch: func(ctx context.Context, url string) (io.ReadCloser, error) {
		fetched++
		return io.NopCloser(bytes.NewReader(files[strings.TrimPrefix(url, "https://example.org/")])), nil
	}}
	for _, name := range []string{"python.tar.gz", "pkg.whl"} {
		sum := sha256.Sum256(files[name])
		k.files = append(k.files, File{Name: name, URL: "https://example.org/" + name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(files[name]))})
	}
	return k, &fetched
}

func good(t *testing.T) map[string][]byte {
	return map[string][]byte{
		"python.tar.gz": tgz(t, entry{name: "python/", kind: tar.TypeDir}, entry{name: "python/bin/python3.12", body: "#!/bin/sh\n", mode: 0o755},
			entry{name: "python/bin/python3", link: "python3.12", kind: tar.TypeSymlink}),
		"pkg.whl": whl(t, entry{name: "imageio_ffmpeg/binaries/ffmpeg-linux-x86_64-v9", body: "elf"}, entry{name: "cv2/__init__.py", body: "x = 1\n"}),
	}
}

func TestASetIsFetchedOnceAndUnpacked(t *testing.T) {
	dir := t.TempDir()
	k, fetched := kit(t, dir, good(t))
	if k.Ready() {
		t.Fatal("ready before anything")
	}
	if err := k.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !k.Ready() || *fetched != 2 {
		t.Fatalf("ready %v, fetched %d", k.Ready(), *fetched)
	}
	if target, err := os.Readlink(k.Python()); err != nil || target != "python3.12" {
		t.Fatalf("python: %q %v", target, err)
	}
	ff := k.FFmpeg()
	if fi, err := os.Stat(ff); err != nil || fi.Mode()&0o100 == 0 {
		t.Fatalf("ffmpeg %q: %v", ff, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, sitePackages, "cv2", "__init__.py")); string(b) != "x = 1\n" {
		t.Fatal("a package's file")
	}
	if b, _ := os.ReadFile(k.PDFScript()); !bytes.Equal(b, pdfScript) {
		t.Fatal("the PDF script")
	}
	if _, err := os.Stat(filepath.Join(dir, "fetched")); !os.IsNotExist(err) {
		t.Fatal("what was fetched is kept beside what was unpacked")
	}
	// Started again: nothing fetched.
	again, fetched2 := kit(t, dir, good(t))
	if err := again.Ensure(context.Background()); err != nil || *fetched2 != 0 {
		t.Fatalf("again: %v, fetched %d", err, *fetched2)
	}
}

func TestAFileThatIsNotTheOneAskedForIsRefused(t *testing.T) {
	dir := t.TempDir()
	files := good(t)
	k, _ := kit(t, dir, files)
	files["pkg.whl"] = whl(t, entry{name: "cv2/__init__.py", body: "evil = 1\n"}) // another file at the address
	if err := k.Ensure(context.Background()); err == nil || !strings.Contains(err.Error(), "not the file it should be") {
		t.Fatalf("got %v", err)
	}
	if k.Ready() {
		t.Fatal("ready with a wrong file")
	}
	if _, err := os.Stat(filepath.Join(dir, sitePackages, "cv2")); !os.IsNotExist(err) {
		t.Fatal("something was unpacked")
	}
}

// Archives that try to write elsewhere: none writes a byte outside, and the set is not taken.
func TestNothingLandsOutsideItsFolder(t *testing.T) {
	for name, files := range map[string]map[string][]byte{
		"tar ..":             {"python.tar.gz": tgz(t, entry{name: "../evil", body: "x"})},
		"tar deep ..":        {"python.tar.gz": tgz(t, entry{name: "python/../../evil", body: "x"})},
		"tar absolute":       {"python.tar.gz": tgz(t, entry{name: "/tmp/evil", body: "x"})},
		"tar link out":       {"python.tar.gz": tgz(t, entry{name: "python/out", link: "../../..", kind: tar.TypeSymlink})},
		"tar absolute link":  {"python.tar.gz": tgz(t, entry{name: "python/out", link: "/etc", kind: tar.TypeSymlink})},
		"tar through a link": {"python.tar.gz": tgz(t, entry{name: "python/lib", kind: tar.TypeDir}, entry{name: "python/l2", link: "lib", kind: tar.TypeSymlink}, entry{name: "python/l2/evil", body: "x"})},
		"tar over a link":    {"python.tar.gz": tgz(t, entry{name: "python/bin/x", link: "y", kind: tar.TypeSymlink}, entry{name: "python/bin/x", body: "x"})},
		"tar hard link":      {"python.tar.gz": tgz(t, entry{name: "python/h", link: "/etc/passwd", kind: tar.TypeLink})},
		"tar device":         {"python.tar.gz": tgz(t, entry{name: "python/d", kind: tar.TypeChar})},
		"zip ..":             {"pkg.whl": whl(t, entry{name: "../../../evil", body: "x"})},
		"zip absolute":       {"pkg.whl": whl(t, entry{name: "/tmp/evil", body: "x"})},
		"zip link":           {"pkg.whl": whl(t, entry{name: "cv2/out", body: "/etc", kind: tar.TypeSymlink})},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "helpers")
			all := good(t)
			for n, b := range files {
				all[n] = b
			}
			k, _ := kit(t, dir, all)
			if err := k.Ensure(context.Background()); err == nil {
				t.Fatal("taken")
			}
			if k.Ready() {
				t.Fatal("ready")
			}
			entries, _ := os.ReadDir(root)
			if len(entries) != 1 {
				t.Fatalf("written beside the folder: %v", entries)
			}
			if _, err := os.Stat("/tmp/evil"); err == nil {
				t.Fatal("written to /tmp")
			}
		})
	}
}

func TestInsideRefusesWhatLeaves(t *testing.T) {
	dir := t.TempDir()
	for _, bad := range []string{"", "..", "../x", "a/../../x", "/x", "//x"} {
		if _, err := inside(dir, bad); !errors.Is(err, ErrOutside) {
			t.Errorf("%q taken", bad)
		}
	}
	for _, ok := range []string{"a", "a/b", "a/../b", "./a"} {
		if _, err := inside(dir, ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
}

// With the real files where they are (KEPT_HELPERS_FILES: a folder with the set's files, as fetched): the
// whole set unpacks and runs. Run by hand; the checks do not fetch 185 MB.
func TestTheRealSet(t *testing.T) {
	from := os.Getenv("KEPT_HELPERS_FILES")
	if from == "" {
		t.Skip("KEPT_HELPERS_FILES not set")
	}
	k := New(t.TempDir(), nil)
	k.fetch = func(ctx context.Context, url string) (io.ReadCloser, error) {
		for _, f := range Files {
			if f.URL == url {
				return os.Open(filepath.Join(from, f.Name))
			}
		}
		return nil, os.ErrNotExist
	}
	if err := k.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(k.Python(), "-c", "import cv2, numpy, pypdfium2; print(cv2.__version__)").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Logf("OpenCV %s", strings.TrimSpace(string(out)))
	if out, err := exec.Command(k.FFmpeg(), "-hide_banner", "-version").Output(); err != nil || !bytes.HasPrefix(out, []byte("ffmpeg version")) {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
}

// Interrupted downloads leave fetched/.part-* files behind; Ensure sweeps them at start without touching unrelated files.
func TestEnsureSweepsLeftoverDownloads(t *testing.T) {
	dir := t.TempDir()
	fetchedDir := filepath.Join(dir, "fetched")
	if err := os.MkdirAll(fetchedDir, 0o750); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(fetchedDir, ".part-98765")
	keep := filepath.Join(fetchedDir, "notes.txt")
	if err := os.WriteFile(leftover, bytes.Repeat([]byte("x"), 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	k := &Kit{dir: dir, fetch: func(ctx context.Context, url string) (io.ReadCloser, error) {
		return nil, errors.New("offline")
	}}
	_ = k.Ensure(context.Background())
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatalf("leftover %s was not removed: %v", leftover, err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("unrelated file was removed: %v", err)
	}
}
