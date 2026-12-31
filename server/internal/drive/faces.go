package drive

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/keptbox/keptbox/server/internal/ids"
)

// Faces in one's own photos (K1711, ADR 0039): found by a helper beside the server, grouped here into
// people, each owner's apart.

// FaceSize is how many numbers a face is with SFace; FaceSizeArcFace with ArcFace (K1716).
const (
	FaceSize        = 128
	FaceSizeArcFace = 512
)

// FaceMatchArcFace is FaceMatch with ArcFace: a distance of 0.5, as is usual with it. Measured on the test
// photos: the same person 0.75 and up, different people 0.25 at most, also with OpenCV 4.6.
const FaceMatchArcFace = 0.50

// FaceMatch is how close a face must be to one of a person's faces to join them (cosine similarity).
// SFace's own threshold is 0.363; stricter, as a wrong grouping is worse than a person split in two.
const FaceMatch = 0.42

// FaceMatchOlder is FaceMatch with the older YuNet (2022), for OpenCVs before 4.8: its landmarks are
// rougher, so SFace's numbers for different people come closer (measured on Debian 12's OpenCV 4.6: two
// people at 0.42; the same person flipped at 0.47 and above). Stricter again, for the same reason.
const FaceMatchOlder = 0.46

// PersonShows is how many faces a person needs to be listed: strangers in the background stay out.
const PersonShows = 3

// FoundFace is a face the helper found: where in the picture (0 to 1), how sure, and its numbers.
type FoundFace struct {
	Box       [4]float64
	Score     float64
	Embedding []float32
}

// Person is a group of one owner's faces.
type Person struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Hidden  bool   `json:"hidden"`
	Faces   int    `json:"faces"`
	Photos  int    `json:"photos"`
	CoverID string `json:"cover_face_id"` // a face to show for them
}

// ErrBadFace: numbers of the wrong length.
var ErrBadFace = errors.New("a face must have 128 numbers")

// ErrFacesDiffer: found by one recognizer each. After the model was changed every photo is read again, and
// until that is done there are people of both.
var ErrFacesDiffer = errors.New("the photos of one of them are still to be read again by the new model; try again after that")

// ErrPersonName: a name too long, or of more than one line.
var ErrPersonName = errors.New("a name is at most 100 characters, on one line")

// PhotosToScan answers one's own pictures not read for faces at their revision, the newest first; nothing
// in the trash or the vault, no video.
func (d *Drive) PhotosToScan(ctx context.Context, limit int) ([]Node, error) {
	return scanNodes(d.db.QueryContext(ctx, `SELECT `+prefixed("n.", nodeCols)+`
		FROM photo_facts p JOIN nodes n ON n.id = p.node_id
		LEFT JOIN face_scans s ON s.node_id = n.id
		WHERE p.rev = n.rev AND n.kind = 'file' AND n.trashed_at IS NULL AND n.mime LIKE 'image/%'
		AND (s.rev IS NULL OR s.rev != n.rev)`+notVault("n.")+notInTrashedFolder("n.")+wantsPeople+`
		ORDER BY p.taken_at IS NULL, p.taken_at DESC, n.mtime DESC LIMIT ?`, limit))
}

// FacesEngine is told which models find the faces now. When they are others than before, the photos read
// without a face are read again: a model that could not run took every photo for one without faces
// (K1715), and another finds others. Faces already found stay, with their names.
func (d *Drive) FacesEngine(ctx context.Context, engine string) (again int64, err error) {
	match, size := FaceMatch, FaceSize
	switch {
	case strings.Contains(engine, "arcface"):
		match, size = FaceMatchArcFace, FaceSizeArcFace
	case strings.Contains(engine, "yunet_2022"):
		match = FaceMatchOlder
	}
	d.faceMatch.Store(math.Float64bits(match))
	d.faceSize.Store(int64(size))
	// Photos where one person was twice, from before one person was once at most (K1747): read again once.
	var grouping string
	if err := d.db.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'faces_grouping'`).Scan(&grouping); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if grouping != "2" {
		res, err := d.db.ExecContext(ctx, `DELETE FROM face_scans WHERE node_id IN (
			SELECT node_id FROM faces WHERE person_id IS NOT NULL GROUP BY node_id, person_id HAVING count(*) > 1)`)
		if err != nil {
			return 0, err
		}
		again, _ = res.RowsAffected()
		if _, err := d.db.ExecContext(ctx, `INSERT INTO server_settings (key, value) VALUES ('faces_grouping', '2')
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`); err != nil {
			return 0, err
		}
	}
	var before string
	err = d.db.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'faces_engine'`).Scan(&before)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if before == engine {
		return again, nil
	}
	d.faceMu.Lock()
	defer d.faceMu.Unlock()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// Another recognizer: its numbers cannot be compared with the old ones, so every photo is read again,
	// and the names go to the new people where the same face is found (SaveFaces). Another detector only:
	// the photos without faces.
	reread := `DELETE FROM face_scans WHERE node_id NOT IN (SELECT node_id FROM faces)`
	if strings.Contains(before, "arcface") != strings.Contains(engine, "arcface") && before != "" {
		reread = `DELETE FROM face_scans`
	}
	res, err := tx.ExecContext(ctx, reread)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO server_settings (key, value) VALUES ('faces_engine', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, engine); err != nil {
		return 0, err
	}
	more, _ := res.RowsAffected()
	return again + more, tx.Commit()
}

// size is how many numbers a face is, with the models in use.
func (d *Drive) size() int {
	if n := d.faceSize.Load(); n != 0 {
		return int(n)
	}
	return FaceSize
}

// FacesModel is the recognizer the administrator chose: "light" (the default) or "arcface". What an
// earlier build stored for the larger one, under another word, is the larger one too (K1723).
func (d *Drive) FacesModel(ctx context.Context) (string, error) {
	var v string
	err := d.db.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'faces_model'`).Scan(&v)
	switch {
	case errors.Is(err, sql.ErrNoRows), err == nil && v == "light":
		return "light", nil
	case err != nil:
		return "", err
	case v == "off":
		return "off", nil // no faces looked for (the owner, 2026-12-09)
	}
	return "arcface", nil
}

// ErrFacesModel: a recognizer that is not one of the two, nor off.
var ErrFacesModel = errors.New("the face model must be off, light or arcface")

// SetFacesModel chooses the recognizer; the faces loop takes it at its next round.
func (d *Drive) SetFacesModel(ctx context.Context, model string) error {
	if model != "off" && model != "light" && model != "arcface" {
		return ErrFacesModel
	}
	_, err := d.db.ExecContext(ctx, `INSERT INTO server_settings (key, value) VALUES ('faces_model', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, model)
	if err == nil {
		d.WakeFaces()
	}
	return err
}

// match is how close a face must be to join someone, with the models in use.
func (d *Drive) match() float64 {
	if bits := d.faceMatch.Load(); bits != 0 {
		return math.Float64frombits(bits)
	}
	return FaceMatch
}

// FacesScanned answers how many of an owner's pictures were read for faces, and of how many.
// In a big library that is counted over every photo: an answer that took long is given again for a while
// (it says how far the reading is, and is asked for on opening People).
func (d *Drive) FacesScanned(ctx context.Context, ownerID string) (done, total int, err error) {
	if kept, ok := d.facesCount.Load(ownerID); ok && time.Now().Before(kept.(keptCount).until) {
		return kept.(keptCount).done, kept.(keptCount).total, nil
	}
	started := time.Now()
	defer func() {
		if took := time.Since(started); err == nil && took > 50*time.Millisecond {
			d.facesCount.Store(ownerID, keptCount{done, total, time.Now().Add(min(100*took, time.Minute))})
		}
	}()
	err = d.db.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN s.rev = n.rev THEN 1 END)
		FROM photo_facts p JOIN nodes n ON n.id = p.node_id LEFT JOIN face_scans s ON s.node_id = n.id
		WHERE n.owner_id = ? AND p.rev = n.rev AND n.kind = 'file' AND n.trashed_at IS NULL AND n.mime LIKE 'image/%'`+notVault("n.")+notInTrashedFolder("n.")+wantsPeople,
		ownerID).Scan(&total, &done)
	return done, total, err
}

type keptCount struct {
	done, total int
	until       time.Time
}

// FacesScannedAll is FacesScanned for every account: how far the whole server is, for the admin page
// (K1740), as every photo is read again after the model changes.
func (d *Drive) FacesScannedAll(ctx context.Context) (done, total int, err error) {
	err = d.db.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN s.rev = n.rev THEN 1 END)
		FROM photo_facts p JOIN nodes n ON n.id = p.node_id LEFT JOIN face_scans s ON s.node_id = n.id
		WHERE p.rev = n.rev AND n.kind = 'file' AND n.trashed_at IS NULL AND n.mime LIKE 'image/%'`+notVault("n.")+notInTrashedFolder("n.")+wantsPeople).Scan(&total, &done)
	return done, total, err
}

// SaveFaces keeps what was found in n at its revision, replacing what an earlier one had, and puts each face
// with the person it is closest to, or a new one.
func (d *Drive) SaveFaces(ctx context.Context, n Node, found []FoundFace) error {
	size := d.size()
	for _, f := range found {
		if len(f.Embedding) != size {
			return ErrBadFace
		}
	}
	d.faceMu.Lock()
	defer d.faceMu.Unlock()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if wanted, err := stillWanted(ctx, tx, n, false); err != nil || !wanted {
		return err
	}
	// The names of the people in it before, and who was hidden: a face in the same place joins someone who
	// has that name, or gives it to the new person it starts (another recognizer reads every photo again,
	// K1716); a hidden one's new person starts hidden (K1747).
	type named struct {
		box    [4]float64
		name   string
		hidden bool
	}
	var names []named
	nrows, err := tx.QueryContext(ctx, `SELECT f.x, f.y, f.w, f.h, p.name, p.hidden FROM faces f JOIN people p ON p.id = f.person_id
		WHERE f.node_id = ? AND (p.name <> '' OR p.hidden <> 0)`, n.ID)
	if err != nil {
		return err
	}
	for nrows.Next() {
		var x named
		if err := nrows.Scan(&x.box[0], &x.box[1], &x.box[2], &x.box[3], &x.name, &x.hidden); err != nil {
			nrows.Close()
			return err
		}
		names = append(names, x)
	}
	nrows.Close()
	// What an earlier revision had leaves its people first.
	old, err := tx.QueryContext(ctx, `SELECT person_id, embedding FROM faces WHERE node_id = ? AND person_id IS NOT NULL`, n.ID)
	if err != nil {
		return err
	}
	type leaving struct {
		person string
		emb    []float32
	}
	var gone []leaving
	for old.Next() {
		var p string
		var raw []byte
		if err := old.Scan(&p, &raw); err != nil {
			old.Close()
			return err
		}
		gone = append(gone, leaving{p, decodeFace(raw)})
	}
	old.Close()
	for _, g := range gone {
		if err := addToPerson(ctx, tx, g.person, g.emb, -1); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM faces WHERE node_id = ?`, n.ID); err != nil {
		return err
	}
	people, err := loadPeople(ctx, tx, n.OwnerID)
	if err != nil {
		return err
	}
	// One person is at most once in a photo (K1747: in a group photo two faces went to one person, and the
	// other showed with their name). The surest match first; a face whose person is taken in this photo
	// goes to the next nearest, or starts someone new.
	type placed struct {
		emb     []float32
		face    FoundFace
		person  string
		score   float64
		created bool
	}
	faces := make([]placed, len(found))
	for i, f := range found {
		emb := normalized(f.Embedding)
		best, score, err := closestPerson(ctx, tx, people, emb, d.match(), nil)
		if err != nil {
			return err
		}
		faces[i] = placed{emb: emb, face: f, person: best, score: score}
	}
	sort.SliceStable(faces, func(i, j int) bool { return faces[i].score > faces[j].score })
	taken := map[string]bool{}
	for i := range faces {
		f := &faces[i]
		if f.person != "" && taken[f.person] {
			if f.person, _, err = closestPerson(ctx, tx, people, f.emb, d.match(), taken); err != nil {
				return err
			}
		}
		if f.person == "" {
			f.person, f.created = ids.New(), true
			if _, err := tx.ExecContext(ctx, `INSERT INTO people (id, owner_id, sum, faces, created_at) VALUES (?, ?, ?, 0, ?)`,
				f.person, n.OwnerID, encodeFace(make([]float32, size)), d.now().UnixMilli()); err != nil {
				return err
			}
			people[f.person] = make([]float32, size)
		}
		taken[f.person] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO faces (id, node_id, owner_id, person_id, x, y, w, h, score, embedding) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ids.New(), n.ID, n.OwnerID, f.person, f.face.Box[0], f.face.Box[1], f.face.Box[2], f.face.Box[3], f.face.Score, encodeFace(f.emb)); err != nil {
			return err
		}
		if err := addToPerson(ctx, tx, f.person, f.emb, 1); err != nil {
			return err
		}
		for i, v := range f.emb {
			people[f.person][i] += v
		}
	}
	// The names carried, each to one person of this photo only: a name someone here has already is not
	// given to another face of it.
	held := map[string]bool{}
	for id := range taken {
		var name string
		if err := tx.QueryRowContext(ctx, `SELECT name FROM people WHERE id = ?`, id).Scan(&name); err != nil {
			return err
		}
		if name != "" {
			held[name] = true
		}
	}
	for _, f := range faces {
		for _, x := range names {
			if overlap(x.box, f.face.Box) < 0.5 {
				continue
			}
			if x.name != "" && !held[x.name] {
				res, err := tx.ExecContext(ctx, `UPDATE people SET name = ? WHERE id = ? AND name = ''`, x.name, f.person)
				if err != nil {
					return err
				}
				if changed, _ := res.RowsAffected(); changed > 0 {
					held[x.name] = true
				}
			}
			if x.hidden && f.created {
				if _, err := tx.ExecContext(ctx, `UPDATE people SET hidden = ? WHERE id = ?`, true, f.person); err != nil {
					return err
				}
			}
			break
		}
	}
	// The names another program gave its faces (ADR 0057), for those that have none from here.
	if err := applyHints(ctx, tx, n.ID, n.OwnerID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO face_scans (node_id, rev) VALUES (?, ?) ON CONFLICT (node_id) DO UPDATE SET rev = excluded.rev`, n.ID, n.Rev); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM people WHERE owner_id = ? AND faces <= 0`, n.OwnerID); err != nil {
		return err
	}
	return tx.Commit()
}

// closestPerson answers the person a face is of, or "": among the few whose average is nearest, the one
// with a face of their own closest to it, when close enough. An average alone drifts: a few faces of
// different people grouped once make an average face that draws in everyone (seen with a group photo).
func closestPerson(ctx context.Context, tx *sql.Tx, people map[string][]float32, emb []float32, match float64, skip map[string]bool) (string, float64, error) {
	type candidate struct {
		id    string
		score float64
	}
	near := make([]candidate, 0, len(people))
	for id, sum := range people {
		if skip[id] {
			continue // already someone else in this photo (K1747)
		}
		if len(sum) == len(emb) { // the other recognizer's numbers, read before a switch, are not comparable
			near = append(near, candidate{id, cosine(emb, sum)})
		}
	}
	sort.Slice(near, func(i, j int) bool { return near[i].score > near[j].score })
	if len(near) > nearPeople {
		near = near[:nearPeople]
	}
	best, score := "", match
	for _, c := range near {
		if c.score < personMatch {
			break // a face like one of theirs, unlike them as a whole: a chain, not them
		}
		rows, err := tx.QueryContext(ctx, `SELECT embedding FROM faces WHERE person_id = ? ORDER BY score DESC LIMIT ?`, c.id, facesCompared)
		if err != nil {
			return "", 0, err
		}
		for rows.Next() {
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return "", 0, err
			}
			if s := dot(emb, decodeFace(raw)); s >= score {
				best, score = c.id, s
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return "", 0, err
		}
	}
	if best == "" {
		return "", 0, nil
	}
	return best, score, nil
}

// How many people are looked at closely for a face, and how many of each one's faces; and how like a
// person as a whole a face must be too, so that A like B like C does not make A one with C.
const (
	nearPeople    = 8
	facesCompared = 200
	personMatch   = 0.30
)

func dot(a, b []float32) float64 {
	if len(a) != len(b) {
		return -1 // of two recognizers: not comparable, so nothing alike
	}
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

// loadPeople answers an owner's people by id, each as the sum of its faces.
func loadPeople(ctx context.Context, tx *sql.Tx, owner string) (map[string][]float32, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, sum FROM people WHERE owner_id = ?`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]float32{}
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		out[id] = decodeFace(raw)
	}
	return out, rows.Err()
}

// addToPerson adds a face's numbers to a person's sum, or takes them away (sign -1).
func addToPerson(ctx context.Context, tx *sql.Tx, person string, emb []float32, sign int) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT sum FROM people WHERE id = ?`, person).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	sum := decodeFace(raw)
	if len(sum) == len(emb) { // otherwise of two recognizers: one more or less, and nothing to add up
		for i := range sum {
			sum[i] += float32(sign) * emb[i]
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE people SET sum = ?, faces = faces + ? WHERE id = ?`, encodeFace(sum), sign, person)
	return err
}

// People answers an owner's people with enough faces to show, or a name (one brought from Immich may be in
// a photo or two, ADR 0057), those with a name first, then the most photographed; hidden ones only when asked.
func (d *Drive) People(ctx context.Context, ownerID string, hidden bool) ([]Person, error) {
	// The faces counted are those in photos Photos shows: a stored total would tell of pictures in the vault or
	// in folders left out.
	rows, err := d.db.QueryContext(ctx, leftOut+`SELECT id, name, hidden, shown, photos, cover FROM (SELECT p.id, p.name, p.hidden,
			(SELECT count(*) FROM faces f JOIN nodes n ON n.id = f.node_id WHERE f.person_id = p.id AND n.trashed_at IS NULL
				AND NOT `+outOfPhotos("n.parent_id")+`) AS shown,
			(SELECT count(DISTINCT f.node_id) FROM faces f JOIN nodes n ON n.id = f.node_id WHERE f.person_id = p.id AND n.trashed_at IS NULL
				AND NOT `+outOfPhotos("n.parent_id")+`) AS photos,
			(SELECT f.id FROM faces f JOIN nodes n ON n.id = f.node_id WHERE f.person_id = p.id AND n.trashed_at IS NULL
				AND NOT `+outOfPhotos("n.parent_id")+` ORDER BY f.score * f.w DESC LIMIT 1) AS cover
		FROM people p WHERE p.owner_id = ? AND (p.hidden = 0 OR ? = 1)) people_shown
		WHERE shown >= ? OR name <> ''
		ORDER BY name = '', shown DESC, id`, ownerID, ownerID, ownerID, ownerID, hidden, PersonShows)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Person{}
	for rows.Next() {
		var p Person
		var cover sql.NullString
		if err := rows.Scan(&p.ID, &p.Name, &p.Hidden, &p.Faces, &p.Photos, &cover); err != nil {
			return nil, err
		}
		if !cover.Valid {
			continue // all of their photos in the trash
		}
		p.CoverID = cover.String
		out = append(out, p)
	}
	return out, rows.Err()
}

// PersonPhotos answers the photos a person is in, the newest first.
func (d *Drive) PersonPhotos(ctx context.Context, ownerID, personID string) ([]Node, error) {
	if err := d.ownPerson(ctx, ownerID, personID); err != nil {
		return nil, err
	}
	return scanNodes(d.db.QueryContext(ctx, leftOut+`SELECT `+prefixed("n.", nodeCols)+` FROM nodes n
		LEFT JOIN photo_facts p ON p.node_id = n.id
		WHERE n.id IN (SELECT node_id FROM faces WHERE person_id = ?) AND n.trashed_at IS NULL
			AND NOT `+outOfPhotos("n.parent_id")+notVault("n.")+`
		ORDER BY COALESCE(p.taken_at, n.mtime) DESC, n.id`, ownerID, ownerID, ownerID, personID)) // as Photos and the albums
}

func (d *Drive) ownPerson(ctx context.Context, ownerID, personID string) error {
	var owner string
	if err := d.db.QueryRowContext(ctx, `SELECT owner_id FROM people WHERE id = ?`, personID).Scan(&owner); err != nil || owner != ownerID {
		return ErrNotFound // someone else's is not there at all
	}
	return nil
}

// NamePerson gives a person a name; an empty one takes it away.
func (d *Drive) NamePerson(ctx context.Context, ownerID, personID, name string) error {
	if err := d.ownPerson(ctx, ownerID, personID); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return ErrPersonName
	}
	_, err := d.db.ExecContext(ctx, `UPDATE people SET name = ? WHERE id = ?`, name, personID)
	return err
}

// HidePerson takes a person off the list, or puts them back.
func (d *Drive) HidePerson(ctx context.Context, ownerID, personID string, hidden bool) error {
	if err := d.ownPerson(ctx, ownerID, personID); err != nil {
		return err
	}
	_, err := d.db.ExecContext(ctx, `UPDATE people SET hidden = ? WHERE id = ?`, hidden, personID)
	return err
}

// DeletePerson forgets a person (K1727): their faces go with them and are not grouped again (each photo
// stays read). With photos, the photos they are in go to the trash first, where they can be brought back
// from for the trash's days; a photo already in the trash, or changed meanwhile, is left as it is.
func (d *Drive) DeletePerson(ctx context.Context, ownerID, personID string, photos bool) (trashed int, err error) {
	if err := d.ownPerson(ctx, ownerID, personID); err != nil {
		return 0, err
	}
	if photos {
		nodes, err := d.PersonPhotos(ctx, ownerID, personID)
		if err != nil {
			return 0, err
		}
		for _, n := range nodes {
			if err := d.Trash(ctx, ownerID, n.ID, n.Rev); err == nil {
				trashed++
			} else if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrStale) {
				return trashed, err
			}
		}
	}
	d.faceMu.Lock()
	defer d.faceMu.Unlock()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return trashed, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM faces WHERE person_id = ? AND owner_id = ?`, personID, ownerID); err != nil {
		return trashed, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM people WHERE id = ? AND owner_id = ?`, personID, ownerID); err != nil {
		return trashed, err
	}
	return trashed, tx.Commit()
}

// MergePeople puts every face of from into into: the same person, found twice.
func (d *Drive) MergePeople(ctx context.Context, ownerID, from, into string) error {
	if err := d.ownPerson(ctx, ownerID, from); err != nil {
		return err
	}
	if from == into {
		return nil
	}
	if err := d.ownPerson(ctx, ownerID, into); err != nil {
		return err
	}
	d.faceMu.Lock()
	defer d.faceMu.Unlock()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var a, b []byte
	var fa, fb int
	var na, nb string
	if err := tx.QueryRowContext(ctx, `SELECT sum, faces, name FROM people WHERE id = ?`, from).Scan(&a, &fa, &na); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound // merged into another meanwhile
	} else if err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT sum, faces, name FROM people WHERE id = ?`, into).Scan(&b, &fb, &nb); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound // merged into another meanwhile
	} else if err != nil {
		return err
	}
	sum, other := decodeFace(b), decodeFace(a)
	if len(sum) != len(other) {
		return ErrFacesDiffer
	}
	for i, v := range other {
		sum[i] += v
	}
	if nb == "" {
		nb = na // the name one of them had stays
	}
	if _, err := tx.ExecContext(ctx, `UPDATE faces SET person_id = ? WHERE person_id = ?`, into, from); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE people SET sum = ?, faces = ?, name = ? WHERE id = ?`, encodeFace(sum), fa+fb, nb, into); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM people WHERE id = ?`, from); err != nil {
		return err
	}
	return tx.Commit()
}

// RemovePhotoFromPerson takes the person's face in a photo out of them: wrongly grouped. It is not put
// with anyone again by itself.
func (d *Drive) RemovePhotoFromPerson(ctx context.Context, ownerID, personID, nodeID string) error {
	if err := d.ownPerson(ctx, ownerID, personID); err != nil {
		return err
	}
	d.faceMu.Lock()
	defer d.faceMu.Unlock()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT f.id, f.embedding FROM faces f JOIN nodes n ON n.id = f.node_id
		WHERE f.person_id = ? AND f.node_id = ? AND n.trashed_at IS NULL`, personID, nodeID) // none in the locked folder, which says nothing
	if err != nil {
		return err
	}
	type face struct {
		id  string
		emb []float32
	}
	var out []face
	for rows.Next() {
		var f face
		var raw []byte
		if err := rows.Scan(&f.id, &raw); err != nil {
			rows.Close()
			return err
		}
		f.emb = decodeFace(raw)
		out = append(out, f)
	}
	rows.Close()
	if len(out) == 0 {
		return ErrNotFound
	}
	for _, f := range out {
		if _, err := tx.ExecContext(ctx, `UPDATE faces SET person_id = NULL, removed = 1 WHERE id = ?`, f.id); err != nil {
			return err
		}
		if err := addToPerson(ctx, tx, personID, f.emb, -1); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Face answers where a face is: its photo and its box, for a picture of it; only the owner's.
func (d *Drive) Face(ctx context.Context, ownerID, faceID string) (Node, [4]float64, error) {
	var nodeID string
	var box [4]float64
	if err := d.db.QueryRowContext(ctx, `SELECT node_id, x, y, w, h FROM faces WHERE id = ? AND owner_id = ?`, faceID, ownerID).
		Scan(&nodeID, &box[0], &box[1], &box[2], &box[3]); err != nil {
		return Node{}, box, ErrNotFound
	}
	n, err := d.Get(ctx, ownerID, nodeID)
	if err != nil {
		return n, box, err
	}
	// A face found before its photo went into the vault is not shown from there (K813).
	if in, err := d.InVault(ctx, ownerID, nodeID); err != nil || in {
		return Node{}, box, ErrNotFound
	}
	return n, box, nil
}

func encodeFace(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return b
}

func decodeFace(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}

func normalized(v []float32) []float32 {
	var n float64
	for _, x := range v {
		n += float64(x) * float64(x)
	}
	out := make([]float32, len(v))
	if n == 0 {
		return out
	}
	n = math.Sqrt(n)
	for i, x := range v {
		out[i] = float32(float64(x) / n)
	}
	return out
}

// cosine answers how alike a face is to a person's sum: 1 the same, 0 unrelated.
func cosine(face, sum []float32) float64 {
	var dot, n float64
	for i := range face {
		dot += float64(face[i]) * float64(sum[i])
		n += float64(sum[i]) * float64(sum[i])
	}
	if n == 0 {
		return -1
	}
	return dot / math.Sqrt(n) // the face is of length 1 already
}

// overlap is how much two boxes (x, y, w, h) cover each other: their intersection over their union.
func overlap(a, b [4]float64) float64 {
	w := min(a[0]+a[2], b[0]+b[2]) - max(a[0], b[0])
	h := min(a[1]+a[3], b[1]+b[3]) - max(a[1], b[1])
	if w <= 0 || h <= 0 {
		return 0
	}
	both := w * h
	return both / (a[2]*a[3] + b[2]*b[3] - both)
}
