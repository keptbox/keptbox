package drive

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

// Names of people brought in with photos (ADR 0057): Immich has its people named, and those names come
// along to the faces found here. A name goes to the face in its place, when the photo is read or at once
// when it was read already; a person named here keeps their own name, and one who has the name already
// takes the face, so that one person of Immich is one person here.

// FaceHint is a name another program gave a face in a photo, and where the face is (x, y, w, h, 0 to 1 of
// the picture), or nil when it did not say: then it is taken only for the one face of a photo with one name.
type FaceHint struct {
	Name string
	Box  *[4]float64
}

// mostHints is how many names one photo keeps: a crowd's beyond that is not worth keeping.
const mostHints = 64

// HintFaces keeps the names another program gave the faces of one of the owner's photos, in place of any it
// had, and gives them to the faces found in it already.
func (d *Drive) HintFaces(ctx context.Context, ownerID, nodeID string, hints []FaceHint) error {
	var owner, kind string
	if err := d.db.QueryRowContext(ctx, `SELECT owner_id, kind FROM nodes WHERE id = ?`, nodeID).Scan(&owner, &kind); err != nil || owner != ownerID || kind != "file" {
		return ErrNotFound
	}
	d.faceMu.Lock()
	defer d.faceMu.Unlock()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM face_hints WHERE node_id = ?`, nodeID); err != nil {
		return err
	}
	kept := 0
	for _, h := range hints {
		name := strings.TrimSpace(h.Name)
		if name == "" || utf8.RuneCountInString(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
			continue // what a name here may not be (NamePerson)
		}
		if kept == mostHints {
			break
		}
		var x, y, w, hh any
		if b := h.Box; b != nil && b[0] >= 0 && b[1] >= 0 && b[2] > 0 && b[3] > 0 && b[0]+b[2] <= 1.001 && b[1]+b[3] <= 1.001 {
			x, y, w, hh = b[0], b[1], b[2], b[3]
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO face_hints (node_id, name, x, y, w, h) VALUES (?, ?, ?, ?, ?, ?)`, nodeID, name, x, y, w, hh); err != nil {
			return err
		}
		kept++
	}
	if err := applyHints(ctx, tx, nodeID, ownerID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM people WHERE owner_id = ? AND faces <= 0`, ownerID); err != nil {
		return err
	}
	return tx.Commit()
}

// applyHints gives the names kept for a photo to its faces. A face takes a name whose place it is in, each
// name and each face once: the middle of each inside the other, as two programs draw a face's box a little
// differently; the most overlapping first.
func applyHints(ctx context.Context, tx *sql.Tx, nodeID, ownerID string) error {
	type hint struct {
		name string
		box  [4]float64
		at   bool
	}
	var hints []hint
	rows, err := tx.QueryContext(ctx, `SELECT name, x, y, w, h FROM face_hints WHERE node_id = ?`, nodeID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var h hint
		var x, y, w, hh sql.NullFloat64
		if err := rows.Scan(&h.name, &x, &y, &w, &hh); err != nil {
			rows.Close()
			return err
		}
		if x.Valid && y.Valid && w.Valid && hh.Valid {
			h.box, h.at = [4]float64{x.Float64, y.Float64, w.Float64, hh.Float64}, true
		}
		hints = append(hints, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(hints) == 0 {
		return err
	}
	type face struct {
		id, person, name string
		box              [4]float64
		emb              []float32
	}
	var faces []face
	rows, err = tx.QueryContext(ctx, `SELECT f.id, f.person_id, p.name, f.x, f.y, f.w, f.h, f.embedding FROM faces f JOIN people p ON p.id = f.person_id
		WHERE f.node_id = ? AND f.removed = 0 ORDER BY f.id`, nodeID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var f face
		var raw []byte
		if err := rows.Scan(&f.id, &f.person, &f.name, &f.box[0], &f.box[1], &f.box[2], &f.box[3], &raw); err != nil {
			rows.Close()
			return err
		}
		f.emb = decodeFace(raw)
		faces = append(faces, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(faces) == 0 {
		return err
	}
	// Which name goes to which face.
	type pair struct {
		face, hint int
		cover      float64
	}
	var pairs []pair
	for i, f := range faces {
		for j, h := range hints {
			switch {
			case h.at && within(f.box, h.box) && within(h.box, f.box):
				pairs = append(pairs, pair{i, j, overlap(f.box, h.box)})
			case !h.at && len(hints) == 1 && len(faces) == 1:
				pairs = append(pairs, pair{i, j, 0})
			}
		}
	}
	for a := 1; a < len(pairs); a++ { // the most overlapping first; few, so simply
		for b := a; b > 0 && pairs[b].cover > pairs[b-1].cover; b-- {
			pairs[b], pairs[b-1] = pairs[b-1], pairs[b]
		}
	}
	held := map[string]bool{} // the names someone in this photo has
	for _, f := range faces {
		if f.name != "" {
			held[f.name] = true
		}
	}
	usedFace, usedHint := map[int]bool{}, map[int]bool{}
	for _, p := range pairs {
		if usedFace[p.face] || usedHint[p.hint] {
			continue
		}
		usedFace[p.face], usedHint[p.hint] = true, true
		f, name := faces[p.face], hints[p.hint].name
		if f.name != "" || held[name] {
			continue // named here already, or the name is someone else's in this photo
		}
		held[name] = true
		// Someone of that name already: the face is theirs. Of several, the one with the most faces.
		var other string
		var sum []byte
		err := tx.QueryRowContext(ctx, `SELECT id, sum FROM people WHERE owner_id = ? AND name = ? AND id <> ? ORDER BY faces DESC, id LIMIT 1`,
			ownerID, name, f.person).Scan(&other, &sum)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if _, err := tx.ExecContext(ctx, `UPDATE people SET name = ? WHERE id = ? AND name = ''`, name, f.person); err != nil {
				return err
			}
		case err != nil:
			return err
		case len(f.emb) > 0 && len(decodeFace(sum)) == len(f.emb): // not one of another recognizer's, while all is read again
			if _, err := tx.ExecContext(ctx, `UPDATE faces SET person_id = ? WHERE id = ?`, other, f.id); err != nil {
				return err
			}
			if err := addToPerson(ctx, tx, f.person, f.emb, -1); err != nil {
				return err
			}
			if err := addToPerson(ctx, tx, other, f.emb, 1); err != nil {
				return err
			}
		}
	}
	return nil
}

// within is whether the middle of box a is inside box b.
func within(a, b [4]float64) bool {
	x, y := a[0]+a[2]/2, a[1]+a[3]/2
	return x >= b[0] && x <= b[0]+b[2] && y >= b[1] && y <= b[1]+b[3]
}
