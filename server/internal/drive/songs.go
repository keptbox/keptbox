package drive

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/keptbox/keptbox/server/internal/tags"
)

// Song is what a music file says about itself (ADR 0077), and the name of the folder it lies in, for one that says nothing.
type Song struct {
	Title       string `json:"title,omitempty"`
	Artist      string `json:"artist,omitempty"`
	Album       string `json:"album,omitempty"`
	AlbumArtist string `json:"album_artist,omitempty"`
	Track       int    `json:"track,omitempty"`
	Disc        int    `json:"disc,omitempty"`
	Year        int    `json:"year,omitempty"`
	Cover       bool   `json:"cover,omitempty"` // the file has a picture: its thumbnail
	Folder      string `json:"folder,omitempty"`
	DurationMs  int64  `json:"duration_ms,omitempty"`
}

func (n Node) isSong() bool {
	mime := ""
	if n.Mime != nil {
		mime = *n.Mime
	}
	return Category(mime, n.Name) == CategoryAudio
}

var songsWaiting = `SELECT ` + prefixed("n.", nodeCols) + `
	FROM nodes n WHERE n.kind = 'file' AND n.trashed_at IS NULL AND n.facts_rev <> n.rev AND n.category = 'audio' AND n.id > ?
	ORDER BY n.id LIMIT 100`

// IndexSongs reads what the songs say that changed since they were last read, and returns how many it read.
func (d *Drive) IndexSongs(ctx context.Context) (int, error) {
	done, after := 0, ""
	for {
		batch, err := scanNodes(d.db.QueryContext(ctx, songsWaiting, after))
		if err != nil || len(batch) == 0 {
			return done, err
		}
		var nodes []Node
		var read []tags.Song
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
			var song tags.Song // the vault's say nothing
			if !in {
				f, _, err := d.Open(ctx, n.OwnerID, n.ID)
				if errors.Is(err, ErrNotFound) || errors.Is(err, ErrBusy) {
					continue
				}
				if err == nil {
					song = tags.Read(f)
					f.Close()
				}
			}
			nodes, read = append(nodes, n), append(read, song)
		}
		if err := d.storeSongs(ctx, nodes, read); err != nil {
			return done, err
		}
		done += len(nodes)
	}
}

func (d *Drive) storeSongs(ctx context.Context, nodes []Node, read []tags.Song) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, n := range nodes {
		s, cover := read[i], 0
		if s.Picture {
			cover = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO songs (node_id, rev, title, artist, album, album_artist, track, disc, year, cover, duration_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (node_id) DO UPDATE SET rev = excluded.rev, title = excluded.title, artist = excluded.artist, album = excluded.album,
				album_artist = excluded.album_artist, track = excluded.track, disc = excluded.disc, year = excluded.year, cover = excluded.cover, duration_ms = excluded.duration_ms`,
			n.ID, n.Rev, s.Title, s.Artist, s.Album, s.AlbumArtist, s.Track, s.Disc, s.Year, cover, s.Length); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET facts_rev = ? WHERE id = ?`, n.Rev, n.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// WithSongs fills Song for the music files that were read.
func (d *Drive) WithSongs(ctx context.Context, nodes []Node) ([]Node, error) {
	var ids []any
	at := map[string]int{}
	for i, n := range nodes {
		if !n.IsDir() && n.isSong() {
			ids = append(ids, n.ID)
			at[n.ID] = i
		}
	}
	for len(ids) > 0 { // SQLite takes a limited number of parameters
		part := ids[:min(len(ids), 500)]
		ids = ids[len(part):]
		rows, err := d.db.QueryContext(ctx, `SELECT s.node_id, s.title, s.artist, s.album, s.album_artist, s.track, s.disc, s.year, s.cover, s.duration_ms, p.name
			FROM songs s JOIN nodes n ON n.id = s.node_id LEFT JOIN nodes p ON p.id = n.parent_id
			WHERE s.rev = n.rev AND s.node_id IN (?`+strings.Repeat(",?", len(part)-1)+`)`, part...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var s Song
			var folder sql.NullString
			if err := rows.Scan(&id, &s.Title, &s.Artist, &s.Album, &s.AlbumArtist, &s.Track, &s.Disc, &s.Year, &s.Cover, &s.DurationMs, &folder); err != nil {
				rows.Close()
				return nil, err
			}
			s.Folder = folder.String
			nodes[at[id]].Song = &s
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return nodes, nil
}
