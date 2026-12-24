package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"

	"github.com/keptbox/keptbox/server/internal/ids"
)

// The key a phone opens the locked folder with (ADR 0064). It belongs to one session, so signing out, ending the
// session from another device or changing the password there ends it too. Only a hash is stored, as of session tokens.

// NewLockedKey makes this session's key, in place of one it had.
func (s *Service) NewLockedKey(ctx context.Context, token string) (string, error) {
	key := ids.Token()
	res, err := s.db.ExecContext(ctx, `UPDATE sessions SET locked_key = ? WHERE token_hash = ?`, hashToken(key), hashToken(token))
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return "", errors.Join(err, ErrSessionNotFound)
	}
	return key, nil
}

// DropLockedKey ends this session's key.
func (s *Service) DropLockedKey(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET locked_key = NULL WHERE token_hash = ?`, hashToken(token))
	return err
}

func (s *Service) lockedKey(ctx context.Context, token string) (string, error) {
	var hash sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT locked_key FROM sessions WHERE token_hash = ?`, hashToken(token)).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return hash.String, err
}

// HasLockedKey says whether this session has a key.
func (s *Service) HasLockedKey(ctx context.Context, token string) (bool, error) {
	hash, err := s.lockedKey(ctx, token)
	return hash != "", err
}

// CheckLockedKey says whether key is this session's.
func (s *Service) CheckLockedKey(ctx context.Context, token, key string) (bool, error) {
	hash, err := s.lockedKey(ctx, token)
	if err != nil || hash == "" || key == "" {
		return false, err
	}
	return subtle.ConstantTimeCompare([]byte(hash), []byte(hashToken(key))) == 1, nil
}
