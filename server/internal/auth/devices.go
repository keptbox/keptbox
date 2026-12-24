package auth

import (
	"cmp"
	"context"
	"slices"
)

// A Device is a signed-in session, as its owner sees it. ID is the start of
// the hash of the token: enough to name it, useless to sign in with.
type Device struct {
	ID         string `json:"id"`
	UserAgent  string `json:"user_agent"`
	IP         string `json:"ip"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	Current    bool   `json:"current"`
}

const deviceIDLen = 16

// Devices lists the user's sessions, most recently used first.
func (s *Service) Devices(ctx context.Context, userID, currentToken string) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT token_hash, user_agent, ip, created_at, last_seen_at FROM sessions
		WHERE user_id = ? AND expires_at > ?`, userID, s.now().UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	current := hashToken(currentToken)
	out := []Device{}
	for rows.Next() {
		var d Device
		var hash string
		if err := rows.Scan(&hash, &d.UserAgent, &d.IP, &d.CreatedAt, &d.LastSeenAt); err != nil {
			return nil, err
		}
		d.LastSeenAt = s.lastUsed(used{session: hash}, d.LastSeenAt)
		d.ID, d.Current = hash[:deviceIDLen], hash == current
		out = append(out, d)
	}
	slices.SortStableFunc(out, func(a, b Device) int { return cmp.Compare(b.LastSeenAt, a.LastSeenAt) })
	return out, rows.Err()
}

// SignOutDevice ends one of the user's own sessions.
func (s *Service) SignOutDevice(ctx context.Context, userID, id string) error {
	if len(id) != deviceIDLen {
		return ErrNotFound
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND substr(token_hash, 1, ?) = ?`, userID, deviceIDLen, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SignOutOthers ends all of the user's sessions but this one.
func (s *Service) SignOutOthers(ctx context.Context, userID, keepToken string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash != ?`, userID, hashToken(keepToken))
	return err
}

// RemoveAppPasswords turns off all of the user's app passwords.
func (s *Service) RemoveAppPasswords(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM app_passwords WHERE user_id = ?`, userID)
	return err
}
