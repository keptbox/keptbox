package drive

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/keptbox/keptbox/server/internal/ids"
)

// Albums (ADR 0034). An album shows photos and videos where they are: it holds references, never
// files, and nothing done to an album changes a file. Its owner can share it with other accounts;
// a member looks at it, and one allowed to add puts in their own photos. Only one's own: an album
// must never become a way to pass on what someone else shared with you.
//
// What a member can reach is exactly the album's items, through the album's own routes, and only
// while: the album exists, they are in it, its owner and the item's owner are enabled, and the item
// is not in the trash, nor any folder above it.

var (
	ErrAlbumName      = errors.New("an album needs a name, of at most 200 characters")
	ErrNotAlbumItem   = errors.New("only your own photos and videos can go into an album")
	ErrAlbumOwnerOnly = errors.New("only the album's owner can do this")
	ErrAlbumViewOnly  = errors.New("you can look at this album, not add to it")
	ErrAlbumSelf      = errors.New("this is the album's owner")
	ErrAlbumKind      = errors.New("an album is of photos or of music")
)

// The kinds of album: of photos and videos, and of songs (ADR 0094), in the order they were put in or arranged to.
const (
	AlbumPhotos = "photos"
	AlbumMusic  = "music"
)

// MaxAlbumAdd is how many items one request may add.
const MaxAlbumAdd = 1000

// Album is one album as the person asking sees it.
type Album struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Owner     Member   `json:"owner"`
	Mine      bool     `json:"mine"`    // the person asking owns it
	CanAdd    bool     `json:"can_add"` // the person asking may add their own photos
	Count     int      `json:"count"`
	CoverID   *string  `json:"cover_id"` // an item to show for it; null when it is empty
	Covers    []string `json:"covers"`   // up to four items to show for it, the cover first; empty when it is empty
	Members   int      `json:"members"`
	CreatedAt int64    `json:"created_at"`
	UpdatedAt int64    `json:"updated_at"`
}

// AlbumMember is someone an album is shared with.
type AlbumMember struct {
	Member
	CanAdd bool `json:"can_add"`
}

// AlbumItem is a photo or video in an album. Of someone else's, only what showing it needs.
type AlbumItem struct {
	Node
	AddedBy string `json:"added_by"`
	AddedAt int64  `json:"added_at"`
	Mine    bool   `json:"mine"` // the person asking put it in, and owns it
}

type albumRole int

const (
	roleNone albumRole = iota
	roleViewer
	roleAdder
	roleOwner
)

type albumRow struct {
	id, owner, name, kind string
	cover                 *string
	created, update       int64
}

// albumFor returns the album and what userID may do in it. To anyone with no part in it, and to
// members while its owner is disabled, it does not exist.
func (d *Drive) albumFor(ctx context.Context, userID, albumID string) (albumRow, albumRole, error) {
	return albumOn(ctx, d.db, userID, albumID)
}

// albumOn is albumFor within a transaction.
func albumOn(ctx context.Context, q querier, userID, albumID string) (albumRow, albumRole, error) {
	var a albumRow
	var member, canAdd sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT a.id, a.owner_id, a.name, a.kind, a.cover_id, a.created_at, a.updated_at,
			m.user_id IS NOT NULL, m.can_add
		FROM albums a JOIN users o ON o.id = a.owner_id
		LEFT JOIN album_members m ON m.album_id = a.id AND m.user_id = ?
		WHERE a.id = ? AND o.disabled_at IS NULL AND (a.owner_id = ? OR m.user_id IS NOT NULL)`,
		userID, albumID, userID).Scan(&a.id, &a.owner, &a.name, &a.kind, &a.cover, &a.created, &a.update, &member, &canAdd)
	if errors.Is(err, sql.ErrNoRows) {
		return a, roleNone, ErrNotFound
	}
	if err != nil {
		return a, roleNone, err
	}
	switch {
	case a.owner == userID:
		return a, roleOwner, nil
	case canAdd.Valid && canAdd.Int64 == 1:
		return a, roleAdder, nil
	default:
		return a, roleViewer, nil
	}
}

func albumName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 200 || strings.ContainsAny(name, "\x00\r\n") {
		return "", ErrAlbumName
	}
	return name, nil
}

// CreateAlbum makes an album of photos of ownerID's, and puts in what ids name that can go in.
func (d *Drive) CreateAlbum(ctx context.Context, ownerID, name string, ids_ []string) (Album, error) {
	return d.CreateAlbumOf(ctx, ownerID, AlbumPhotos, name, ids_)
}

// CreateAlbumOf is CreateAlbum for either kind.
func (d *Drive) CreateAlbumOf(ctx context.Context, ownerID, kind, name string, ids_ []string) (Album, error) {
	if kind != AlbumPhotos && kind != AlbumMusic {
		return Album{}, ErrAlbumKind
	}
	name, err := albumName(name)
	if err != nil {
		return Album{}, err
	}
	now := d.now().UnixMilli()
	id := ids.New()
	if _, err := d.db.ExecContext(ctx, `INSERT INTO albums (id, owner_id, name, kind, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, ownerID, name, kind, now, now); err != nil {
		return Album{}, err
	}
	if len(ids_) > 0 {
		if _, _, err := d.AddToAlbum(ctx, ownerID, id, ids_); err != nil {
			return Album{}, err
		}
	}
	return d.AlbumInfo(ctx, ownerID, id)
}

// Albums lists the albums of photos userID owns and those shared with them, the most recently changed first.
func (d *Drive) Albums(ctx context.Context, userID string) ([]Album, error) {
	return d.AlbumsOf(ctx, userID, AlbumPhotos)
}

// AlbumsOf is Albums for either kind.
func (d *Drive) AlbumsOf(ctx context.Context, userID, kind string) ([]Album, error) {
	if kind != AlbumPhotos && kind != AlbumMusic {
		return nil, ErrAlbumKind
	}
	rows, err := d.db.QueryContext(ctx, `SELECT a.id FROM albums a JOIN users o ON o.id = a.owner_id
		WHERE o.disabled_at IS NULL AND a.kind = ? AND (a.owner_id = ? OR a.id IN (SELECT album_id FROM album_members WHERE user_id = ?))
		ORDER BY a.updated_at DESC, a.id`, kind, userID, userID)
	if err != nil {
		return nil, err
	}
	var found []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		found = append(found, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Album{}
	for _, id := range found {
		a, err := d.AlbumInfo(ctx, userID, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// AlbumInfo describes one album to userID.
func (d *Drive) AlbumInfo(ctx context.Context, userID, albumID string) (Album, error) {
	a, role, err := d.albumFor(ctx, userID, albumID)
	if err != nil {
		return Album{}, err
	}
	items, err := d.albumItems(ctx, userID, albumID, "")
	if err != nil {
		return Album{}, err
	}
	out := Album{ID: a.id, Name: a.name, Kind: a.kind, Mine: role == roleOwner, CanAdd: role >= roleAdder, Count: len(items),
		CreatedAt: a.created, UpdatedAt: a.update}
	if err := d.db.QueryRowContext(ctx, `SELECT id, username, display_name FROM users WHERE id = ?`, a.owner).
		Scan(&out.Owner.ID, &out.Owner.Username, &out.Owner.DisplayName); err != nil {
		return Album{}, err
	}
	if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM album_members WHERE album_id = ?`, albumID).Scan(&out.Members); err != nil {
		return Album{}, err
	}
	if a.kind == AlbumMusic { // only a song with a picture stands for it, and one of each record
		if items, err = d.pictured(ctx, items); err != nil {
			return Album{}, err
		}
	}
	for _, it := range items { // the cover chosen, while it can be seen; else the newest
		if a.cover != nil && it.ID == *a.cover {
			out.CoverID = &it.ID
			break
		}
	}
	if out.CoverID == nil && len(items) > 0 {
		out.CoverID = &items[0].ID
	}
	out.Covers = []string{}
	if out.CoverID != nil {
		out.Covers = append(out.Covers, *out.CoverID)
	}
	for _, it := range items { // then the newest, as the album shows them
		if len(out.Covers) == 4 {
			break
		}
		if out.CoverID == nil || it.ID != *out.CoverID {
			out.Covers = append(out.Covers, it.ID)
		}
	}
	return out, nil
}

// pictured are the songs with a picture in them, the first of each record.
func (d *Drive) pictured(ctx context.Context, items []AlbumItem) ([]AlbumItem, error) {
	nodes := make([]Node, len(items))
	for i, it := range items {
		nodes[i] = it.Node
	}
	nodes, err := d.WithSongs(ctx, nodes)
	if err != nil {
		return nil, err
	}
	var out []AlbumItem
	seen := map[string]bool{}
	for i, n := range nodes {
		if n.Song == nil || !n.Song.Cover {
			continue
		}
		if record := n.Song.Album; record != "" && seen[record] {
			continue
		} else {
			seen[record] = true
		}
		out = append(out, items[i])
	}
	return out, nil
}

// ArrangeAlbum gives the songs of an album of music the order of ids, by its owner. Those not named come after them, as
// they were.
func (d *Drive) ArrangeAlbum(ctx context.Context, userID, albumID string, ids_ []string) error {
	a, role, err := d.albumFor(ctx, userID, albumID)
	if err != nil {
		return err
	}
	if role != roleOwner {
		return ErrAlbumOwnerOnly
	}
	if a.kind != AlbumMusic {
		return ErrAlbumKind
	}
	return d.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE album_items SET place = place + ? WHERE album_id = ?`, len(ids_), albumID); err != nil {
			return err
		}
		for i, id := range ids_ {
			if _, err := tx.ExecContext(ctx, `UPDATE album_items SET place = ? WHERE album_id = ? AND node_id = ?`, i, albumID, id); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE albums SET updated_at = ? WHERE id = ?`, d.now().UnixMilli(), albumID)
		return err
	})
}

// albumItems are what an album shows to viewerID, the newest taken first: of enabled owners, out of the
// trash and out of the vault, with no folder above them in the trash; and of the viewer's own, none in a
// folder they left out of Photos (K1726), nor, once they keep Photos to some folders, outside those.
// Someone else's is theirs to leave out, and a song is there because it was chosen by name. With only, just that one, if it shows: each picture of an album is
// asked for by itself, and must not read the whole album (ADR 0052).
func (d *Drive) albumItems(ctx context.Context, viewerID, albumID, only string) ([]AlbumItem, error) {
	one, args := ``, []any{albumID}
	if only != `` {
		one, args = ` AND i.node_id = ?`, append(args, only)
	}
	args = append(args, viewerID, viewerID, albumID)
	if only != `` {
		args = append(args, only)
	}
	// The folders the items are in, each once, and up from there: an album's photos are in a few.
	rows, err := d.db.QueryContext(ctx, `WITH RECURSIVE up(item, id) AS (
			SELECT DISTINCT n.parent_id, n.parent_id FROM album_items i CROSS JOIN nodes n WHERE n.id = i.node_id AND n.parent_id IS NOT NULL AND i.album_id = ?`+one+`
			UNION ALL
			SELECT up.item, n.parent_id FROM up JOIN nodes n ON n.id = up.id WHERE n.parent_id IS NOT NULL
		), dead AS (SELECT DISTINCT up.item FROM up CROSS JOIN nodes n WHERE n.id = up.id AND n.trashed_at IS NOT NULL),
		left_out AS (SELECT DISTINCT up.item FROM up JOIN type_exclusions x ON x.folder_id = up.id
			WHERE x.user_id = ? AND x.category IN ('images', 'videos')),
		kept_to AS (SELECT DISTINCT up.item FROM up JOIN type_inclusions k ON k.folder_id = up.id JOIN nodes f ON f.id = up.id
			WHERE (f.parent_id IS NOT NULL OR up.item = up.id) AND k.user_id = ? AND k.category IN ('images', 'videos'))
		SELECT `+prefixed("n.", nodeCols)+`, i.added_by, i.added_at FROM album_items i
		CROSS JOIN nodes n JOIN users u ON u.id = n.owner_id JOIN albums al ON al.id = i.album_id
		LEFT JOIN photo_facts p ON p.node_id = n.id AND p.rev = n.rev
		WHERE n.id = i.node_id AND i.album_id = ?`+one+` AND n.owner_id = i.added_by AND n.kind = 'file' AND u.disabled_at IS NULL
			AND (EXISTS (SELECT 1 FROM albums a WHERE a.id = i.album_id AND a.owner_id = i.added_by)
				OR EXISTS (SELECT 1 FROM album_members m WHERE m.album_id = i.album_id AND m.user_id = i.added_by AND m.can_add = 1))
			AND n.trashed_at IS NULL AND n.parent_id NOT IN (SELECT item FROM dead)
			AND (al.kind = 'music' OR NOT (n.owner_id = ? AND (n.parent_id IN (SELECT item FROM left_out)
				OR EXISTS (SELECT 1 FROM type_inclusions WHERE user_id = n.owner_id AND category IN ('images', 'videos')) AND n.parent_id NOT IN (SELECT item FROM kept_to))))`+notVault("n.")+`
		ORDER BY CASE WHEN al.kind = 'music' THEN i.place ELSE 0 END, COALESCE(p.taken_at, n.mtime) DESC, n.id`, append(args, viewerID)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlbumItem{}
	for rows.Next() {
		var it AlbumItem
		n := &it.Node
		if err := rows.Scan(&n.ID, &n.OwnerID, &n.ParentID, &n.Name, &n.Kind, &n.Size, &n.ContentHash, &n.Mime,
			&n.Rev, &n.Mtime, &n.CreatedAt, &n.TrashedAt, &n.EditedFrom, &it.AddedBy, &it.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// AlbumItems lists an album for userID. Someone else's items lose where they are and their hash:
// the album shares a photo, not the folder it is in.
func (d *Drive) AlbumItems(ctx context.Context, userID, albumID string) ([]AlbumItem, error) {
	if _, _, err := d.albumFor(ctx, userID, albumID); err != nil {
		return nil, err
	}
	items, err := d.albumItems(ctx, userID, albumID, "")
	if err != nil {
		return nil, err
	}
	nodes := make([]Node, len(items))
	for i, it := range items {
		nodes[i] = it.Node
	}
	if nodes, err = d.WithDurations(ctx, nodes); err != nil {
		return nil, err
	}
	if nodes, err = d.WithSongs(ctx, nodes); err != nil {
		return nil, err
	}
	for i := range items {
		items[i].Node = nodes[i]
		items[i].Mine = items[i].AddedBy == userID
		if !items[i].Mine {
			items[i].ParentID, items[i].ContentHash = nil, nil
			if items[i].Song != nil {
				items[i].Song.Folder = ""
			}
		}
	}
	return items, nil
}

// albumMedia says whether a node can be in an album of that kind: a photo or video, or a song, of userID's, not the vault's.
func (d *Drive) albumMedia(ctx context.Context, kind, userID, id string) (bool, error) {
	n, _, err := d.live(ctx, d.db, userID, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil || n.IsDir() {
		return false, err
	}
	c := Category(nodeMime(n), n.Name)
	if fits := c == CategoryImages || c == CategoryVideos; kind == AlbumMusic && c != CategoryAudio || kind != AlbumMusic && !fits {
		return false, nil
	}
	var sealed int
	if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM vault_items WHERE node_id = ?`, id).Scan(&sealed); err != nil {
		return false, err
	}
	return sealed == 0, nil
}

// AddToAlbum puts userID's own photos and videos among ids into an album they may add to. What
// cannot go in (someone else's, a document, a folder, the vault's, what does not exist) is counted,
// not added; an album never learns more about it than that it was refused.
func (d *Drive) AddToAlbum(ctx context.Context, userID, albumID string, ids_ []string) (added, skipped int, err error) {
	a, role, err := d.albumFor(ctx, userID, albumID)
	if err != nil {
		return 0, 0, err
	}
	if role < roleAdder {
		return 0, 0, ErrAlbumViewOnly
	}
	now := d.now().UnixMilli()
	seen := map[string]bool{}
	var fit []string
	for _, id := range ids_ {
		if seen[id] {
			continue
		}
		seen[id] = true
		ok, err := d.albumMedia(ctx, a.kind, userID, id)
		if err != nil {
			return 0, skipped, err
		}
		if !ok {
			skipped++
			continue
		}
		fit = append(fit, id)
	}
	// All in one transaction (K1774): one each, thousands took long on a hard disk.
	if d.beforeAlbumAdd != nil {
		d.beforeAlbumAdd()
	}
	err = d.inTx(ctx, func(tx *sql.Tx) error {
		// Asked again: they may have left meanwhile, and could not take out then what went in after that.
		if _, role, err := albumOn(ctx, tx, userID, albumID); err != nil {
			return err
		} else if role < roleAdder {
			return ErrAlbumViewOnly
		}
		added = 0
		var last int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(place), 0) FROM album_items WHERE album_id = ?`, albumID).Scan(&last); err != nil {
			return err
		}
		for _, id := range fit {
			last++
			// Of what is still where it was seen: one that went into the locked folder, the vault or the trash meanwhile stays out.
			res, err := tx.ExecContext(ctx, `INSERT INTO album_items (album_id, node_id, added_by, added_at, place)
				SELECT CAST(? AS TEXT), n.id, CAST(? AS TEXT), CAST(? AS BIGINT), CAST(? AS BIGINT) FROM nodes n
				WHERE n.id = ? AND n.owner_id = ? AND n.trashed_at IS NULL AND NOT EXISTS (SELECT 1 FROM vault_items v WHERE v.node_id = n.id)
				ON CONFLICT DO NOTHING`, albumID, userID, now, last, id, userID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				added++
			}
		}
		if added > 0 {
			_, err := tx.ExecContext(ctx, `UPDATE albums SET updated_at = ? WHERE id = ?`, now, albumID)
			return err
		}
		return nil
	})
	return added, skipped, err
}

// RemoveManyFromAlbum takes these out, in one transaction (K1774), by the rule of RemoveFromAlbum: the
// owner any, a member those they put in. It answers how many came out.
func (d *Drive) RemoveManyFromAlbum(ctx context.Context, userID, albumID string, nodeIDs []string) (int, error) {
	_, role, err := d.albumFor(ctx, userID, albumID)
	if err != nil {
		return 0, err
	}
	removed := 0
	err = d.inTx(ctx, func(tx *sql.Tx) error {
		removed = 0
		for _, id := range nodeIDs {
			q, args := `DELETE FROM album_items WHERE album_id = ? AND node_id = ?`, []any{albumID, id}
			if role != roleOwner {
				q, args = q+` AND added_by = ?`, append(args, userID)
			}
			res, err := tx.ExecContext(ctx, q, args...)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			removed += int(n)
		}
		return nil
	})
	return removed, err
}

// RemoveFromAlbum takes an item out; the file stays where it is. The owner may take out anything,
// a member what they put in.
func (d *Drive) RemoveFromAlbum(ctx context.Context, userID, albumID, nodeID string) error {
	_, role, err := d.albumFor(ctx, userID, albumID)
	if err != nil {
		return err
	}
	q, args := `DELETE FROM album_items WHERE album_id = ? AND node_id = ?`, []any{albumID, nodeID}
	if role != roleOwner {
		q, args = q+` AND added_by = ?`, append(args, userID)
	}
	res, err := d.db.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateAlbum renames an album or chooses its cover, by its owner. The cover must be in it.
func (d *Drive) UpdateAlbum(ctx context.Context, userID, albumID string, name, cover *string) error {
	_, role, err := d.albumFor(ctx, userID, albumID)
	if err != nil {
		return err
	}
	if role != roleOwner {
		return ErrAlbumOwnerOnly
	}
	if name != nil {
		clean, err := albumName(*name)
		if err != nil {
			return err
		}
		if _, err := d.db.ExecContext(ctx, `UPDATE albums SET name = ?, updated_at = ? WHERE id = ?`, clean, d.now().UnixMilli(), albumID); err != nil {
			return err
		}
	}
	if cover != nil {
		items, err := d.albumItems(ctx, userID, albumID, "")
		if err != nil {
			return err
		}
		found := false
		for _, it := range items {
			found = found || it.ID == *cover
		}
		if !found {
			return ErrNotFound
		}
		if _, err := d.db.ExecContext(ctx, `UPDATE albums SET cover_id = ? WHERE id = ?`, *cover, albumID); err != nil {
			return err
		}
	}
	return nil
}

// DeleteAlbum removes an album, by its owner. No file is touched.
func (d *Drive) DeleteAlbum(ctx context.Context, userID, albumID string) error {
	_, role, err := d.albumFor(ctx, userID, albumID)
	if err != nil {
		return err
	}
	if role != roleOwner {
		return ErrAlbumOwnerOnly
	}
	_, err = d.db.ExecContext(ctx, `DELETE FROM albums WHERE id = ?`, albumID)
	return err
}

// AlbumMembers lists whom an album is shared with. Everyone in it may see this.
func (d *Drive) AlbumMembers(ctx context.Context, userID, albumID string) ([]AlbumMember, error) {
	if _, _, err := d.albumFor(ctx, userID, albumID); err != nil {
		return nil, err
	}
	rows, err := d.db.QueryContext(ctx, `SELECT u.id, u.username, u.display_name, m.can_add FROM album_members m
		JOIN users u ON u.id = m.user_id WHERE m.album_id = ? ORDER BY u.username`, albumID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlbumMember{}
	for rows.Next() {
		var m AlbumMember
		if err := rows.Scan(&m.ID, &m.Username, &m.DisplayName, &m.CanAdd); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SharedAlbum is an album of mine that others see, and who, with what each may do.
type SharedAlbum struct {
	Album   Album         `json:"album"`
	Members []AlbumMember `json:"members"`
}

// AlbumsSharedByMe answers the albums the person owns that are shared with someone, the newest first:
// for the page of what is shared with people (the owner, 2026-12-12).
func (d *Drive) AlbumsSharedByMe(ctx context.Context, userID string) ([]SharedAlbum, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT a.id FROM albums a WHERE a.owner_id = ?
		AND EXISTS (SELECT 1 FROM album_members m WHERE m.album_id = a.id) ORDER BY a.updated_at DESC, a.id`, userID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []SharedAlbum{}
	for _, id := range ids {
		a, err := d.AlbumInfo(ctx, userID, id)
		if err != nil {
			return nil, err
		}
		ms, err := d.AlbumMembers(ctx, userID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, SharedAlbum{Album: a, Members: ms})
	}
	return out, nil
}

// ShareAlbum lets memberID see an album, and add their own photos if canAdd. Asked again, it
// changes what they may do.
func (d *Drive) ShareAlbum(ctx context.Context, userID, albumID, memberID string, canAdd bool) error {
	a, role, err := d.albumFor(ctx, userID, albumID)
	if err != nil {
		return err
	}
	if role != roleOwner {
		return ErrAlbumOwnerOnly
	}
	if memberID == a.owner {
		return ErrAlbumSelf
	}
	add := 0
	if canAdd {
		add = 1
	}
	return d.inTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO album_members (album_id, user_id, can_add, created_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (album_id, user_id) DO UPDATE SET can_add = excluded.can_add`, albumID, memberID, add, d.now().UnixMilli())
		if err == nil && !canAdd {
			// What they may no longer do, they may no longer have done: their photos stay theirs, and
			// leave with the right to add them.
			_, err = tx.ExecContext(ctx, `DELETE FROM album_items WHERE album_id = ? AND added_by = ?`, albumID, memberID)
		}
		return err
	})
}

// LeaveAlbum ends a membership, by the owner or by the member. What the member put in leaves with
// them: their photos are not shared any longer.
func (d *Drive) LeaveAlbum(ctx context.Context, userID, albumID, memberID string) error {
	_, role, err := d.albumFor(ctx, userID, albumID)
	if err != nil {
		return err
	}
	if role != roleOwner && memberID != userID {
		return ErrAlbumOwnerOnly
	}
	return d.inTx(ctx, func(tx *sql.Tx) error { // in turn with what they are putting in right now
		res, err := tx.ExecContext(ctx, `DELETE FROM album_members WHERE album_id = ? AND user_id = ?`, albumID, memberID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM album_items WHERE album_id = ? AND added_by = ?`, albumID, memberID)
		return err
	})
}

// AlbumItem is one of an album's, if it shows to userID; for its picture, which needs no file.
func (d *Drive) AlbumItem(ctx context.Context, userID, albumID, nodeID string) (Node, error) {
	if _, _, err := d.albumFor(ctx, userID, albumID); err != nil {
		return Node{}, err
	}
	items, err := d.albumItems(ctx, userID, albumID, nodeID)
	if err != nil {
		return Node{}, err
	}
	if len(items) == 0 {
		return Node{}, ErrNotFound
	}
	n, _, err := d.live(ctx, d.db, items[0].AddedBy, nodeID)
	return n, err
}

// OpenAlbumItem opens an item of an album for anyone in it, to see or download. Every condition of
// what the album shows is checked again here, not taken from a list seen earlier.
func (d *Drive) OpenAlbumItem(ctx context.Context, userID, albumID, nodeID string) (*os.File, Node, error) {
	from, err := d.albumItemOf(ctx, userID, albumID, nodeID)
	if err != nil {
		return nil, Node{}, err
	}
	return d.Open(ctx, from, nodeID)
}

// InAlbum is nil while userID is let into the album and nodeID is in it.
func (d *Drive) InAlbum(ctx context.Context, userID, albumID, nodeID string) error {
	_, err := d.albumItemOf(ctx, userID, albumID, nodeID)
	return err
}

// albumItemOf is who put nodeID in the album, for somebody who is let into it.
func (d *Drive) albumItemOf(ctx context.Context, userID, albumID, nodeID string) (string, error) {
	if _, _, err := d.albumFor(ctx, userID, albumID); err != nil {
		return "", err
	}
	items, err := d.albumItems(ctx, userID, albumID, nodeID)
	if err != nil {
		return "", err
	}
	for _, it := range items {
		if it.ID == nodeID {
			return it.AddedBy, nil
		}
	}
	return "", ErrNotFound
}
