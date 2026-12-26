package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/keptbox/keptbox/server/internal/ids"
)

// Passkey is what the owner sees of a registered passkey.
type Passkey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt *int64 `json:"last_used_at"`
}

// PasskeyUser adapts an account to the webauthn library.
type PasskeyUser struct {
	User   User
	handle []byte
	creds  []webauthn.Credential
}

func (p *PasskeyUser) WebAuthnID() []byte                         { return p.handle }
func (p *PasskeyUser) WebAuthnName() string                       { return p.User.Username }
func (p *PasskeyUser) WebAuthnDisplayName() string                { return p.User.DisplayName }
func (p *PasskeyUser) WebAuthnCredentials() []webauthn.Credential { return p.creds }

// PasskeyUserFor loads an account with its passkeys, giving it a random
// user handle on first use.
func (s *Service) PasskeyUserFor(ctx context.Context, u User) (*PasskeyUser, error) {
	var handle []byte
	if err := s.db.QueryRowContext(ctx, `SELECT webauthn_id FROM users WHERE id = ?`, u.ID).Scan(&handle); err != nil {
		return nil, err
	}
	if len(handle) == 0 {
		handle = make([]byte, 32)
		if _, err := rand.Read(handle); err != nil {
			return nil, err
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE users SET webauthn_id = ? WHERE id = ? AND webauthn_id IS NULL`, handle, u.ID); err != nil {
			return nil, err
		}
		if err := s.db.QueryRowContext(ctx, `SELECT webauthn_id FROM users WHERE id = ?`, u.ID).Scan(&handle); err != nil {
			return nil, err
		}
	}
	creds, err := s.credentials(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	return &PasskeyUser{User: u, handle: handle, creds: creds}, nil
}

// PasskeyUserByHandle finds the account a passkey's user handle belongs to.
func (s *Service) PasskeyUserByHandle(ctx context.Context, handle []byte) (*PasskeyUser, error) {
	if len(handle) == 0 {
		return nil, ErrBadCredentials
	}
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE webauthn_id = ?`, handle).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBadCredentials
	}
	if err != nil {
		return nil, err
	}
	u, err := s.User(ctx, id)
	if err != nil {
		return nil, err
	}
	creds, err := s.credentials(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	return &PasskeyUser{User: u, handle: handle, creds: creds}, nil
}

func (s *Service) credentials(ctx context.Context, userID string) ([]webauthn.Credential, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT credential FROM passkeys WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []webauthn.Credential
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, fmt.Errorf("stored passkey is corrupt: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// AddPasskey stores a newly registered credential, while the session that asks is there.
func (s *Service) AddPasskey(ctx context.Context, userID, session, name string, c *webauthn.Credential) (Passkey, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Passkey"
	}
	if len(name) > 100 {
		name = name[:100]
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return Passkey{}, err
	}
	p := Passkey{ID: ids.New(), Name: name, CreatedAt: s.now().UnixMilli()}
	err = s.whileIn(ctx, userID, session, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO passkeys (id, user_id, credential_id, credential, name, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			p.ID, userID, c.ID, string(raw), name, p.CreatedAt)
		return err
	})
	return p, err
}

// UpdatePasskeyUse saves the credential after a sign-in (new sign counter
// and flags) and when it was used.
func (s *Service) UpdatePasskeyUse(ctx context.Context, userID string, c *webauthn.Credential) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE passkeys SET credential = ?, last_used_at = ? WHERE credential_id = ? AND user_id = ?`,
		string(raw), s.now().UnixMilli(), c.ID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBadCredentials // deleted since it was looked up
	}
	return nil
}

func (s *Service) Passkeys(ctx context.Context, userID string) ([]Passkey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, created_at, last_used_at FROM passkeys WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Passkey{}
	for rows.Next() {
		var p Passkey
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedAt, &p.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) DeletePasskey(ctx context.Context, userID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM passkeys WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
