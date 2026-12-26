package drive

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strings"
	"unicode"

	"github.com/keptbox/keptbox/server/internal/tags"
)

// PhotoDetails is what a photo, a video or a song says about itself, for its info panel. Every field may be missing:
// anyone can upload anything, and what makes no sense is left out.
type PhotoDetails struct {
	TakenAt       *int64   `json:"taken_at,omitempty"` // Unix milliseconds; a photo's camera clock read as UTC
	Width         int      `json:"width,omitempty"`    // as it is shown: turned when the file says it is turned
	Height        int      `json:"height,omitempty"`
	Make          string   `json:"make,omitempty"`
	Model         string   `json:"model,omitempty"`
	Lens          string   `json:"lens,omitempty"`
	ISO           int      `json:"iso,omitempty"`
	FNumber       float64  `json:"f_number,omitempty"`
	Exposure      float64  `json:"exposure_time,omitempty"` // seconds
	FocalLength   float64  `json:"focal_length,omitempty"`  // millimetres
	FocalLength35 int      `json:"focal_length_35mm,omitempty"`
	Lat           *float64 `json:"lat,omitempty"`
	Lon           *float64 `json:"lon,omitempty"`
	DurationMs    int64    `json:"duration_ms,omitempty"`
	Text          string   `json:"text,omitempty"` // read in the picture (ADR 0071)

	Sound *tags.Sound `json:"sound,omitempty"` // of a song: how it is written down
}

// detailsLimit is how far into a file its details are looked for: EXIF and a JPEG's size come before the
// picture, and a video's boxes are skipped by their sizes, never read whole.
const detailsLimit = 16 << 20

// Details reads what n's open file says about itself; what the background work already found (the date in
// a name, a HEIC's date) fills what the file itself does not say here.
func (d *Drive) Details(ctx context.Context, f io.ReadSeeker, n Node) (PhotoDetails, error) {
	var out PhotoDetails
	if n.IsDir() {
		return out, nil
	}
	if n.isSong() {
		if sound := tags.SoundOf(f); sound.Format != "" {
			out.Sound = &sound
		}
		return out, nil
	}
	out = readDetails(f, n) // only what its first bytes say it is is read: a JPEG, a PNG, an MP4 or QuickTime video
	var taken, dur sql.NullInt64
	var lat, lon sql.NullFloat64
	err := d.db.QueryRowContext(ctx, `SELECT taken_at, lat, lon, duration_ms FROM photo_facts WHERE node_id = ? AND rev = ?`,
		n.ID, n.Rev).Scan(&taken, &lat, &lon, &dur)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PhotoDetails{}, err
	}
	if out.TakenAt == nil && taken.Valid {
		out.TakenAt = &taken.Int64
	}
	if out.Lat == nil && lat.Valid && lon.Valid {
		out.Lat, out.Lon = &lat.Float64, &lon.Float64
	}
	if out.DurationMs == 0 && dur.Valid && dur.Int64 > 0 {
		out.DurationMs = dur.Int64
	}
	if out.Text, err = d.photoText(ctx, n); err != nil {
		return PhotoDetails{}, err
	}
	return out, nil
}

func readDetails(f io.ReadSeeker, n Node) PhotoDetails {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return PhotoDetails{}
	}
	var head [8]byte
	got, _ := io.ReadFull(f, head[:])
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return PhotoDetails{}
	}
	switch {
	case got >= 2 && head[0] == 0xff && head[1] == 0xd8:
		return jpegDetails(io.LimitReader(f, detailsLimit))
	case got == 8 && string(head[:]) == "\x89PNG\r\n\x1a\n":
		return pngDetails(io.LimitReader(f, 64))
	case isVideoHeader(n):
		return videoDetails(f, n.Size)
	}
	return PhotoDetails{}
}

// jpegDetails walks a JPEG's segments up to the picture: the EXIF block, and the frame that says its size.
func jpegDetails(r io.Reader) PhotoDetails {
	var out PhotoDetails
	br := bufio.NewReader(r)
	if _, err := br.Discard(2); err != nil {
		return out
	}
	var exif []byte
	w, h := 0, 0
	for range 1000 {
		var mark [4]byte
		if _, err := io.ReadFull(br, mark[:]); err != nil || mark[0] != 0xff || mark[1] == 0xda || mark[1] == 0xd9 {
			break
		}
		n := int(binary.BigEndian.Uint16(mark[2:])) - 2
		if n < 0 {
			break
		}
		kind := mark[1]
		isFrame := kind >= 0xc0 && kind <= 0xcf && kind != 0xc4 && kind != 0xc8 && kind != 0xcc
		if (kind == 0xe1 && exif == nil) || (isFrame && w == 0) {
			seg := make([]byte, n)
			if _, err := io.ReadFull(br, seg); err != nil {
				break
			}
			if kind == 0xe1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
				exif = seg[6:]
			}
			if isFrame && len(seg) >= 5 {
				h, w = int(binary.BigEndian.Uint16(seg[1:])), int(binary.BigEndian.Uint16(seg[3:]))
			}
			if exif != nil && w != 0 {
				break
			}
			continue
		}
		if _, err := br.Discard(n); err != nil {
			break
		}
	}
	turned := false
	if exif != nil {
		out, turned = exifDetails(exif)
	}
	if w > 0 && h > 0 {
		out.Width, out.Height = w, h // the frame is the picture itself: it wins over what EXIF says
		if turned {
			out.Width, out.Height = h, w
		}
	}
	return out
}

// exifDetails reads the camera's facts from an EXIF block, and whether the picture is shown turned a quarter.
func exifDetails(b []byte) (PhotoDetails, bool) {
	facts := parseExif(b)
	var out PhotoDetails
	if !facts.taken.IsZero() {
		ms := facts.taken.UnixMilli()
		out.TakenAt = &ms
	}
	if facts.hasPlace {
		lat, lon := facts.lat, facts.lon
		out.Lat, out.Lon = &lat, &lon
	}
	if len(b) < 8 {
		return out, false
	}
	t := tiff{b: b}
	switch string(b[:2]) {
	case "II":
		t.bo = binary.LittleEndian
	case "MM":
		t.bo = binary.BigEndian
	default:
		return out, false
	}
	top := t.ifd(t.bo.Uint32(b[4:]))
	at, ok := top[0x8769]
	sub := t.ifd(t.pointer(at, ok))
	get := func(dir map[uint16]tiffEntry, id uint16) (tiffEntry, bool) { e, ok := dir[id]; return e, ok }
	out.Make = cleanText(t.text(get(top, 0x010f)))
	out.Model = cleanText(t.text(get(top, 0x0110)))
	out.Lens = cleanText(t.text(get(sub, 0xa434)))
	if iso := t.number(get(sub, 0x8827)); iso > 0 && iso < 10_000_000 {
		out.ISO = int(iso)
	}
	if f := t.rational(get(sub, 0x829d)); f >= 0.5 && f <= 1000 {
		out.FNumber = math.Round(f*100) / 100
	}
	if e := t.rational(get(sub, 0x829a)); e > 0 && e <= 24*3600 {
		out.Exposure = e
	}
	if fl := t.rational(get(sub, 0x920a)); fl > 0 && fl <= 100_000 {
		out.FocalLength = math.Round(fl*100) / 100
	}
	if fl := t.number(get(sub, 0xa405)); fl > 0 && fl <= 100_000 {
		out.FocalLength35 = int(fl)
	}
	w, h := t.number(get(sub, 0xa002)), t.number(get(sub, 0xa003))
	turned := false
	switch t.number(get(top, 0x0112)) {
	case 5, 6, 7, 8:
		turned = true
	}
	if w > 0 && h > 0 && w <= 1_000_000 && h <= 1_000_000 {
		out.Width, out.Height = int(w), int(h)
		if turned {
			out.Width, out.Height = int(h), int(w)
		}
	}
	return out, turned
}

// number reads the first value of a short or a long; 0 for anything else.
func (t tiff) number(e tiffEntry, ok bool) uint32 {
	switch {
	case !ok || e.count == 0:
		return 0
	case e.kind == 3:
		return uint32(t.bo.Uint16(t.b[e.at:]))
	case e.kind == 4:
		return t.bo.Uint32(t.b[e.at:])
	}
	return 0
}

// rational reads the first value of an unsigned rational; 0 when it divides by nothing or is not one.
func (t tiff) rational(e tiffEntry, ok bool) float64 {
	if !ok || e.kind != 5 || e.count == 0 {
		return 0
	}
	num, den := t.bo.Uint32(t.b[e.at:]), t.bo.Uint32(t.b[e.at+4:])
	if den == 0 {
		return 0
	}
	return float64(num) / float64(den)
}

// cleanText keeps a camera's name readable: printable characters only, at most 64 of them.
func cleanText(s string) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == 64 {
			break
		}
		if unicode.IsPrint(r) {
			b.WriteRune(r)
			n++
		}
	}
	return strings.TrimSpace(b.String())
}

// pngDetails reads a PNG's size from its header, the first chunk.
func pngDetails(r io.Reader) PhotoDetails {
	var b [24]byte
	if _, err := io.ReadFull(r, b[:]); err != nil || string(b[12:16]) != "IHDR" {
		return PhotoDetails{}
	}
	w, h := binary.BigEndian.Uint32(b[16:]), binary.BigEndian.Uint32(b[20:])
	if w == 0 || h == 0 || w > 1_000_000 || h > 1_000_000 {
		return PhotoDetails{}
	}
	return PhotoDetails{Width: int(w), Height: int(h)}
}

// videoDetails reads how long a video runs, when it was made and its picture's size, from the track that has
// one (moov/trak/tkhd); a phone's upright video is stored on its side with a turn in the track's matrix.
func videoDetails(r io.ReadSeeker, size int64) PhotoDetails {
	var out PhotoDetails
	dur, made := videoHeader(r, size)
	out.DurationMs = dur
	if made > 0 {
		out.TakenAt = &made
	}
	moov, moovEnd, ok := findBox(r, 0, size, "moov")
	if !ok {
		return out
	}
	at := moov
	for range 64 {
		trak, trakEnd, ok := findBox(r, at, moovEnd, "trak")
		if !ok {
			break
		}
		at = trakEnd
		tkhd, tkhdEnd, ok := findBox(r, trak, trakEnd, "tkhd")
		if !ok {
			continue
		}
		var b [96]byte
		n := min(int64(len(b)), tkhdEnd-tkhd)
		if _, err := r.Seek(tkhd, io.SeekStart); err != nil {
			break
		}
		if _, err := io.ReadFull(r, b[:n]); err != nil {
			break
		}
		matrix, wAt := 40, 76
		if b[0] == 1 {
			matrix, wAt = 52, 88
		}
		if n < int64(wAt+8) {
			continue
		}
		w, h := binary.BigEndian.Uint32(b[wAt:])>>16, binary.BigEndian.Uint32(b[wAt+4:])>>16
		if w == 0 || h == 0 || w > 32_768 || h > 32_768 { // past 32K a side is no camera's
			continue
		}
		a, c := int32(binary.BigEndian.Uint32(b[matrix:])), int32(binary.BigEndian.Uint32(b[matrix+4:]))
		if a == 0 && (c == 0x10000 || c == -0x10000) {
			w, h = h, w
		}
		out.Width, out.Height = int(w), int(h)
		break
	}
	return out
}
