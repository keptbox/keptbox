package drive

import (
	"cmp"
	"context"
	"math/bits"
	"path"
	"slices"
	"strings"
	"time"
)

// Photos to clean up (ADR 0068): those nearly the same, taken one after another; the blurred ones; screenshots.
// They are only shown, a group with the one that is best to keep. Nothing is ever deleted by itself.

// PhotoLook is what was seen in a photo's preview. Sharp below 0: nothing in it could tell.
type PhotoLook struct {
	Hash  uint64
	Sharp int
}

var looksWaiting = `SELECT ` + prefixed("n.", nodeCols) + `
	FROM photo_facts p CROSS JOIN nodes n
	WHERE n.id = p.node_id AND p.look_rev <> p.rev AND p.prepared_rev = p.rev AND p.rev = n.rev AND n.kind = 'file' AND n.trashed_at IS NULL AND n.category = 'images'` + notVault("n.") + notInTrashedFolder("n.") + `
	ORDER BY n.id LIMIT ?`

// PhotosToLook answers photos whose previews are made and were not looked at.
func (d *Drive) PhotosToLook(ctx context.Context, limit int) ([]Node, error) {
	return scanNodes(d.db.QueryContext(ctx, looksWaiting, limit))
}

// SaveLooks writes down what was seen; nil for a photo with no preview, which is not looked at again.
func (d *Drive) SaveLooks(ctx context.Context, nodes []Node, looks []*PhotoLook) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, n := range nodes {
		var hash, sharp any
		if l := looks[i]; l != nil {
			hash = int64(l.Hash)
			if l.Sharp >= 0 {
				sharp = l.Sharp
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE photo_facts SET look_rev = ?, look = ?, sharp = ? WHERE node_id = ? AND rev = ?`, n.Rev, hash, sharp, n.ID, n.Rev); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CleanLimits says what counts as alike and as blurred (preview.SameLook, preview.BlurredBelow).
type CleanLimits struct{ Same, Blurred int }

const (
	// Photos further apart than this are no series, however alike.
	seriesGap = int64(2 * 60 * 1000)
	// Within this they are one press of the button, and may differ more: something in it moves.
	burstGap = int64(2 * 1000)
	// With no time but the day (a name that says only that) many stand at the same moment: it looks this far back.
	seriesBack = 40
)

// PhotoGroup is photos nearly the same, in the order they were taken. Best is the one to keep: a favorite, else one the
// person said stays, else the sharpest. Kept are all they said that of, here because one like them came later.
type PhotoGroup struct {
	Best string   `json:"best"`
	IDs  []string `json:"-"`
	Kept []string `json:"kept"`
	Size int64    `json:"-"` // of all but the best
}

// CleanPhotos is all there is to look through. Each photo is in one of the lists only.
type CleanPhotos struct {
	Similar     []PhotoGroup
	Blurred     []string // the least sharp first
	Screenshots []string // the newest first
	Waiting     int      // not looked at yet
	Bytes       struct{ Similar, Blurred, Screenshots int64 }
}

type cleanPhoto struct {
	id, name, folder, content string
	size, taken               int64
	look                      *int64
	sharp                     *int
	favorite, kept            bool
}

// Screenshots, by the names phones and computers give them and their folder.
func isScreenshot(name, folder string) bool {
	name, folder = strings.ToLower(name), strings.ToLower(folder)
	stem := strings.NewReplacer(" ", "", "_", "", "-", "").Replace(strings.TrimSuffix(name, path.Ext(name)))
	for _, p := range []string{"screenshot", "screencapture", "ekrangörüntüsü", "ekranresmi", "bildschirmfoto", "capturadepantalla", "captured'écran", "schermafbeelding", "スクリーンショット"} {
		if strings.HasPrefix(stem, p) {
			return true
		}
	}
	return folder == "screenshots" || folder == "ekran görüntüleri"
}

// CleanPhotosPart is CleanPhotos for a list read in parts: the first part goes through the photos, and the next ones, for
// a while, are of what was found then. So a long list does not go through all of them for each part, and nothing moves
// from one part to another while it is read.
func (d *Drive) CleanPhotosPart(ctx context.Context, userID string, limits CleanLimits, first bool) (CleanPhotos, error) {
	if !first {
		d.cleanMu.Lock()
		had, ok := d.cleanFound[userID]
		d.cleanMu.Unlock()
		if ok {
			return had.CleanPhotos, nil
		}
	}
	found, err := d.CleanPhotos(ctx, userID, limits)
	if err != nil {
		return found, err
	}
	one := &cleanFound{found}
	d.cleanMu.Lock()
	defer d.cleanMu.Unlock()
	if d.cleanFound == nil {
		d.cleanFound = map[string]*cleanFound{}
	}
	d.cleanFound[userID] = one
	time.AfterFunc(cleanKept, func() {
		d.cleanMu.Lock()
		defer d.cleanMu.Unlock()
		if d.cleanFound[userID] == one {
			delete(d.cleanFound, userID)
		}
	})
	return found, nil
}

const cleanKept = 2 * time.Minute

type cleanFound struct{ CleanPhotos }

// CleanPhotos goes through the person's own photos: those Photos shows them, without the vault and the locked folder.
func (d *Drive) CleanPhotos(ctx context.Context, userID string, limits CleanLimits) (CleanPhotos, error) {
	var out CleanPhotos
	rows, err := d.db.QueryContext(ctx, mediaTree+`SELECT n.id, n.name, f.name, COALESCE(n.content_hash, ''), n.size, COALESCE(p.taken_at, 0), CASE WHEN p.look_rev = p.rev THEN p.look END, CASE WHEN p.look_rev = p.rev THEN p.sharp END,
			CASE WHEN EXISTS (SELECT 1 FROM favorites v WHERE v.user_id = n.owner_id AND v.node_id = n.id) THEN 1 ELSE 0 END, CASE WHEN p.kept_rev = p.rev THEN 1 ELSE 0 END, CASE WHEN p.look_rev <> p.rev THEN 1 ELSE 0 END
		FROM photo_facts p CROSS JOIN nodes n JOIN nodes f ON f.id = n.parent_id
		WHERE n.id = p.node_id AND n.parent_id IN (SELECT id FROM t) AND p.rev = n.rev AND n.trashed_at IS NULL AND n.kind = 'file' AND n.category = 'images'`+notVault("n.")+`
		ORDER BY p.taken_at IS NULL, p.taken_at DESC, n.id`, userID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var photos []cleanPhoto
	for rows.Next() {
		var p cleanPhoto
		var favorite, kept, waits int
		if err := rows.Scan(&p.id, &p.name, &p.folder, &p.content, &p.size, &p.taken, &p.look, &p.sharp, &favorite, &kept, &waits); err != nil {
			return out, err
		}
		p.favorite, p.kept = favorite == 1, kept == 1
		out.Waiting += waits
		photos = append(photos, p)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	sorted := map[string]bool{}
	for _, p := range photos {
		if isScreenshot(p.name, p.folder) {
			sorted[p.id] = true
			if !p.kept && !p.favorite {
				out.Screenshots = append(out.Screenshots, p.id)
				out.Bytes.Screenshots += p.size
			}
		}
	}
	photos = slices.DeleteFunc(photos, func(p cleanPhoto) bool { return sorted[p.id] })
	for _, g := range series(photos, limits.Same) {
		best := slices.MaxFunc(g, func(a, b cleanPhoto) int {
			return cmp.Or(compareBool(a.favorite, b.favorite), compareBool(a.kept, b.kept), cmp.Compare(sharpOf(a), sharpOf(b)), cmp.Compare(a.size, b.size), cmp.Compare(b.id, a.id))
		})
		one := PhotoGroup{Best: best.id, Kept: []string{}}
		rest := 0
		for _, p := range g {
			one.IDs = append(one.IDs, p.id)
			if p.id != best.id && !p.favorite && !p.kept {
				one.Size += p.size
			}
			if p.kept {
				one.Kept = append(one.Kept, p.id)
			} else {
				rest++
			}
		}
		if rest == 0 {
			continue // the person looked at these and keeps them
		}
		for _, p := range g {
			sorted[p.id] = true
		}
		out.Similar = append(out.Similar, one)
		out.Bytes.Similar += one.Size
	}
	var blurred []cleanPhoto
	for _, p := range photos {
		if p.sharp != nil && *p.sharp < limits.Blurred && !sorted[p.id] && !p.kept && !p.favorite {
			blurred = append(blurred, p)
			out.Bytes.Blurred += p.size
		}
	}
	slices.SortStableFunc(blurred, func(a, b cleanPhoto) int { return cmp.Compare(*a.sharp, *b.sharp) })
	for _, p := range blurred {
		out.Blurred = append(out.Blurred, p.id)
	}
	return out, nil
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

func sharpOf(p cleanPhoto) int {
	if p.sharp == nil {
		return -1
	}
	return *p.sharp
}

// series finds those that look alike and were taken one after another: photos comes newest first. One that is the same
// file as another is left out: those are the duplicates, which have their own place.
func series(photos []cleanPhoto, same int) [][]cleanPhoto {
	group := make([]int, len(photos)) // which group a photo is in, from 1
	var groups [][]int
	for i, p := range photos {
		if p.look == nil || p.taken == 0 {
			continue
		}
		for back := 1; back <= seriesBack && back <= i; back++ {
			o := photos[i-back]
			if o.taken-p.taken > seriesGap {
				break
			}
			if o.look == nil {
				continue
			}
			if o.content != "" && o.content == p.content {
				break
			}
			may := same
			if o.taken-p.taken <= burstGap {
				may = same * 3 / 2
			}
			if bits.OnesCount64(uint64(*o.look)^uint64(*p.look)) > may {
				continue
			}
			if group[i-back] == 0 {
				groups = append(groups, []int{i - back})
				group[i-back] = len(groups)
			}
			group[i] = group[i-back]
			groups[group[i]-1] = append(groups[group[i]-1], i)
			break
		}
	}
	out := make([][]cleanPhoto, 0, len(groups))
	for _, g := range groups {
		one := make([]cleanPhoto, 0, len(g))
		for _, i := range slices.Backward(g) { // as they were taken
			one = append(one, photos[i])
		}
		out = append(out, one)
	}
	return out
}

// KeepPhotos notes that these stay: they are not offered for cleaning up again, until they change. Only the
// person's own are noted, and it answers how many.
func (d *Drive) KeepPhotos(ctx context.Context, userID string, ids []string) (int, error) {
	kept := 0
	for _, id := range ids {
		r, err := d.db.ExecContext(ctx, `UPDATE photo_facts SET kept_rev = rev WHERE node_id = (SELECT id FROM nodes WHERE id = ? AND owner_id = ? AND trashed_at IS NULL)`, id, userID)
		if err != nil {
			return kept, err
		}
		n, _ := r.RowsAffected()
		kept += int(n)
	}
	return kept, nil
}
