package drive

import (
	"cmp"
	"context"
	"encoding/json"
	"time"
)

// Phone is what one phone of a person backs up besides its photos: its app's own words, which the server only keeps
// (ADR 0110). A new phone reads them and offers the same.
type Phone struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Folders   json.RawMessage `json:"folders"`
	UpdatedAt int64           `json:"updated_at"`
}

// mostPhones is how many are kept for one person: whoever installs the app again and again has a new one each time.
const mostPhones = 20

// Phones lists a person's phones, the one that wrote last first.
func (d *Drive) Phones(ctx context.Context, userID string) ([]Phone, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id, name, folders, updated_at FROM phones WHERE user_id = ? ORDER BY updated_at DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Phone{}
	for rows.Next() {
		var p Phone
		var folders string
		if err := rows.Scan(&p.ID, &p.Name, &folders, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.Folders = json.RawMessage(folders)
		out = append(out, p)
	}
	return out, rows.Err()
}

// KeepPhone writes down what a phone backs up, in place of what it said before. Of too many the oldest go.
func (d *Drive) KeepPhone(ctx context.Context, userID string, p Phone) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO phones (user_id, id, name, folders, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (user_id, id) DO UPDATE SET name = excluded.name, folders = excluded.folders, updated_at = excluded.updated_at`,
		userID, p.ID, p.Name, string(p.Folders), time.Now().UnixMilli()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM phones WHERE user_id = ? AND id <> ? AND id NOT IN (
		SELECT id FROM phones WHERE user_id = ? AND id <> ? ORDER BY updated_at DESC, id LIMIT ?)`, userID, p.ID, userID, p.ID, mostPhones-1); err != nil {
		return err
	}
	return tx.Commit()
}

// ForgetPhone removes what a phone said.
func (d *Drive) ForgetPhone(ctx context.Context, userID, id string) error {
	res, err := d.db.ExecContext(ctx, `DELETE FROM phones WHERE user_id = ? AND id = ?`, userID, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrNotFound)
	}
	return nil
}
