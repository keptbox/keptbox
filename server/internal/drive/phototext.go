package drive

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// The text in photos (ADR 0071): read by a helper beside the server when the administrator turned it on, and kept in
// the index the documents' text is in, so that one search finds both.

// maxPhotoText is as much of a photo's text as is kept: a full page of a book is a tenth of it.
const maxPhotoText = 32 << 10

// PhotoTextOn is whether photos are read for text. Off until it is turned on: it is hours of work in a big library.
func (d *Drive) PhotoTextOn(ctx context.Context) (bool, error) {
	var v string
	err := d.db.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'photo_text'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "on", err
}

// SetPhotoText turns it on or off. What was read stays in the search either way.
func (d *Drive) SetPhotoText(ctx context.Context, on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	_, err := d.db.ExecContext(ctx, `INSERT INTO server_settings (key, value) VALUES ('photo_text', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, v)
	if err == nil {
		d.WakeTexts()
	}
	return err
}

// WakeTexts says there may be photos to read, or that reading was turned on or off. It never waits.
func (d *Drive) WakeTexts() {
	select {
	case d.texts <- struct{}{}:
	default:
	}
}

// TextsWakes is where the reading hears it.
func (d *Drive) TextsWakes() <-chan struct{} { return d.texts }

// Photos with a prepared preview: one without is read once it has one. Nothing in the trash, the locked folder or the
// vault, no video. What lies in a folder in the trash is left out where it is used.
const textPhotos = ` FROM photo_facts p JOIN nodes n ON n.id = p.node_id LEFT JOIN content_index c ON c.node_id = n.id
	WHERE p.rev = n.rev AND n.kind = 'file' AND n.trashed_at IS NULL AND n.mime LIKE 'image/%'`

// PhotosToRead answers photos not looked at for text at their revision, the newest first.
func (d *Drive) PhotosToRead(ctx context.Context, limit int) ([]Node, error) {
	return scanNodes(d.db.QueryContext(ctx, `SELECT `+prefixed("n.", nodeCols)+textPhotos+` AND p.prepared_rev = p.rev
		AND (c.looked_rev IS NULL OR c.looked_rev <> n.rev)`+notVault("n.")+notInTrashedFolder("n.")+wantsTexts+`
		ORDER BY p.taken_at IS NULL, p.taken_at DESC, n.mtime DESC LIMIT ?`, limit))
}

// SavePhotoText keeps the text read in n at its revision; "" when there is none, and it is not read again.
func (d *Drive) SavePhotoText(ctx context.Context, n Node, text string) error {
	if len(text) > maxPhotoText {
		text = text[:maxPhotoText]
	}
	return d.storeText(ctx, n, strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), ""), true)
}

// PhotosRead is how many photos of the whole server were looked at for text, and of how many.
func (d *Drive) PhotosRead(ctx context.Context) (done, total int, err error) {
	err = d.db.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN c.looked_rev = n.rev THEN 1 END)`+textPhotos+notVault("n.")+notInTrashedFolder("n.")+wantsTexts).Scan(&total, &done)
	return done, total, err
}

// photoText is the text read in a photo at this revision, "" when there is none.
func (d *Drive) photoText(ctx context.Context, n Node) (string, error) {
	var text string
	err := d.db.QueryRowContext(ctx, `SELECT f.body FROM content_index c JOIN content_fts f ON f.`+d.docKey()+` = c.doc
		WHERE c.node_id = ? AND c.looked_rev = ?`, n.ID, n.Rev).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return text, err
}

// docKey is what the index's rows are told apart by: SQLite's own number, or PostgreSQL's column.
func (d *Drive) docKey() string {
	if d.postgres {
		return "doc"
	}
	return "rowid"
}
