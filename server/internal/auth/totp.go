package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Two-factor sign-in with time-based codes (RFC 6238), ADR 0020. Optional, per
// account. It guards the password; passkeys are two factors in themselves, and
// app passwords are random secrets of their own.

var (
	ErrTOTPRequired = errors.New("enter the code from your authenticator app")
	ErrBadCode      = errors.New("this code is not right")
	ErrTOTPOn       = errors.New("two-factor sign-in is already on")
	ErrTOTPOff      = errors.New("two-factor sign-in is not on")
	ErrTOTPBegin    = errors.New("this took too long, or began elsewhere: start again")
)

const (
	totpPeriod    = 30
	totpDigits    = 6
	totpWindow    = 1 // steps either side, for clocks that differ a little
	recoveryCodes = 10
)

var totpB32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func hotp(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// matchStep returns the step a code belongs to, newest first, or 0.
func matchStep(secret []byte, code string, now int64) int64 {
	step := now / totpPeriod
	var found int64
	for s := step - totpWindow; s <= step+totpWindow; s++ {
		if subtle.ConstantTimeCompare([]byte(hotp(secret, s)), []byte(code)) == 1 {
			found = s
		}
	}
	return found
}

// CheckPassword asks for the password again before something that matters, in case a session
// was left open or stolen.
func (s *Service) CheckPassword(ctx context.Context, userID, password string) error {
	return s.checkOwnPassword(ctx, userID, password)
}

func (s *Service) checkOwnPassword(ctx context.Context, userID, password string) error {
	var hash sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&hash); err != nil {
		return err
	}
	if !hash.Valid {
		return ErrNoPassword // never passes for nothing (review A3)
	}
	ok, err := VerifyPassword(hash.String, password)
	if err != nil {
		return err
	}
	if !ok {
		return ErrWrongPassword
	}
	return nil
}

// TOTPEnabled reports whether the account asks for a code.
func (s *Service) TOTPEnabled(ctx context.Context, userID string) (bool, error) {
	var at sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT enabled_at FROM totp WHERE user_id = ?`, userID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return at.Valid, err
}

// totpBegun is how long there is for the first code after the password was typed.
const totpBegun = 15 * time.Minute

// totpDrop forgets one that was begun and not ended.
func totpDrop(ctx context.Context, tx *sql.Tx, userID string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM totp WHERE user_id = ? AND enabled_at IS NULL`, userID)
	return err
}

// TOTPStart makes a new secret. It counts only after TOTPConfirm, in the same session.
func (s *Service) TOTPStart(ctx context.Context, u User, session, password string) (secret, uri string, err error) {
	if err := s.checkOwnPassword(ctx, u.ID, password); err != nil {
		return "", "", err
	}
	if on, err := s.TOTPEnabled(ctx, u.ID); err != nil {
		return "", "", err
	} else if on {
		return "", "", ErrTOTPOn
	}
	raw := make([]byte, 20)
	rand.Read(raw)
	secret = totpB32.EncodeToString(raw)
	// Not over one turned on since the look above: that would turn it off.
	if err := s.whileIn(ctx, u.ID, session, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO totp (user_id, secret, started_by, started_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET secret = excluded.secret, last_step = 0, started_by = excluded.started_by, started_at = excluded.started_at
			WHERE totp.enabled_at IS NULL`, u.ID, secret, hashToken(session), s.now().UnixMilli())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrTOTPOn
		}
		return nil
	}); err != nil {
		return "", "", err
	}
	label := url.PathEscape("KeptBox:" + u.Username)
	return secret, fmt.Sprintf("otpauth://totp/%s?secret=%s&issuer=KeptBox&period=%d&digits=%d", label, secret, totpPeriod, totpDigits), nil
}

func recoveryCode() string {
	raw := make([]byte, 7)
	rand.Read(raw)
	c := strings.ToLower(totpB32.EncodeToString(raw))[:10]
	return c[:5] + "-" + c[5:]
}

func normalRecovery(code string) string {
	return strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(code, "-", ""), " ", ""))
}

// TOTPConfirm turns it on with a first code, and returns recovery codes to show once.
func (s *Service) TOTPConfirm(ctx context.Context, userID, session, code string) ([]string, error) {
	var encoded string
	var by sql.NullString
	var at, begun sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT secret, enabled_at, started_by, started_at FROM totp WHERE user_id = ?`, userID).Scan(&encoded, &at, &by, &begun)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTOTPOff
	}
	if err != nil {
		return nil, err
	}
	if at.Valid {
		return nil, ErrTOTPOn
	}
	if since := s.now().Sub(time.UnixMilli(begun.Int64)); by.String != hashToken(session) || since > totpBegun || since < -totpBegun {
		return nil, ErrTOTPBegin
	}
	secret, err := totpB32.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	step := matchStep(secret, strings.TrimSpace(code), s.now().Unix())
	if step == 0 {
		return nil, ErrBadCode
	}
	codes := make([]string, recoveryCodes)
	err = s.whileIn(ctx, userID, session, func(tx *sql.Tx) error {
		// Only the secret the code was checked against, and once: a second confirmation would leave the recovery codes
		// of the first one worthless.
		res, err := tx.ExecContext(ctx, `UPDATE totp SET enabled_at = ?, last_step = ? WHERE user_id = ? AND enabled_at IS NULL AND secret = ?`, s.now().UnixMilli(), step, userID, encoded)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrTOTPOn
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM totp_recovery WHERE user_id = ?`, userID); err != nil {
			return err
		}
		for i := range codes {
			codes[i] = recoveryCode()
			if _, err := tx.ExecContext(ctx, `INSERT INTO totp_recovery (user_id, code_hash) VALUES (?, ?)`, userID, hashToken(normalRecovery(codes[i]))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// TOTPVerify checks a code at sign-in: from the app, or a recovery code. Each
// works once: a code seen over someone's shoulder is of no use afterwards.
func (s *Service) TOTPVerify(ctx context.Context, userID, code string) error {
	code = strings.TrimSpace(code)
	var encoded string
	if err := s.db.QueryRowContext(ctx, `SELECT secret FROM totp WHERE user_id = ? AND enabled_at IS NOT NULL`, userID).Scan(&encoded); err != nil {
		return ErrBadCode
	}
	if len(code) == totpDigits {
		secret, err := totpB32.DecodeString(encoded)
		if err != nil {
			return err
		}
		step := matchStep(secret, code, s.now().Unix())
		if step == 0 {
			return ErrBadCode
		}
		res, err := s.db.ExecContext(ctx, `UPDATE totp SET last_step = ? WHERE user_id = ? AND last_step < ?`, step, userID, step)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrBadCode // this step was used already
		}
		return nil
	}
	res, err := s.db.ExecContext(ctx, `UPDATE totp_recovery SET used_at = ? WHERE user_id = ? AND code_hash = ? AND used_at IS NULL`,
		s.now().UnixMilli(), userID, hashToken(normalRecovery(code)))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBadCode
	}
	return nil
}

// IsTOTPCode reports whether what was typed is an authenticator's code, and not a recovery code.
func IsTOTPCode(code string) bool { return len(strings.TrimSpace(code)) == totpDigits }

// TOTPDisable turns it off, with the password.
func (s *Service) TOTPDisable(ctx context.Context, userID, session, password string) error {
	if err := s.checkOwnPassword(ctx, userID, password); err != nil {
		return err
	}
	return s.whileIn(ctx, userID, session, func(tx *sql.Tx) error { return totpOff(ctx, tx, userID) })
}

// TOTPReset turns it off without asking: for whoever runs the server, when
// someone lost both their app and their recovery codes.
func (s *Service) TOTPReset(ctx context.Context, userID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := totpOff(ctx, tx, userID); err != nil {
		return err
	}
	return tx.Commit()
}

func totpOff(ctx context.Context, tx *sql.Tx, userID string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM totp_recovery WHERE user_id = ?`, userID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM totp WHERE user_id = ?`, userID)
	return err
}
