package drive

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Only photos whose owner lets them be looked into (ADR 0082), for a query whose photo is n.
const (
	wantsPeople = ` AND n.owner_id NOT IN (SELECT id FROM users WHERE find_people = 0)`
	wantsTexts  = ` AND n.owner_id NOT IN (SELECT id FROM users WHERE read_texts = 0)`
)

// PhotoReading is whether faces are looked for and text is read in a person's own photos, as they chose. Both also
// need the administrator to have turned them on for the server.
func (d *Drive) PhotoReading(ctx context.Context, userID string) (people, texts bool, err error) {
	return photoReading(ctx, d.db, userID)
}

func photoReading(ctx context.Context, q querier, userID string) (people, texts bool, err error) {
	var p, t int
	err = q.QueryRowContext(ctx, `SELECT find_people, read_texts FROM users WHERE id = ?`, userID).Scan(&p, &t)
	return p != 0, t != 0, err
}

// SetPhotoReading keeps a person's choice; nil leaves one as it is. What was found is deleted with the choice against
// it: the text of their photos, or the faces and the people made of them, with the names given to them.
func (d *Drive) SetPhotoReading(ctx context.Context, userID string, people, texts *bool) error {
	d.faceMu.Lock() // no face is being put with a person meanwhile
	defer d.faceMu.Unlock()
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		run := func(query string, args ...any) error {
			_, err := tx.ExecContext(ctx, query, args...)
			return err
		}
		if people != nil {
			if err := run(`UPDATE users SET find_people = ? WHERE id = ?`, oneIf(*people), userID); err != nil {
				return nil, err
			}
			if !*people {
				for _, query := range []string{
					`DELETE FROM faces WHERE owner_id = ?`,
					`DELETE FROM people WHERE owner_id = ?`,
					`DELETE FROM face_scans WHERE node_id IN (SELECT id FROM nodes WHERE owner_id = ?)`,
				} {
					if err := run(query, userID); err != nil {
						return nil, fmt.Errorf("faces of their photos: %w", err)
					}
				}
			}
		}
		if texts != nil {
			if err := run(`UPDATE users SET read_texts = ? WHERE id = ?`, oneIf(*texts), userID); err != nil {
				return nil, err
			}
			if !*texts {
				// The words go with their row, by a trigger.
				if err := run(`DELETE FROM content_index WHERE looked_rev <> 0 AND node_id IN (SELECT id FROM nodes WHERE owner_id = ?)`, userID); err != nil {
					return nil, fmt.Errorf("text of their photos: %w", err)
				}
			}
		}
		return nil, nil
	})
	if err != nil {
		return err
	}
	d.facesCount.Delete(userID)
	d.WakeFaces()
	d.WakeTexts()
	return nil
}

func oneIf(yes bool) int {
	if yes {
		return 1
	}
	return 0
}

// stillWanted says whether n's owner lets this be kept. Asked within the change that would keep it: they may have
// turned it off while the photo was looked into.
func stillWanted(ctx context.Context, tx *sql.Tx, n Node, texts bool) (bool, error) {
	p, t, err := photoReading(ctx, tx, n.OwnerID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if texts {
		return t, err
	}
	return p, err
}
