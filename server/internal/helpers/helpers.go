// Package helpers fetches the programs KeptBox runs beside itself when they are not installed (K1717): a
// Python of its own with OpenCV (faces, ADR 0039), pdfium (pictures of PDFs) and a static ffmpeg (pictures
// of videos, ADR 0038). So a server that is only the kept program, started on a bare Linux, has them all,
// with no sudo and nothing installed on the system: they live in the data folder (.kept/helpers).
//
// Every file is fetched from an address that cannot come to mean another file (a release, PyPI) and
// checked by its SHA-256 before anything is unpacked. Unpacking writes nothing outside the folder: no
// absolute path, no "..", no link pointing out, nothing through a link. A new set is unpacked beside the
// old and takes its place only when complete. KEPT_HELPERS=off fetches nothing.
package helpers

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/disks"
)

//go:embed pdfpage.py
var pdfScript []byte

// File is one thing to fetch: Python's own build (a .tar.gz) or a package for it (a .whl).
type File struct {
	Name, URL, SHA256 string
	Size              int64
}

// Files: python-build-standalone's CPython 3.12 (PSF licence), OpenCV (Apache 2.0), numpy (BSD), pypdfium2
// (Apache 2.0 / BSD; PDFium's own BSD-style licence), imageio-ffmpeg's static ffmpeg 9 (BSD; ffmpeg's own
// GPL build). For Linux on x86-64 with glibc 2.28 or newer (Debian 10, Ubuntu 20.04 and after).
var Files = []File{
	{"cpython-3.12.16+20261026-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz", "https://github.com/astral-sh/python-build-standalone/releases/download/20261026/cpython-3.12.16%2B20261026-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz", "ce4f6d0a6cfdb3bed6e44c2f9affd85943c76a42e25ad3a259002f31d6fb8a20", 34505639},
	{"opencv_python_headless-4.14.0.94-cp37-abi3-manylinux_2_28_x86_64.whl", "https://files.pythonhosted.org/packages/ae/ce/7f538891722a4f06921419d55bac6f41729258d54442861edb2de0dbdf5e/opencv_python_headless-4.14.0.94-cp37-abi3-manylinux_2_28_x86_64.whl", "211e581f5a4670acbbe08fff36a35e9946039d2eea28b80394632d036d1be527", 61960165},
	{"numpy-2.5.4-cp312-cp312-manylinux_2_27_x86_64.manylinux_2_28_x86_64.whl", "https://files.pythonhosted.org/packages/43/a3/c799c62e19c337e6d3770b08e475887fb30ce8477d3c09efca6b2f0228a6/numpy-2.5.4-cp312-cp312-manylinux_2_27_x86_64.manylinux_2_28_x86_64.whl", "fbde6962867ee75b48b0ee29b2b9372ec5d617799dbaf38e82dc0596f2f7738a", 16727283},
	{"pypdfium2-5.15.0-py3-none-manylinux_2_17_x86_64.manylinux2014_x86_64.whl", "https://files.pythonhosted.org/packages/27/ba/e01bd66da375def43450312ab471e6d84c28f19608078ee7afb497958716/pypdfium2-5.15.0-py3-none-manylinux_2_17_x86_64.manylinux2014_x86_64.whl", "837520be94ab80285a5ac0db3ba7d1a331b1c811b69246f273b1c18a1923aea5", 4025240},
	{"imageio_ffmpeg-0.8.1-py3-none-manylinux_2_28_x86_64.whl", "https://files.pythonhosted.org/packages/de/0f/49292fbef69ee10ebcf97bb741602521caafcc6966d5fa1a2b868cc15655/imageio_ffmpeg-0.8.1-py3-none-manylinux_2_28_x86_64.whl", "050d6850601c3b3890bd2b28306f3b842b3daea390a561101174375a1c460bda", 67998402},
}

const sitePackages = "python/lib/python3.12/site-packages"

// Supported reports whether helpers can be fetched for this machine at all.
func Supported() bool {
	return runtime.GOOS == "linux" && runtime.GOARCH == "amd64" && !config.SwitchedOff(os.Getenv("KEPT_HELPERS"))
}

// Kit is the set in a folder.
type Kit struct {
	dir   string
	files []File
	fetch func(ctx context.Context, url string) (io.ReadCloser, error)
	log   *slog.Logger

	mu    sync.Mutex
	ready bool
}

// New makes a Kit kept in dir.
func New(dir string, log *slog.Logger) *Kit {
	return &Kit{dir: dir, files: Files, fetch: get, log: log}
}

func get(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Timeout: 30 * time.Minute}).Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	return res.Body, nil
}

// id names a set: the sums of its files and its own script. A folder with another id is fetched again.
func (k *Kit) id() string {
	h := sha256.New()
	for _, f := range k.files {
		h.Write([]byte(f.SHA256 + "\n"))
	}
	h.Write(pdfScript)
	return hex.EncodeToString(h.Sum(nil))
}

// Ready reports whether the set is there, complete.
func (k *Kit) Ready() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.ready {
		mark, err := os.ReadFile(filepath.Join(k.dir, "ready"))
		k.ready = err == nil && string(mark) == k.id()
	}
	return k.ready
}

// Python is the set's python3.
func (k *Kit) Python() string { return filepath.Join(k.dir, "python", "bin", "python3") }

// PDFScript draws a PDF's first page with the set's python.
func (k *Kit) PDFScript() string { return filepath.Join(k.dir, "pdfpage.py") }

// FFmpeg is the set's static ffmpeg, "" if it is not there.
func (k *Kit) FFmpeg() string {
	found, _ := filepath.Glob(filepath.Join(k.dir, filepath.FromSlash(sitePackages), "imageio_ffmpeg", "binaries", "ffmpeg-linux-*"))
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

// Ensure fetches and unpacks the set unless it is there already.
func (k *Kit) Ensure(ctx context.Context) error {
	if k.Ready() {
		return nil
	}
	for _, dir := range []string{k.dir, filepath.Join(k.dir, "fetched")} { // not the data folder itself, which goes with its disk
		if err := disks.MakeFolder(dir); err != nil {
			return err
		}
	}
	sweepParts(filepath.Join(k.dir, "fetched"))
	for _, f := range k.files {
		if err := k.download(ctx, f); err != nil {
			return err
		}
	}
	next := filepath.Join(k.dir, "next")
	if err := os.RemoveAll(next); err != nil {
		return err
	}
	if err := disks.MakeFolder(next); err != nil {
		return err
	}
	for _, f := range k.files {
		path := filepath.Join(k.dir, "fetched", f.Name)
		var err error
		if strings.HasSuffix(f.Name, ".tar.gz") {
			err = untar(path, next)
		} else {
			err = unzip(path, next, filepath.Join(next, filepath.FromSlash(sitePackages)))
		}
		if err != nil {
			return fmt.Errorf("unpack %s: %w", f.Name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(k.dir, "pdfpage.py"), pdfScript, 0o640); err != nil {
		return err
	}
	// The complete set takes the old one's place; the old goes only then.
	os.Remove(filepath.Join(k.dir, "ready"))
	old := filepath.Join(k.dir, "python")
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(next, "python"), old); err != nil {
		return err
	}
	os.RemoveAll(next)
	if err := os.WriteFile(filepath.Join(k.dir, "ready"), []byte(k.id()), 0o640); err != nil {
		return err
	}
	os.RemoveAll(filepath.Join(k.dir, "fetched")) // unpacked: what was fetched is not kept twice
	k.mu.Lock()
	k.ready = true
	k.mu.Unlock()
	return nil
}

// sweepParts removes leftover .part-* files from interrupted downloads.
func sweepParts(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), ".part-") {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// download fetches f unless it is there with its sum, and checks it.
func (k *Kit) download(ctx context.Context, f File) error {
	path := filepath.Join(k.dir, "fetched", f.Name)
	if sum, err := fileSum(path); err == nil && sum == f.SHA256 {
		return nil
	}
	if k.log != nil {
		k.log.Info("helpers: fetching", "file", f.Name, "mb", f.Size>>20)
	}
	body, err := k.fetch(ctx, f.URL)
	if err != nil {
		return err
	}
	defer body.Close()
	tmp, err := os.CreateTemp(filepath.Dir(path), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(body, f.Size+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return fmt.Errorf("%s: not the file it should be", f.Name)
	}
	return os.Rename(tmp.Name(), path)
}

func fileSum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ErrOutside: an archive asks to write outside its folder, or through a link.
var ErrOutside = errors.New("an entry would land outside its folder")

// inside answers where an archive's entry goes under dir, or an error when it would not stay there.
func inside(dir, name string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(name))
	if name == "" || filepath.IsAbs(clean) || strings.HasPrefix(name, "/") || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q", ErrOutside, name)
	}
	target := filepath.Join(dir, clean)
	// Nothing through a link: every folder on the way is a real folder (or not there yet).
	for p := filepath.Dir(target); len(p) > len(dir); p = filepath.Dir(p) {
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%w: %q goes through a link", ErrOutside, name)
		}
	}
	return target, nil
}

const maxEntry = 512 << 20 // no single file of a set is larger (ffmpeg: 173 MB)

func untar(path, dir string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	r := tar.NewReader(gz)
	for {
		h, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target, err := inside(dir, h.Name)
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := disks.MakeFolders(dir, target); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := write(dir, target, r, h.Size, os.FileMode(h.Mode)); err != nil {
				return err
			}
		case tar.TypeSymlink:
			// Only a link to a neighbour: relative, and staying inside once followed.
			if filepath.IsAbs(h.Linkname) {
				return fmt.Errorf("%w: %q links to %q", ErrOutside, h.Name, h.Linkname)
			}
			if _, err := inside(dir, filepath.Join(filepath.Dir(filepath.Clean(filepath.FromSlash(h.Name))), h.Linkname)); err != nil {
				return fmt.Errorf("%w: %q links to %q", ErrOutside, h.Name, h.Linkname)
			}
			if err := disks.MakeFolders(dir, filepath.Dir(target)); err != nil {
				return err
			}
			if err := os.Symlink(h.Linkname, target); err != nil {
				return err
			}
		default:
			// Hard links, devices and the like: not in a Python build, not taken.
			return fmt.Errorf("%q: entries of type %c are not taken", h.Name, h.Typeflag)
		}
	}
}

func unzip(path, base, dir string) error {
	r, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		target, err := inside(dir, f.Name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(f.Name, "/") {
			if err := disks.MakeFolders(base, target); err != nil {
				return err
			}
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 || !f.Mode().IsRegular() {
			return fmt.Errorf("%q: only plain files are taken from a package", f.Name)
		}
		mode := f.Mode().Perm()
		if strings.Contains(f.Name, "/binaries/ffmpeg-") || mode&0o111 != 0 {
			mode |= 0o750 // the program itself, which a package does not always mark so
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = write(base, target, rc, int64(f.UncompressedSize64), mode)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func write(base, target string, r io.Reader, size int64, mode os.FileMode) error {
	if size < 0 || size > maxEntry {
		return fmt.Errorf("%s: too large", filepath.Base(target))
	}
	if err := disks.MakeFolders(base, filepath.Dir(target)); err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm()&0o750|0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(r, size+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n != size {
		err = fmt.Errorf("%s: %d bytes, said %d", filepath.Base(target), n, size)
	}
	return err
}
