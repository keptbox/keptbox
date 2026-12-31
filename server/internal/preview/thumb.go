// Package preview turns files into things a browser can show: thumbnails of
// images, listings of archives and text excerpts.
//
// Everything here handles untrusted input, so each step is bounded:
// pixels, entries, decompressed bytes, time and concurrency. Nothing is
// ever extracted to disk, and no external program is run.
package preview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	xdraw "golang.org/x/image/draw"

	// Decoders registered with image.Decode. HEIC, AVIF and RAW need external
	// libraries and are not covered; their files show an icon.
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
	_ "image/gif"
	_ "image/png"

	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/machine"
)

var (
	ErrUnsupported = errors.New("no preview is available for this file type")
	ErrTooLarge    = errors.New("the image is too large to preview")
	ErrBadEdit     = errors.New("say how to turn the picture, or which part of it stays")
	ErrNotEditable = errors.New("only JPEG and PNG pictures can be turned and cropped")
)

// MaxPixels bounds the decoded size of an image. It covers every phone and
// most DSLR photos.
const MaxPixels = 40_000_000

// MaxDecodedBytes bounds the memory a decoded image takes: 40 megapixels of
// 8-bit colour, which a 1 GB Raspberry Pi can afford a couple of times at
// once. Images with 16 bits per channel take twice as much per pixel, so
// they are limited to 20 megapixels.
const MaxDecodedBytes = 160_000_000

// BigPixels is the largest photo decoded at all. Phones now take 108-megapixel photos (12000 × 9000),
// over MaxPixels. A JPEG up to this size is decoded too, but only one at a time, and only on a machine
// with at least 2 GB of memory: the bound is then on what one such photo takes, not several. Other
// formats keep MaxPixels: a 16-bit PNG of this size would take twice as much.
const BigPixels = 120_000_000

// bigDecodedBytes bounds that one photo: 120 megapixels of 8-bit colour at three bytes a pixel.
const bigDecodedBytes = 400_000_000

// The limits as the decoder uses them: tests make them small rather than build huge images.
var (
	pixelLimit, byteLimit       = int64(MaxPixels), int64(MaxDecodedBytes)
	bigPixelLimit, bigByteLimit = int64(BigPixels), int64(bigDecodedBytes)
	bigAllowed                  = func() bool { return machine.Memory() >= 2<<30 }
	bigLane                     = make(chan struct{}, 1) // one big photo in memory at a time
	whileBig                    func()                   // for tests: runs while one is decoded
)

// bytesPerPixel is what Go's decoders allocate per pixel for an image of
// this colour model; unknown models are assumed to be 8-bit with alpha.
func bytesPerPixel(m color.Model) int64 {
	switch m {
	case color.RGBA64Model, color.NRGBA64Model:
		return 8
	case color.RGBAModel, color.NRGBAModel, color.CMYKModel, color.NYCbCrAModel:
		return 4
	case color.YCbCrModel:
		return 3 // 4:4:4 at most
	case color.Gray16Model, color.Alpha16Model:
		return 2
	case color.GrayModel, color.AlphaModel:
		return 1
	}
	if _, ok := m.(color.Palette); ok {
		return 1
	}
	return 4
}

// Sizes are the thumbnail edge lengths (the longest side) that can be asked for.
var Sizes = []int{256, 512, 768, 1024, 2048}

func ValidSize(n int) bool {
	for _, s := range Sizes {
		if s == n {
			return true
		}
	}
	return false
}

// Service generates thumbnails, a few at a time, and caches them on disk.
type Service struct {
	dir    string
	at     *lanes        // the places work is done in
	inside chan struct{} // the places for pictures taken out of files (inside.go)
	log    *slog.Logger

	// Listings holds recent archive listings: a solid archive takes as long to
	// list as to unpack, and people go back to the same ones.
	Listings *ListingCache

	// The programs that make pictures of videos and PDFs, where installed (K115, frame.go), or fetched
	// (K1717): they may come after the start.
	framers atomic.Pointer[framers]
	// How much memory each of them may take: a file can be made to have them take all there is.
	programMemory int64

	// Of which files they made no picture, and when: such a file is not tried again for everyone who asks.
	noFrameMu sync.Mutex
	noFrame   map[string]time.Time
	framing   map[string]chan struct{} // whose picture is being drawn right now

	from     atomic.Pointer[[]string] // where pictures were before, and some still are (fetch.go)
	fetching sync.Mutex

	// Full says why nothing more may be put on the disk, nil while there is room. No quota counts previews (ADR 0008),
	// so for those people send this is the limit.
	Full func() error
}

// New returns a service caching in dir. workers bounds concurrent decodes.
func New(dir string, workers int, log *slog.Logger) *Service {
	s := &Service{dir: dir, at: newLanes(max(1, workers)), inside: make(chan struct{}, insideAtOnce), log: log, Listings: newListingCache(64), programMemory: machine.Share(workers)}
	f := findFramers()
	s.framers.Store(&f)
	return s
}

// Limit waits for one of the service's worker slots, so that CPU-heavy work
// on untrusted files (decoding, listing archives) is done a few at a time.
// Call the returned function when done.
func (s *Service) Limit(ctx context.Context) (func(), error) {
	return s.at.take(ctx, ctx.Value(aheadKey{}) != nil)
}

type aheadKey struct{}

// Ahead marks work nobody is waiting for: it lets those who are go first (lanes).
func Ahead(ctx context.Context) context.Context { return context.WithValue(ctx, aheadKey{}, true) }

// PreparesAtOnce is how many pictures may be prepared ahead at the same time.
func (s *Service) PreparesAtOnce() int { return s.at.mostAhead }

// Cached is the picture of key in this size if it was made before: the file itself is not needed then.
func (s *Service) Cached(key string, size int) (string, bool) {
	if !ValidSize(size) || key == "" || strings.ContainsAny(key, `/\.`) {
		return "", false
	}
	p := s.cachePath(key, size)
	return p, s.has(p)
}

// Ready is Cached, or made now out of a larger picture of the same content: for this the file itself is not needed either, and the disk
// it lies on may go on sleeping.
func (s *Service) Ready(ctx context.Context, key string, size int) (string, bool) {
	path, ok := s.Cached(key, size)
	if ok || path == "" || !slices.ContainsFunc(Sizes, func(larger int) bool { return larger > size && s.has(s.cachePath(key, larger)) }) {
		return path, ok
	}
	release, err := s.Limit(ctx)
	if err != nil {
		return "", false
	}
	defer release()
	if isFile(path) { // another request made it while this one waited
		return path, true
	}
	made, ok := s.fromLarger(ctx, key, size)
	return path, ok && s.save(path, made) == nil
}

func (s *Service) cachePath(key string, size int) string {
	return filepath.Join(s.dir, key+"-"+strconv.Itoa(size)+".jpg")
}

// Thumbnail returns the path of a cached JPEG of src with its longest side
// at most size, creating it if needed. key identifies the content: when the
// content changes the key must too. Keys must be file-name safe.
func (s *Service) Thumbnail(ctx context.Context, key string, size int, src io.ReadSeeker) (string, error) {
	if !ValidSize(size) || key == "" || strings.ContainsAny(key, `/\.`) {
		return "", ErrUnsupported
	}
	path := s.cachePath(key, size)
	if s.has(path) {
		return path, nil
	}
	release, err := s.Limit(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	if isFile(path) { // another request made it while we waited
		return path, nil
	}
	if made, ok := s.fromLarger(ctx, key, size); ok {
		if err := s.save(path, made); err != nil {
			return "", err
		}
		return path, nil
	}
	data, err := render(ctx, src, size)
	if err != nil {
		// A video or a PDF: the server cannot read those, and its pictures came from a phone or a
		// browser, perhaps from before this size existed. Made from the biggest of them.
		if ctx.Err() == nil {
			if made, ok := s.fromStored(ctx, key, size); ok {
				data, err = made, nil
			}
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if !errors.Is(err, ErrUnsupported) && !errors.Is(err, ErrTooLarge) {
			s.log.Warn("thumbnail failed", "key", key, "err", err)
			return "", ErrUnsupported
		}
		return "", err
	}
	if err := s.save(path, data); err != nil {
		return "", err
	}
	return path, nil
}

// jpegQuality: a small picture in a list hides its artefacts, a big one on a sharp screen does not.
func jpegQuality(size int) int {
	if size >= 512 {
		return 85
	}
	return 80
}

// fromStored makes a size from the biggest picture of this content that is kept.
func (s *Service) fromStored(ctx context.Context, key string, size int) ([]byte, bool) {
	for i := len(Sizes) - 1; i >= 0; i-- {
		have, err := s.read(s.cachePath(key, Sizes[i]))
		if err != nil {
			continue
		}
		data, err := render(ctx, bytes.NewReader(have), size)
		return data, err == nil
	}
	return nil, false
}

// MaxBrowserThumbnail and maxBrowserEdge limit a thumbnail sent by a browser.
const (
	MaxBrowserThumbnail = 2 << 20
	maxBrowserEdge      = 2048
)

// StoreThumbnail caches a picture a browser made of a file the server cannot
// read itself (a video frame, a PDF's first page). It comes from a client, so
// it is treated like any other untrusted file: only JPEG, limited in size,
// and decoded and encoded again, so nothing but pixels is kept.
func (s *Service) StoreThumbnail(ctx context.Context, key string, data []byte) error {
	if key == "" || strings.ContainsAny(key, `/\.`) || len(data) > MaxBrowserThumbnail {
		return ErrUnsupported
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "jpeg" || cfg.Width <= 0 || cfg.Height <= 0 || max(cfg.Width, cfg.Height) > maxBrowserEdge {
		return ErrUnsupported
	}
	if s.Full != nil {
		if err := s.Full(); err != nil {
			return err
		}
	}
	release, err := s.Limit(ctx)
	if err != nil {
		return err
	}
	defer release()
	for _, size := range Sizes {
		out, err := render(ctx, bytes.NewReader(data), size)
		if err != nil {
			return ErrUnsupported
		}
		if err := s.save(s.cachePath(key, size), out); err != nil {
			return err
		}
	}
	return nil
}

// HasThumbnail reports whether a picture is kept for key already.
func (s *Service) HasThumbnail(key string) bool {
	return s.has(s.cachePath(key, Sizes[0]))
}

// save writes a finished thumbnail in one step.
func (s *Service) save(path string, data []byte) error {
	if err := disks.MakeFolder(s.dir); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Forget removes the thumbnails of a file now: one deleted for good must not stay
// as a picture until the next Cleanup.
func (s *Service) Forget(ids ...string) {
	gone := make(map[string]bool, len(ids))
	for _, id := range ids {
		gone[id] = true
	}
	s.fetching.Lock() // none comes back from where it was before
	defer s.fetching.Unlock()
	dirs := []string{s.dir}
	if from := s.from.Load(); from != nil {
		dirs = append(dirs, *from...)
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir) // once for all of them: it can hold a hundred thousand
		if err != nil {
			continue
		}
		for _, e := range entries {
			if id, _, ok := strings.Cut(e.Name(), "-"); ok && gone[id] {
				os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// Cleanup removes cached thumbnails of files that are gone or have changed
// since. current returns a node's current revision.
func (s *Service) Cleanup(current func(id string) (rev int64, ok bool)) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		path := filepath.Join(s.dir, name)
		if strings.HasPrefix(name, ".tmp-") {
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > time.Hour {
				os.Remove(path)
			}
			continue
		}
		parts := strings.Split(strings.TrimSuffix(name, ".jpg"), "-") // id-rev-size
		if len(parts) != 3 {
			continue
		}
		rev, err := strconv.ParseInt(parts[1], 10, 64)
		if cur, ok := current(parts[0]); err != nil || !ok || cur != rev {
			os.Remove(path)
		}
	}
}

// decodeUpright decodes src within the limits and applies its EXIF orientation at the end, through
// the returned value. Decoders are written for trusted data; a malformed file must not take the
// server down. done, never nil, is for when the picture is let go: a big one has the only place there
// is for such, for as long as it is in memory.
func decodeUpright(ctx context.Context, src io.ReadSeeker) (img image.Image, orientation int, done func(), err error) {
	done = func() {}
	defer func() {
		if r := recover(); r != nil {
			img, err = nil, fmt.Errorf("decoder panic: %v", r)
		}
		if err != nil {
			done()
			done = func() {}
		}
	}()
	cfg, format, err := image.DecodeConfig(src)
	if err != nil {
		return nil, 0, done, ErrUnsupported
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, 0, done, ErrUnsupported
	}
	if int64(cfg.Width) > math.MaxInt64/int64(cfg.Height) {
		return nil, 0, done, ErrTooLarge
	}
	px := int64(cfg.Width) * int64(cfg.Height)
	// Refuse dimensions over the pixel cap before scanning JPEG markers, so an oversized
	// file with no SOS cannot tie up a worker reading megabytes of padding.
	if px > pixelLimit && (format != "jpeg" || px > bigPixelLimit || !bigAllowed()) {
		return nil, 0, done, ErrTooLarge
	}
	var need int64
	var hdr jpegHeader
	orientation = 1
	if format == "jpeg" {
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			return nil, 0, done, err
		}
		hdr, err = scanJPEGHeader(ctx, src)
		if err != nil {
			return nil, 0, done, err
		}
		if !hdr.sawSOS {
			return nil, 0, done, ErrUnsupported
		}
		orientation = hdr.orientation
		need = hdr.decodeBytes(cfg.Width, cfg.Height)
	}
	if need == 0 {
		bpp := bytesPerPixel(cfg.ColorModel)
		if px > math.MaxInt64/bpp {
			return nil, 0, done, ErrTooLarge
		}
		need = px * bpp
	}
	big := false
	activeLimit := byteLimit
	if px > pixelLimit || need > byteLimit {
		if format != "jpeg" || px > bigPixelLimit || need > bigByteLimit || !bigAllowed() {
			return nil, 0, done, ErrTooLarge
		}
		big = true
		activeLimit = bigByteLimit
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, 0, done, err
	}
	if big {
		select {
		case bigLane <- struct{}{}:
			done = func() { <-bigLane }
		case <-ctx.Done():
			return nil, 0, done, ctx.Err()
		}
		if whileBig != nil {
			whileBig()
		}
	}
	guard := &decodeGuard{ctx: ctx, until: time.Now().Add(decodeTime), r: src, jpeg: format == "jpeg"}
	guard.narrow = guard.jpeg && hdr.comps == 3 && !hdr.isRGB() && need+px*4 > activeLimit
	img, _, err = image.Decode(guard)
	if err != nil {
		if guard.tripped {
			return nil, 0, done, ErrTooLarge
		}
		return nil, 0, done, ErrUnsupported
	}
	if img.Bounds().Empty() { // a GIF's first picture has a size of its own, which can be nothing
		return nil, 0, done, ErrUnsupported
	}
	if clear, ok := img.(*image.NRGBA); ok {
		img = multiplied(clear)
	}
	return img, orientation, done, nil
}

// multiplied turns a picture with transparency into the kind that is made smaller by averaging: what is clear
// must not colour what is beside it. In place, as a second copy could be as big as all that is allowed.
func multiplied(m *image.NRGBA) *image.RGBA {
	for i := 0; i+3 < len(m.Pix); i += 4 {
		if a := uint32(m.Pix[i+3]) * 0x101; a != 0xffff {
			for c := range 3 { // as image/draw does it
				m.Pix[i+c] = uint8(uint32(m.Pix[i+c]) * a / 0xff >> 8)
			}
		}
	}
	return &image.RGBA{Pix: m.Pix, Stride: m.Stride, Rect: m.Rect}
}

// scaled fits img in size×size, over white: JPEG has no transparency.
func scaled(img image.Image, size int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if longest := max(w, h); longest > size {
		nw, nh = max(1, w*size/longest), max(1, h*size/longest)
	}
	if small := shrink(img, nw, nh); small != nil {
		return small
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	xdraw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, xdraw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
	return dst
}

func encoded(img image.Image, size int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality(size)}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// render decodes src, scales it to fit size×size, applies the EXIF orientation and encodes a JPEG.
func render(ctx context.Context, src io.ReadSeeker, size int) (out []byte, err error) {
	img, orientation, done, err := decodeUpright(ctx, src)
	if err != nil {
		return nil, err
	}
	defer done()
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("decoder panic: %v", r)
		}
	}()
	return encoded(orient(scaled(img, size), orientation), size)
}

// Prepared are the sizes made ahead, for the grid and for the viewer: looking at a picture should never
// wait for it to be made.
var Prepared = []int{GridSize, 2048}

// GridSize is the one size of the grids, for any number of columns: changing them fetches nothing.
const GridSize = 768

// Prepare makes the Prepared sizes of src from one decode, and answers its Thumbhash. Nothing is made
// twice. For what the server cannot read it uses a picture a client sent, and without one answers
// ErrUnsupported.
func (s *Service) Prepare(ctx context.Context, key string, src io.ReadSeeker) (hash []byte, err error) {
	if key == "" || strings.ContainsAny(key, `/\.`) {
		return nil, ErrUnsupported
	}
	release, err := s.Limit(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	defer func() {
		if r := recover(); r != nil {
			hash, err = nil, fmt.Errorf("decoder panic: %v", r)
		}
	}()
	var big image.Image
	if s.has(s.cachePath(key, 2048)) && s.has(s.cachePath(key, GridSize)) {
		// Only the small picture of it is missing.
		f, err := os.Open(s.cachePath(key, GridSize))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		img, _, done, err := decodeUpright(ctx, f)
		if err != nil {
			return nil, err
		}
		defer done()
		return Thumbhash(scaled(img, 64)), nil
	}
	img, orientation, done, err := decodeUpright(ctx, src)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// A video or a PDF: from the biggest picture a client sent, if any.
		stored, ok := s.biggestStored(key)
		if !ok {
			return nil, err
		}
		if img, orientation, done, err = decodeUpright(ctx, bytes.NewReader(stored)); err != nil {
			return nil, err
		}
	}
	big = func() image.Image {
		defer done()
		return orient(scaled(img, 2048), orientation)
	}()
	img = nil
	small := scaled(big, GridSize)
	for _, one := range []struct {
		size int
		img  image.Image
	}{{2048, big}, {GridSize, small}} {
		if s.has(s.cachePath(key, one.size)) {
			continue
		}
		data, err := encoded(one.img, one.size)
		if err != nil {
			return nil, err
		}
		if err := s.save(s.cachePath(key, one.size), data); err != nil {
			return nil, err
		}
	}
	return Thumbhash(scaled(small, 64)), nil
}

func (s *Service) biggestStored(key string) ([]byte, bool) {
	for i := len(Sizes) - 1; i >= 0; i-- {
		if have, err := s.read(s.cachePath(key, Sizes[i])); err == nil {
			return have, true
		}
	}
	return nil, false
}

// fromLarger makes a size out of a larger one already made: far quicker than the original.
func (s *Service) fromLarger(ctx context.Context, key string, size int) ([]byte, bool) {
	for i := range Sizes { // the smallest that is larger: the least to read
		if Sizes[i] <= size {
			continue
		}
		have, err := s.read(s.cachePath(key, Sizes[i]))
		if err != nil {
			continue
		}
		data, err := render(ctx, bytes.NewReader(have), size)
		return data, err == nil
	}
	return nil, false
}
