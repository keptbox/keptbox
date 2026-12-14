package drive

import (
	"context"
	"database/sql"
	"encoding/binary"
	"io"
	"strings"
)

// videoDuration reads how long an MP4 or QuickTime file runs, from the movie header
// (moov/mvhd). The moov box may come after the media data: boxes are skipped by their
// sizes, never read whole. Anyone can upload anything, so every size is checked and a
// file that makes no sense gives 0.
func videoDuration(r io.ReadSeeker, size int64) int64 {
	ms, _ := videoHeader(r, size)
	return ms
}

// videoHeader reads how long a video runs and when it was made (Unix milliseconds, 0 if the file
// does not say or says nonsense: many tools leave it at zero, which means 1904).
func videoHeader(r io.ReadSeeker, size int64) (duration, made int64) {
	moov, moovEnd, ok := findBox(r, 0, size, "moov")
	if !ok {
		return 0, 0
	}
	mvhd, mvhdEnd, ok := findBox(r, moov, moovEnd, "mvhd")
	if !ok || mvhdEnd-mvhd < 20 {
		return 0, 0
	}
	var b [32]byte
	n := min(int64(len(b)), mvhdEnd-mvhd)
	if _, err := r.Seek(mvhd, io.SeekStart); err != nil {
		return 0, 0
	}
	if _, err := io.ReadFull(r, b[:n]); err != nil {
		return 0, 0
	}
	var scale, dur, created uint64
	switch b[0] { // version
	case 0:
		created = uint64(binary.BigEndian.Uint32(b[4:]))
		scale, dur = uint64(binary.BigEndian.Uint32(b[12:])), uint64(binary.BigEndian.Uint32(b[16:]))
	case 1:
		if n < 32 {
			return 0, 0
		}
		created = binary.BigEndian.Uint64(b[4:])
		scale, dur = uint64(binary.BigEndian.Uint32(b[20:])), binary.BigEndian.Uint64(b[24:])
	default:
		return 0, 0
	}
	// Seconds since 1904. Before 1990 is an unset clock; so is anything past the year 2100.
	const to1970 = 2082844800
	if created > to1970+631152000 && created < to1970+4102444800 {
		made = int64(created-to1970) * 1000
	}
	// 0xffffffff is "unknown"; a scale of 0 divides by nothing; past a week is nonsense.
	if scale == 0 || dur == 0 || dur == 0xffffffff || dur/scale > 7*24*3600 {
		return 0, made
	}
	return int64(dur * 1000 / scale), made
}

// findBox looks for a box of the given type among the boxes between from and to, and
// returns where its contents start and end.
func findBox(r io.ReadSeeker, from, to int64, kind string) (start, end int64, ok bool) {
	at := from
	for range 10000 {
		if to-at < 8 {
			return 0, 0, false
		}
		if _, err := r.Seek(at, io.SeekStart); err != nil {
			return 0, 0, false
		}
		var h [16]byte
		if _, err := io.ReadFull(r, h[:8]); err != nil {
			return 0, 0, false
		}
		boxSize, head := int64(binary.BigEndian.Uint32(h[:4])), int64(8)
		switch boxSize {
		case 0: // to the end of what holds it
			boxSize = to - at
		case 1: // a 64-bit size follows
			if _, err := io.ReadFull(r, h[8:16]); err != nil {
				return 0, 0, false
			}
			big := binary.BigEndian.Uint64(h[8:16])
			if big > uint64(to-at) {
				return 0, 0, false
			}
			boxSize, head = int64(big), 16
		}
		if boxSize < head || boxSize > to-at {
			return 0, 0, false
		}
		if string(h[4:8]) == kind {
			return at + head, at + boxSize, true
		}
		at += boxSize
	}
	return 0, 0, false
}

// isVideoHeader says whether a node may be read by videoDuration.
func isVideoHeader(n Node) bool {
	if n.Mime != nil && (*n.Mime == "video/mp4" || *n.Mime == "video/quicktime" || *n.Mime == "video/3gpp" || *n.Mime == "video/x-m4v") {
		return true
	}
	name := strings.ToLower(n.Name)
	for _, ext := range []string{".mp4", ".mov", ".m4v", ".3gp"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

// WithDurations fills DurationMs and TakenAt for the nodes whose own facts have been read.
func (d *Drive) WithDurations(ctx context.Context, nodes []Node) ([]Node, error) {
	var ids []any
	at := map[string]int{}
	for i, n := range nodes {
		if !n.IsDir() {
			ids = append(ids, n.ID)
			at[n.ID] = i
		}
	}
	for len(ids) > 0 { // SQLite takes a limited number of parameters
		part := ids[:min(len(ids), 500)]
		ids = ids[len(part):]
		rows, err := d.db.QueryContext(ctx, `SELECT p.node_id, p.duration_ms, p.taken_at, p.thumbhash FROM photo_facts p JOIN nodes n ON n.id = p.node_id
			WHERE p.rev = n.rev AND (p.duration_ms IS NOT NULL OR p.taken_at IS NOT NULL OR p.thumbhash IS NOT NULL) AND p.node_id IN (?`+strings.Repeat(",?", len(part)-1)+`)`, part...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var ms, taken sql.NullInt64
			var hash sql.NullString
			if err := rows.Scan(&id, &ms, &taken, &hash); err != nil {
				rows.Close()
				return nil, err
			}
			if ms.Valid {
				nodes[at[id]].DurationMs = &ms.Int64
			}
			if taken.Valid {
				nodes[at[id]].TakenAt = &taken.Int64
			}
			if hash.Valid {
				nodes[at[id]].Thumbhash = &hash.String
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return nodes, nil
}
