package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/ids"
)

// App passwords let programs that cannot sign in interactively (WebDAV
// clients, rclone, file managers) use an account. Each is a random 160-bit
// secret, shown once, revocable on its own. Being high-entropy, they are
// stored as SHA-256 hashes: a slow password hash on every WebDAV request
// (clients send many) would overload a small server, and is not needed for
// secrets nobody can guess.

type AppPassword struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt *int64 `json:"last_used_at"`
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// newAppSecret returns e.g. "abcd-efgh-ijkl-mnop-qrst-uvwx-yz23-4567".
func newAppSecret() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	s := strings.ToLower(b32.EncodeToString(b)) // 32 characters
	var parts []string
	for i := 0; i < len(s); i += 4 {
		parts = append(parts, s[i:i+4])
	}
	return strings.Join(parts, "-")
}

// normalizeAppSecret accepts the secret however it was typed: with or
// without dashes or spaces, in any case.
func normalizeAppSecret(s string) string {
	return strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
}

// CreateAppPassword makes a new app password and returns it with its secret, while the session that asks is there.
func (s *Service) CreateAppPassword(ctx context.Context, userID, session, name string) (AppPassword, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return AppPassword{}, "", fmt.Errorf("%w: give the app password a name of up to 100 characters, e.g. “Laptop”", ErrInvalidInput)
	}
	secret := newAppSecret()
	a := AppPassword{ID: ids.New(), Name: name, CreatedAt: s.now().UnixMilli()}
	err := s.whileIn(ctx, userID, session, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO app_passwords (id, user_id, name, hash, created_at) VALUES (?, ?, ?, ?, ?)`,
			a.ID, userID, name, hashToken(normalizeAppSecret(secret)), a.CreatedAt)
		return err
	})
	if err != nil {
		return AppPassword{}, "", err
	}
	return a, secret, nil
}

// RenameAppPassword changes what an app password is called, not the secret.
func (s *Service) RenameAppPassword(ctx context.Context, userID, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return fmt.Errorf("%w: give the app password a name of up to 100 characters", ErrInvalidInput)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE app_passwords SET name = ? WHERE id = ? AND user_id = ?`, name, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) AppPasswords(ctx context.Context, userID string) ([]AppPassword, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, created_at, last_used_at FROM app_passwords WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AppPassword{}
	for rows.Next() {
		var a AppPassword
		if err := rows.Scan(&a.ID, &a.Name, &a.CreatedAt, &a.LastUsedAt); err != nil {
			return nil, err
		}
		if a.LastUsedAt != nil {
			*a.LastUsedAt = s.lastUsed(used{app: a.ID}, *a.LastUsedAt)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Service) DeleteAppPassword(ctx context.Context, userID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM app_passwords WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AuthenticateApp checks a username (or email) and an app password. The
// account's real password is not accepted here.
func (s *Service) AuthenticateApp(ctx context.Context, login, secret string) (User, error) {
	login = strings.TrimSpace(login)
	norm := normalizeAppSecret(secret)
	if login == "" || len(norm) != 32 {
		return User{}, ErrBadCredentials
	}
	var userID, passID string
	var lastUsed sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT u.id, a.id, a.last_used_at FROM app_passwords a JOIN users u ON u.id = a.user_id
		WHERE a.hash = ? AND (lower(u.username) = lower(?) OR lower(u.email) = lower(?))`,
		hashToken(norm), login, login).Scan(&userID, &passID, &lastUsed)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrBadCredentials
	}
	if err != nil {
		return User{}, err
	}
	u, err := s.User(ctx, userID)
	if err != nil {
		return User{}, err
	}
	if u.Disabled {
		return User{}, ErrBadCredentials
	}
	now := s.now()
	s.note(used{app: passID}, now, !lastUsed.Valid || now.Sub(time.UnixMilli(lastUsed.Int64)) > touchInterval)
	return u, nil
}
