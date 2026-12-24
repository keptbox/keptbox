package drive

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"regexp"
	"strconv"
)

// A motion photo is a picture with a short film inside the same file. Phones write it in three ways: after a JPEG's
// picture, with its length told in the XMP (Google, Xiaomi and newer Samsung phones); in the list Samsung keeps at the
// end of a JPEG; and in a box of its own in a HEIC. Nothing the file says is believed before a film stands there.

// ErrNotMotion: the file holds no film beside its picture.
var ErrNotMotion = errors.New("this photo has no film in it")

const (
	motionHead = 1 << 20 // how far in the XMP is looked for: it comes with the EXIF, before the picture
	motionTail = 1 << 16 // more than Samsung's list ever is
	minFilm    = 256
)

// Motion finds the film inside a picture of size bytes: where it begins, and how long it is.
func Motion(f io.ReaderAt, size int64) (at, length int64, err error) {
	head := make([]byte, min(size, motionHead))
	if _, err := f.ReadAt(head, 0); err != nil && !errors.Is(err, io.EOF) {
		return 0, 0, err
	}
	isFilm := func(at, length int64) bool {
		if at <= 0 || length < minFilm || at > size-length {
			return false
		}
		var b [8]byte
		_, err := f.ReadAt(b[:], at)
		return err == nil && string(b[4:]) == "ftyp" && int64(binary.BigEndian.Uint32(b[:])) <= length
	}
	switch {
	case bytes.HasPrefix(head, []byte{0xff, 0xd8}):
		for _, back := range xmpFilms(head) {
			if at = size - back.fromEnd; isFilm(at, back.length) {
				return at, back.length, nil
			}
		}
		if at, length = samsungFilm(f, size); isFilm(at, length) {
			return at, length, nil
		}
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		if at, length = boxedFilm(f, size); isFilm(at, length) {
			return at, length, nil
		}
	}
	return 0, 0, ErrNotMotion
}

type xmpFilm struct{ fromEnd, length int64 }

var (
	microOffset = regexp.MustCompile(`MicroVideoOffset(?:="|>)(\d{1,12})`)
	xmpItem     = regexp.MustCompile(`<[A-Za-z]*:?Item\b[^>]*>`)
	itemLength  = regexp.MustCompile(`Length="(\d{1,12})"`)
	itemPadding = regexp.MustCompile(`Padding="(\d{1,12})"`)
	itemMotion  = regexp.MustCompile(`Semantic="MotionPhoto"`)
)

// xmpFilms are the places the XMP names. The older way tells how far from the end the film begins, the newer one the
// length of each thing in the file, in order.
func xmpFilms(head []byte) []xmpFilm {
	var out []xmpFilm
	number := func(b []byte) int64 {
		n, _ := strconv.ParseInt(string(b), 10, 64)
		return n
	}
	if items := xmpItem.FindAll(head, 64); items != nil {
		var after int64 // what lies behind the film
		for i := len(items) - 1; i >= 0; i-- {
			var length, padding int64
			if m := itemLength.FindSubmatch(items[i]); m != nil {
				length = number(m[1])
			}
			if m := itemPadding.FindSubmatch(items[i]); m != nil {
				padding = number(m[1])
			}
			if itemMotion.Match(items[i]) {
				out = append(out, xmpFilm{after + padding + length, length})
				break
			}
			after += length + padding
		}
	}
	if m := microOffset.FindSubmatch(head); m != nil {
		n := number(m[1])
		out = append(out, xmpFilm{n, n})
	}
	return out
}

// samsungFilm reads the list at the end: "SEFH", how many, each with how far before the list it begins and how long it
// is; then the list's own length and "SEFT".
func samsungFilm(f io.ReaderAt, size int64) (at, length int64) {
	n := min(size, motionTail)
	tail := make([]byte, n)
	if _, err := f.ReadAt(tail, size-n); err != nil && !errors.Is(err, io.EOF) {
		return 0, 0
	}
	if n < 20 || string(tail[n-4:]) != "SEFT" {
		return 0, 0
	}
	list := int64(binary.LittleEndian.Uint32(tail[n-8:]))
	from := n - 8 - list
	if list < 12 || from < 0 || string(tail[from:from+4]) != "SEFH" {
		return 0, 0
	}
	const name = "MotionPhoto_Data"
	start := size - n + from // where the list is in the file
	for i, count := int64(0), int64(binary.LittleEndian.Uint32(tail[from+8:])); i < count && 12+(i+1)*12 <= list; i++ {
		e := tail[from+12+i*12:]
		back, long := int64(binary.LittleEndian.Uint32(e[4:])), int64(binary.LittleEndian.Uint32(e[8:]))
		head := int64(8 + len(name))
		if back > start || long <= head {
			continue
		}
		b := make([]byte, head)
		if _, err := f.ReadAt(b, start-back); err != nil || string(b[8:]) != name {
			continue
		}
		return start - back + head, long - head
	}
	return 0, 0
}

// boxedFilm walks a HEIC's own boxes, skipping each by its size, to the one that holds a film.
func boxedFilm(f io.ReaderAt, size int64) (at, length int64) {
	for range 64 {
		var b [16]byte
		if at+8 > size {
			return 0, 0
		}
		if _, err := f.ReadAt(b[:], at); err != nil && !errors.Is(err, io.EOF) {
			return 0, 0
		}
		long, head := int64(binary.BigEndian.Uint32(b[:])), int64(8)
		switch long {
		case 0:
			long = size - at
		case 1:
			long, head = int64(binary.BigEndian.Uint64(b[8:])), 16
		}
		if long < head || long > size-at {
			return 0, 0
		}
		if string(b[4:8]) == "mpvd" {
			return at + head, long - head
		}
		at += long
	}
	return 0, 0
}
