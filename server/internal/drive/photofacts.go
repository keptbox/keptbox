package drive

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"time"
)

// photoFacts is what a JPEG says about itself.
type photoFacts struct {
	taken    time.Time // the camera's clock, as if it were UTC: EXIF names no time zone
	lat, lon float64
	hasPlace bool
	duration int64 // milliseconds, videos only
	made     int64 // Unix milliseconds, videos only
	sealed   bool  // the vault's: nothing is kept of it, not even the date in its name
}

// readPhotoFacts finds the EXIF block of a JPEG. Anyone can upload anything: every
// offset in it is checked, and what makes no sense is left out.
func readPhotoFacts(r io.Reader) photoFacts {
	br := bufio.NewReader(r)
	var head [2]byte
	if _, err := io.ReadFull(br, head[:]); err != nil || head != [2]byte{0xff, 0xd8} {
		return photoFacts{}
	}
	for {
		var mark [4]byte
		if _, err := io.ReadFull(br, mark[:]); err != nil || mark[0] != 0xff || mark[1] == 0xda {
			return photoFacts{}
		}
		n := int(binary.BigEndian.Uint16(mark[2:])) - 2
		if n < 0 {
			return photoFacts{}
		}
		if mark[1] != 0xe1 {
			if _, err := br.Discard(n); err != nil {
				return photoFacts{}
			}
			continue
		}
		seg := make([]byte, n)
		if _, err := io.ReadFull(br, seg); err != nil {
			return photoFacts{}
		}
		if len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return parseExif(seg[6:])
		}
	}
}

type tiffEntry struct{ kind, count, at uint32 } // at: where its value starts

type tiff struct {
	b  []byte
	bo binary.ByteOrder
}

var tiffSizes = map[uint32]uint32{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 7: 1, 9: 4, 10: 8}

// ifd reads a directory. A value that would run past the end is left out.
func (t tiff) ifd(off uint32) map[uint16]tiffEntry {
	out := map[uint16]tiffEntry{}
	if off < 8 || uint64(off)+2 > uint64(len(t.b)) {
		return out
	}
	count := uint64(t.bo.Uint16(t.b[off:]))
	for i := range count {
		e := uint64(off) + 2 + i*12
		if e+12 > uint64(len(t.b)) {
			break
		}
		kind, n := uint32(t.bo.Uint16(t.b[e+2:])), t.bo.Uint32(t.b[e+4:])
		size := uint64(tiffSizes[kind]) * uint64(n)
		if size == 0 {
			continue
		}
		at := e + 8
		if size > 4 {
			at = uint64(t.bo.Uint32(t.b[e+8:]))
		}
		if at+size > uint64(len(t.b)) {
			continue
		}
		out[t.bo.Uint16(t.b[e:])] = tiffEntry{kind, n, uint32(at)}
	}
	return out
}

func (t tiff) pointer(e tiffEntry, ok bool) uint32 {
	if !ok || e.kind != 4 {
		return 0
	}
	return t.bo.Uint32(t.b[e.at:])
}

func (t tiff) text(e tiffEntry, ok bool) string {
	if !ok || e.kind != 2 {
		return ""
	}
	return strings.TrimRight(string(t.b[e.at:e.at+e.count]), "\x00 ")
}

// degrees reads three rationals: degrees, minutes, seconds.
func (t tiff) degrees(e tiffEntry, ok bool) (float64, bool) {
	if !ok || e.kind != 5 || e.count != 3 {
		return 0, false
	}
	var parts [3]float64
	for i := range parts {
		p := e.at + uint32(i)*8
		num, den := t.bo.Uint32(t.b[p:]), t.bo.Uint32(t.b[p+4:])
		if den == 0 {
			return 0, false
		}
		parts[i] = float64(num) / float64(den)
	}
	return parts[0] + parts[1]/60 + parts[2]/3600, true
}

func parseExif(b []byte) photoFacts {
	var out photoFacts
	if len(b) < 8 {
		return out
	}
	t := tiff{b: b}
	switch string(b[:2]) {
	case "II":
		t.bo = binary.LittleEndian
	case "MM":
		t.bo = binary.BigEndian
	default:
		return out
	}
	if t.bo.Uint16(b[2:]) != 42 {
		return out
	}
	top := t.ifd(t.bo.Uint32(b[4:]))

	exifAt, hasExif := top[0x8769]
	sub := t.ifd(t.pointer(exifAt, hasExif))
	for _, tag := range []struct {
		dir map[uint16]tiffEntry
		id  uint16
	}{{sub, 0x9003}, {sub, 0x9004}, {top, 0x0132}} {
		e, ok := tag.dir[tag.id]
		when, err := time.Parse("2006:01:02 15:04:05", t.text(e, ok))
		if err == nil && when.Year() >= 1900 && when.Year() < 2200 {
			out.taken = when
			break
		}
	}

	gpsAt, hasGPS := top[0x8825]
	gps := t.ifd(t.pointer(gpsAt, hasGPS))
	latE, okLat := gps[2]
	lonE, okLon := gps[4]
	lat, okLat := t.degrees(latE, okLat)
	lon, okLon := t.degrees(lonE, okLon)
	if refE, ok := gps[1]; ok && t.text(refE, ok) == "S" {
		lat = -lat
	}
	if refE, ok := gps[3]; ok && t.text(refE, ok) == "W" {
		lon = -lon
	}
	// All zeros is a phone that had no fix, not a place in the sea.
	if okLat && okLon && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && (lat != 0 || lon != 0) {
		out.lat, out.lon, out.hasPlace = lat, lon, true
	}
	return out
}

// What waits for the background work, each from an index that holds only that.
var (
	photosWaiting = `SELECT ` + prefixed("n.", nodeCols) + `
			FROM nodes n WHERE n.kind = 'file' AND n.trashed_at IS NULL AND n.facts_rev <> n.rev AND n.category IN ('images', 'videos') AND n.id > ?
			ORDER BY n.id LIMIT 100`
	previewsWaiting = `SELECT ` + prefixed("n.", nodeCols) + `
		FROM photo_facts p CROSS JOIN nodes n
		WHERE n.id = p.node_id AND p.prepared_rev <> p.rev AND p.rev = n.rev AND n.kind = 'file' AND n.trashed_at IS NULL` + notVault("n.") + notInTrashedFolder("n.") + `
		ORDER BY p.taken_at IS NULL, p.taken_at DESC, n.mtime DESC LIMIT ?`
)

// IndexPhotos reads the EXIF of JPEGs, how long MP4 and QuickTime videos run, and the date in the
// name of any picture or video, for those that changed since they were last read, and returns how
// many it read. Those waiting are in an index of their own (ADR 0052): while files come in this runs every
// few seconds, and must not read through all that were read already.
func (d *Drive) IndexPhotos(ctx context.Context) (int, error) {
	done, after := 0, ""
	for {
		batch, err := scanNodes(d.db.QueryContext(ctx, photosWaiting, after))
		if err != nil {
			return done, err
		}
		if len(batch) == 0 {
			return done, nil
		}
		// Read first and written together: one write for a hundred, not a hundred, while others look.
		read := make([]photoFacts, 0, len(batch))
		nodes := make([]Node, 0, len(batch))
		for _, n := range batch {
			after = n.ID
			if err := ctx.Err(); err != nil {
				return done, err
			}
			in, err := d.InVault(ctx, n.OwnerID, n.ID)
			if errors.Is(err, ErrNotFound) {
				continue // inside a trashed folder: read when it comes back
			}
			if err != nil {
				return done, err
			}
			if in {
				// No date, place or length for the vault's pictures: Photos never shows them (K813).
				nodes, read = append(nodes, n), append(read, photoFacts{sealed: true})
				continue
			}
			f, _, err := d.Open(ctx, n.OwnerID, n.ID)
			if errors.Is(err, ErrNotFound) || errors.Is(err, ErrBusy) {
				continue // inside a trashed folder: read when it comes back. Or not now
			}
			var facts photoFacts
			if err == nil {
				if isVideoHeader(n) {
					facts.duration, facts.made = videoHeader(f, n.Size)
				} else {
					facts = readPhotoFacts(f)
				}
				f.Close()
			}
			nodes, read = append(nodes, n), append(read, facts)
		}
		tx, err := d.db.BeginTx(ctx, nil)
		if err != nil {
			return done, err
		}
		for i, n := range nodes {
			if err := storeFacts(ctx, tx, n, read[i]); err != nil {
				tx.Rollback()
				return done, err
			}
		}
		if err := tx.Commit(); err != nil {
			return done, err
		}
		done += len(nodes)
	}
}

func storeFacts(ctx context.Context, tx *sql.Tx, n Node, f photoFacts) error {
	var taken, day, lat, lon, dur any
	if !f.taken.IsZero() {
		taken, day = f.taken.UnixMilli(), int(f.taken.Month())*100+f.taken.Day()
	}
	if f.hasPlace {
		lat, lon = f.lat, f.lon
	}
	if f.duration > 0 {
		dur = f.duration
	}
	if f.made > 0 {
		taken = f.made // a video's, as the file says, in UTC
		made := time.UnixMilli(f.made).UTC()
		day = int(made.Month())*100 + made.Day() // On this day shows videos too (2026-11-12)
	}
	// With nothing inside the file, the date in its name, which is still when it was taken.
	if taken == nil && !f.sealed {
		if when, ok := takenFromName(n.Name, time.Now()); ok {
			taken = when.UnixMilli()
			day = int(when.Month())*100 + when.Day()
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO photo_facts (node_id, rev, taken_at, taken_day, lat, lon, duration_ms) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (node_id) DO UPDATE SET thumbhash = CASE WHEN photo_facts.rev = excluded.rev THEN photo_facts.thumbhash END, rev = excluded.rev, taken_at = excluded.taken_at, taken_day = excluded.taken_day, lat = excluded.lat, lon = excluded.lon, duration_ms = excluded.duration_ms`,
		n.ID, n.Rev, taken, day, lat, lon, dur); err != nil {
		return err
	}
	// Beside the file too: Photos' order is kept by an index, and what is read is no longer waiting.
	_, err := tx.ExecContext(ctx, `UPDATE nodes SET facts_rev = ?, taken_at = ? WHERE id = ?`, n.Rev, taken, n.ID)
	return err
}

// Memory is a photo taken on this day in an earlier year.
type Memory struct {
	Node    Node  `json:"node"`
	TakenAt int64 `json:"taken_at"`
}

// OnThisDay returns the user's photos and videos of a month and day from years before year,
// newest first.
func (d *Drive) OnThisDay(ctx context.Context, userID string, month, day, year, limit int) ([]Memory, error) {
	before := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	rows, err := d.db.QueryContext(ctx, mediaTree+`SELECT `+prefixed("n.", nodeCols)+`, p.taken_at
		FROM photo_facts p CROSS JOIN nodes n
		WHERE n.id = p.node_id AND n.parent_id IN (SELECT id FROM t) AND p.taken_day = ? AND p.taken_at < ? AND p.rev = n.rev AND n.trashed_at IS NULL
		ORDER BY p.taken_at DESC LIMIT ?`, userID, month*100+day, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Memory{}
	for rows.Next() {
		var m Memory
		var nn nullableNode
		if err := rows.Scan(append(nn.dest(), &m.TakenAt)...); err != nil {
			return nil, err
		}
		m.Node = *nn.node()
		out = append(out, m)
	}
	return out, rows.Err()
}

// PhotoPlace is a photo on the map.
type PhotoPlace struct {
	ID  string  `json:"id"`
	Rev int64   `json:"rev"`
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// PhotoPlaces returns where the user's photos were taken, the newest first (K914): a place's first photo is
// its newest, and opens first.
func (d *Drive) PhotoPlaces(ctx context.Context, userID string, limit int) ([]PhotoPlace, error) {
	rows, err := d.db.QueryContext(ctx, mediaTree+`SELECT n.id, n.rev, p.lat, p.lon
		FROM photo_facts p CROSS JOIN nodes n
		WHERE n.id = p.node_id AND n.parent_id IN (SELECT id FROM t) AND p.lat IS NOT NULL AND p.rev = n.rev AND n.trashed_at IS NULL
		ORDER BY p.taken_at IS NULL, p.taken_at DESC, n.mtime DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PhotoPlace{}
	for rows.Next() {
		var p PhotoPlace
		if err := rows.Scan(&p.ID, &p.Rev, &p.Lat, &p.Lon); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PhotosToPrepare answers pictures and videos whose previews have not been made ahead, the newest first:
// those are the ones people look at. CROSS JOIN keeps SQLite to starting from what waits, which has its own
// index, and not from every file.
func (d *Drive) PhotosToPrepare(ctx context.Context, limit int) ([]Node, error) {
	return scanNodes(d.db.QueryContext(ctx, previewsWaiting, limit))
}

// MarkPrepared notes that a revision's previews were made, or could not be, which is not tried again
// unless a client sends a picture of it.
func (d *Drive) MarkPrepared(ctx context.Context, n Node, thumbhash []byte) error {
	var hash any
	if len(thumbhash) > 0 {
		hash = base64.StdEncoding.EncodeToString(thumbhash)
	}
	_, err := d.db.ExecContext(ctx, `UPDATE photo_facts SET prepared_rev = ?, thumbhash = ? WHERE node_id = ? AND rev = ?`, n.Rev, hash, n.ID, n.Rev)
	return err
}

// PreviewArrived notes that a client sent a picture of something the server cannot read.
func (d *Drive) PreviewArrived(ctx context.Context, id string) error {
	_, err := d.db.ExecContext(ctx, `UPDATE photo_facts SET prepared_rev = 0 WHERE node_id = ?`, id)
	d.WakePreparing()
	return err
}

// WakePreparing says there may be something new to prepare. It never waits.
func (d *Drive) WakePreparing() {
	select {
	case d.prepare <- struct{}{}:
	default:
	}
}

// PreparingWakes tells when WakePreparing was called.
func (d *Drive) PreparingWakes() <-chan struct{} { return d.prepare }

// WakeFaces says previews were made, whose faces may be read now (ADR 0039).
func (d *Drive) WakeFaces() {
	select {
	case d.faces <- struct{}{}:
	default:
	}
}

// FacesWakes is where the faces' reading hears it.
func (d *Drive) FacesWakes() <-chan struct{} { return d.faces }
