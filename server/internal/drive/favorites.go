package drive

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// ErrNotFavorable is for what cannot have a heart: the top of someone's files, or the vault, whose
// items are sealed and are the vault's to show.
var ErrNotFavorable = errors.New("this cannot be a favorite")

// reachable returns a node this person can get at: their own, or inside a folder shared with them.
// Nothing in the trash, nothing of anyone else.
func (d *Drive) reachable(ctx context.Context, userID, id string) (Node, error) {
	if n, _, err := d.live(ctx, d.db, userID, id); err == nil {
		return n, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Node{}, err
	}
	owner, root, ok, err := d.SharedScope(ctx, userID, id)
	if err != nil {
		return Node{}, err
	}
	if !ok {
		return Node{}, ErrNotFound
	}
	return d.GetWithin(ctx, owner, root, id)
}

// SetFavorite puts a heart on a node or takes it off, for this person only.
func (d *Drive) SetFavorite(ctx context.Context, userID, id string, on bool) error {
	if !on { // always allowed: what is gone from sight must still be able to lose its heart
		_, err := d.db.ExecContext(ctx, `DELETE FROM favorites WHERE user_id = ? AND node_id = ?`, userID, id)
		return err
	}
	if err := d.favorable(ctx, userID, id); err != nil {
		return err
	}
	_, err := d.db.ExecContext(ctx, `INSERT INTO favorites (user_id, node_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, userID, id, d.now().UnixMilli())
	return err
}

// SetFavorites marks these, or unmarks them, in one transaction (K1774): one each, thousands took long
// on a hard disk. Those that may not be marked are answered with why; the rest are marked.
func (d *Drive) SetFavorites(ctx context.Context, userID string, ids []string, on bool) ([]string, []TrashRefusal, error) {
	done, refused := []string{}, []TrashRefusal{}
	for _, id := range ids {
		if on {
			if err := d.favorable(ctx, userID, id); err != nil {
				refused = append(refused, TrashRefusal{ID: id, Err: err})
				continue
			}
		}
		done = append(done, id)
	}
	now := d.now().UnixMilli()
	err := d.inTx(ctx, func(tx *sql.Tx) error {
		for _, id := range done {
			q, args := `DELETE FROM favorites WHERE user_id = ? AND node_id = ?`, []any{userID, id}
			if on {
				q, args = `INSERT INTO favorites (user_id, node_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, []any{userID, id, now}
			}
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return done, refused, nil
}

// favorable says why this may not be marked, or nil: what the person reaches, not the root, not the vault.
func (d *Drive) favorable(ctx context.Context, userID, id string) error {
	n, err := d.reachable(ctx, userID, id)
	if err != nil {
		return err
	}
	if n.ParentID == nil {
		return ErrNotFavorable
	}
	var sealed int
	if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM vault_items WHERE node_id = ?`, id).Scan(&sealed); err != nil {
		return err
	}
	if sealed > 0 {
		return ErrNotFavorable
	}
	if vault, err := d.IsVaultFolder(ctx, n.OwnerID, id); err != nil {
		return err
	} else if vault {
		return ErrNotFavorable
	}
	return nil
}

// Favorites lists what this person marked, the newest mark first. What went to the trash, or a shared
// folder they are no longer in, is left out, and comes back with its heart if it comes back.
func (d *Drive) Favorites(ctx context.Context, userID string, limit int) ([]Node, error) {
	nodes, err := scanNodes(d.db.QueryContext(ctx, `SELECT `+prefixed("n.", nodeCols)+` FROM favorites f JOIN nodes n ON n.id = f.node_id
		WHERE f.user_id = ? AND n.trashed_at IS NULL`+notVault("n.")+` ORDER BY f.created_at DESC, n.id`, userID))
	if err != nil {
		return nil, err
	}
	out := []Node{}
	for _, n := range nodes {
		if len(out) == limit {
			break
		}
		if _, err := d.reachable(ctx, userID, n.ID); errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return nil, err
		}
		n.Favorite = true
		out = append(out, n)
	}
	return out, nil
}

// WithFavorites marks in a list what this person has a heart on.
func (d *Drive) WithFavorites(ctx context.Context, userID string, nodes []Node) ([]Node, error) {
	var ids []any
	at := map[string]int{}
	for i, n := range nodes {
		ids = append(ids, n.ID)
		at[n.ID] = i
	}
	for len(ids) > 0 { // SQLite takes a limited number of parameters
		part := ids[:min(len(ids), 500)]
		ids = ids[len(part):]
		rows, err := d.db.QueryContext(ctx, `SELECT node_id FROM favorites WHERE user_id = ? AND node_id IN (?`+strings.Repeat(",?", len(part)-1)+`)`, append([]any{userID}, part...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			nodes[at[id]].Favorite = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return nodes, nil
}
