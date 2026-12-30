// Package auth manages accounts and sessions.
package auth

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/keptbox/keptbox/server/internal/ids"

	dbpkg "github.com/keptbox/keptbox/server/internal/db"
)

var (
	ErrNotFound        = errors.New("not found")
	ErrBadCredentials  = errors.New("wrong username or password")
	ErrSetupDone       = errors.New("this server is already set up")
	ErrInvalidInput    = errors.New("invalid input")
	ErrUsernameTaken   = errors.New("username is already taken")
	ErrEmailTaken      = errors.New("email is already in use")
	ErrSessionNotFound = errors.New("session not found or expired")
	ErrPageKeyTaken    = errors.New("this session belongs to another page; sign in again")
	ErrDisabled        = errors.New("this account is disabled; ask your administrator")
	ErrLastAdmin       = errors.New("there must always be at least one active administrator")
	ErrWrongPassword   = errors.New("the current password is wrong")
	// ErrNoPassword: an account without a password (planned for OIDC) has nothing to type again, and
	// nothing typed may stand in for it (review A3). Such actions wait for another proof.
	ErrNoPassword = errors.New("this account has no password; this needs another way to prove it is you, which is not there yet")
)

const (
	SessionTTL      = 30 * 24 * time.Hour
	touchInterval   = 24 * time.Hour // how often it is written when something was last used
	sessionTokenLen = 43             // base64url of 32 bytes
)

type User struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	IsAdmin     bool   `json:"is_admin"`
	QuotaBytes  *int64 `json:"quota_bytes"`
	CreatedAt   int64  `json:"created_at"`
	Disabled    bool   `json:"disabled"`
}

type Service struct {
	db     *sql.DB
	now    func() time.Time
	noting atomic.Bool // note is writing just now

	seenMu sync.Mutex
	seen   seen // not written yet
}

func New(db *sql.DB) *Service { return &Service{db: db, now: time.Now} }

var usernameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,31}$`)

type NewUser struct {
	Username    string `json:"username"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
	IsAdmin     bool   `json:"is_admin"`    // admin-created accounts only
	QuotaBytes  *int64 `json:"quota_bytes"` // nil = unlimited
}

func (n *NewUser) validate() error {
	n.Username = strings.ToLower(strings.TrimSpace(n.Username))
	n.Email = strings.TrimSpace(n.Email)
	n.DisplayName = strings.TrimSpace(n.DisplayName)
	if !usernameRe.MatchString(n.Username) {
		return fmt.Errorf("%w: username must be 2–32 characters: lowercase letters, digits, dot, dash or underscore", ErrInvalidInput)
	}
	if a, err := mail.ParseAddress(n.Email); err != nil || a.Address != n.Email {
		return fmt.Errorf("%w: enter a valid email address", ErrInvalidInput)
	}
	if n.DisplayName == "" {
		n.DisplayName = n.Username
	}
	if len(n.DisplayName) > 100 {
		return fmt.Errorf("%w: display name is too long", ErrInvalidInput)
	}
	if err := checkPassword(n.Password); err != nil {
		return err
	}
	if n.QuotaBytes != nil && *n.QuotaBytes < 0 {
		return fmt.Errorf("%w: quota cannot be negative", ErrInvalidInput)
	}
	return nil
}

func checkPassword(pw string) error {
	if len([]rune(pw)) < MinPasswordLen || len(pw) > MaxPasswordLen {
		return fmt.Errorf("%w: password must be at least %d characters", ErrInvalidInput, MinPasswordLen)
	}
	return nil
}

// NeedsSetup reports whether no account exists yet.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n == 0, err
}

// Setup creates the first account, as an administrator. It fails once any
// account exists, so it cannot be used to take over a running server.
// onCreate runs inside the same transaction (used to create the user's root folder).
func (s *Service) Setup(ctx context.Context, n NewUser, onCreate func(*sql.Tx, User) error) (User, error) {
	return s.create(ctx, n, true, true, onCreate)
}

// CreateUser adds an account (admin action).
func (s *Service) CreateUser(ctx context.Context, n NewUser, admin bool, onCreate func(*sql.Tx, User) error) (User, error) {
	return s.create(ctx, n, admin, false, onCreate)
}

func (s *Service) create(ctx context.Context, n NewUser, admin, firstOnly bool, onCreate func(*sql.Tx, User) error) (User, error) {
	if err := n.validate(); err != nil {
		return User{}, err
	}
	hash, err := HashPassword(n.Password)
	if err != nil {
		return User{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	if err := s.lockUsers(ctx, tx); err != nil {
		return User{}, err
	}

	if firstOnly {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&count); err != nil {
			return User{}, err
		}
		if count > 0 {
			return User{}, ErrSetupDone
		}
	}
	var exists int
	tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE lower(username) = lower(?)`, n.Username).Scan(&exists)
	if exists > 0 {
		return User{}, ErrUsernameTaken
	}
	tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE lower(email) = lower(?)`, n.Email).Scan(&exists)
	if exists > 0 {
		return User{}, ErrEmailTaken
	}

	now := s.now().UnixMilli()
	u := User{ID: ids.New(), Username: n.Username, Email: n.Email, DisplayName: n.DisplayName, IsAdmin: admin,
		QuotaBytes: n.QuotaBytes, CreatedAt: now}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO users (id, username, email, display_name, password_hash, is_admin, quota_bytes, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.Email, u.DisplayName, hash, admin, n.QuotaBytes, now, now); err != nil {
		return User{}, err
	}
	if onCreate != nil {
		if err := onCreate(tx, u); err != nil {
			return User{}, err
		}
	}
	return u, tx.Commit()
}

// lockUsers makes the checks on the accounts and the change they guard one at a time (K1786, audit A4,
// A13): under PostgreSQL's READ COMMITTED two first set-ups could each see no account and both make one,
// and two demotions each see another administrator left. SQLite's write transactions are one at a time.
func (s *Service) lockUsers(ctx context.Context, tx *sql.Tx) error { return lockUsers(ctx, s.db, tx) }

func lockUsers(ctx context.Context, db *sql.DB, tx *sql.Tx) error {
	if dbpkg.DialectOf(db) != dbpkg.Postgres {
		return nil
	}
	_, err := tx.ExecContext(ctx, `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`)
	return err
}

// MayGo says whether an account may be deleted in tx, which then holds the accounts until it ends: ErrLastAdmin
// for the last active administrator. Two who delete each other at the same moment would else leave none.
func MayGo(ctx context.Context, db *sql.DB, tx *sql.Tx, id string) error {
	if err := lockUsers(ctx, db, tx); err != nil {
		return err
	}
	var others, them int
	if err := tx.QueryRowContext(ctx, `SELECT count(CASE WHEN id <> ? THEN 1 END), count(CASE WHEN id = ? THEN 1 END)
		FROM users WHERE is_admin = 1 AND disabled_at IS NULL`, id, id).Scan(&others, &them); err != nil {
		return err
	}
	if them > 0 && others == 0 {
		return ErrLastAdmin
	}
	return nil
}

const userCols = `id, username, email, display_name, is_admin, quota_bytes, created_at, disabled_at IS NOT NULL`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsAdmin, &u.QuotaBytes, &u.CreatedAt, &u.Disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

// UserByUsername finds an account by its exact username.
func (s *Service) UserByUsername(ctx context.Context, username string) (User, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	return s.User(ctx, id)
}

// SearchUsers finds accounts in use by the start of their user name or display name, not the one asking.
// SearchUsers finds accounts whose username, or any word of whose display name, starts with q (K714):
// "yıl" finds "Ayşe Yılmaz" too. A page of limit from offset.
func (s *Service) SearchUsers(ctx context.Context, q, not string, limit, offset int) ([]User, error) {
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	like, word := esc+"%", "% "+esc+"%"
	rows, err := s.db.QueryContext(ctx, `SELECT `+userCols+` FROM users WHERE disabled_at IS NULL AND id != ?
		AND (lower(username) LIKE lower(?) ESCAPE '\' OR lower(display_name) LIKE lower(?) ESCAPE '\' OR lower(display_name) LIKE lower(?) ESCAPE '\')
		ORDER BY username LIMIT ? OFFSET ?`, not, like, like, word, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Service) User(ctx context.Context, id string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

// Login checks credentials; login may be a username or an email address.
// AccountKey names the account a sign-in is for, for counting its failures: its ID when a username or an
// email matches one, else the name typed (K1788, audit A11: the username and the email of one account had a
// budget each).
func (s *Service) AccountKey(ctx context.Context, login string) string {
	login = strings.TrimSpace(login)
	var id string
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE lower(username) = lower(?) OR lower(email) = lower(?) LIMIT 1`,
		login, login).Scan(&id); err == nil {
		return "account:" + id
	}
	// Of a fixed length: the key is kept for half an hour, and what is typed may be a megabyte (review
	// of December 2026, L1).
	sum := sha256.Sum256([]byte(strings.ToLower(login)))
	return "name:" + hex.EncodeToString(sum[:])
}

// SessionAddresses are the addresses an account is signed in from.
func (s *Service) SessionAddresses(ctx context.Context, userID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT ip FROM sessions WHERE user_id = ? AND expires_at > ?`, userID, s.now().UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, err
		}
		out = append(out, ip)
	}
	return out, rows.Err()
}

// Proof is what a new session rests on. CreateSession makes one only while that still holds: checking a password
// takes a moment, and in it an administrator may set another one, which ends every session there is but would not
// know of the one about to come.
type Proof struct {
	password string // the hash that was checked
	session  string // the session that vouched
}

// VouchedBy is the proof of somebody whom a session vouches for.
func VouchedBy(token string) Proof { return Proof{session: token} }

func (s *Service) Login(ctx context.Context, login, password string) (User, Proof, error) {
	login = strings.TrimSpace(login)
	var hash sql.NullString
	var id string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, password_hash FROM users WHERE lower(username) = lower(?) OR lower(email) = lower(?) LIMIT 1`,
		login, login).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !hash.Valid) {
		VerifyPassword(dummyHash, password) // equalise timing
		return User{}, Proof{}, ErrBadCredentials
	}
	if err != nil {
		return User{}, Proof{}, err
	}
	ok, err := VerifyPassword(hash.String, password)
	if err != nil {
		return User{}, Proof{}, err
	}
	if !ok {
		return User{}, Proof{}, ErrBadCredentials
	}
	u, err := s.User(ctx, id)
	if err == nil && u.Disabled {
		// Only said after a correct password, so it does not reveal accounts.
		return User{}, Proof{}, ErrDisabled
	}
	return u, Proof{password: hash.String}, err
}

type SessionMeta struct {
	UserAgent string
	IP        string
	// App: made by the app's own sign-in, not by a browser (review F1). It decides what "only in the
	// app" lets through, whatever way a later request carries the token.
	App bool
	// PageKey is the key of the page that signs in (ADR 0114), or empty.
	PageKey string
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// holdAccount keeps the account's row to tx, so that what ends its sessions (a new password, "sign out everywhere")
// comes wholly before it or wholly after: a session or an app password made at the same moment is refused, or ended.
func holdAccount(ctx context.Context, tx *sql.Tx, userID string) error {
	res, err := tx.ExecContext(ctx, `UPDATE users SET updated_at = updated_at WHERE id = ? AND disabled_at IS NULL`, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDisabled
	}
	return nil
}

// stillIn says ErrSessionNotFound when the session of token is not there any more. Called after holdAccount.
func (s *Service) stillIn(ctx context.Context, tx *sql.Tx, userID, token string) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sessions WHERE token_hash = ? AND user_id = ? AND expires_at > ?`,
		hashToken(token), userID, s.now().UnixMilli()).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrSessionNotFound
	}
	return nil
}

// whileIn runs f, which makes a way in that outlives the session or takes a lock off one, only while that session is there.
func (s *Service) whileIn(ctx context.Context, userID, session string, f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := holdAccount(ctx, tx, userID); err != nil {
		return err
	}
	if err := s.stillIn(ctx, tx, userID, session); err != nil {
		return err
	}
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// shortText is what is kept of a name others chose: at most n bytes, cut between two letters, and text whatever came.
// PostgreSQL refuses anything else.
func shortText(s string, n int) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s[:min(len(s), n)], ""), "\x00", "")
}

// CreateSession returns a new session token for the user, if by still holds.
func (s *Service) CreateSession(ctx context.Context, userID string, by Proof, meta SessionMeta) (token string, expires time.Time, err error) {
	token = ids.Token()
	now := s.now()
	expires = now.Add(SessionTTL)
	ua := shortText(meta.UserAgent, 300)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	defer tx.Rollback()
	if err := holdAccount(ctx, tx, userID); err != nil {
		return "", time.Time{}, err
	}
	if by.password != "" {
		var hash sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&hash); err != nil {
			return "", time.Time{}, err
		}
		if hash.String != by.password {
			return "", time.Time{}, ErrBadCredentials
		}
	}
	if by.session != "" {
		if err := s.stillIn(ctx, tx, userID, by.session); err != nil {
			return "", time.Time{}, err
		}
	}
	var page sql.NullString
	if meta.PageKey != "" {
		page = sql.NullString{String: hashToken(meta.PageKey), Valid: true}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, user_agent, ip, created_at, last_seen_at, expires_at, app, page_key)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		hashToken(token), userID, ua, meta.IP, now.UnixMilli(), now.UnixMilli(), expires.UnixMilli(), meta.App, page); err != nil {
		return "", time.Time{}, err
	}
	return token, expires, tx.Commit()
}

// Authenticate resolves a session token. Active sessions slide forward, so
// people who use KeptBox regularly are not logged out.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	u, _, err := s.AuthenticateSession(ctx, token)
	return u, err
}

// Session is what is known of the session a token opened.
type Session struct {
	App bool // the app's own
	// page is the hash of the key of the page it belongs to, or empty.
	page string
}

// HasPage reports whether this session belongs to a page: its token alone is not the account then (ADR 0114).
func (s Session) HasPage() bool { return s.page != "" }

// PageIs reports whether key is that page's.
func (s Session) PageIs(key string) bool {
	return s.page != "" && len(key) == sessionTokenLen && subtle.ConstantTimeCompare([]byte(hashToken(key)), []byte(s.page)) == 1
}

// PageKeyFormed reports whether key is one a page makes: 32 random bytes in base64url.
func PageKeyFormed(key string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(key)
	return err == nil && len(b) == 32
}

// SetPageKey notes the key of the page a browser's session belongs to. It is noted once: with another one ErrPageKeyTaken is returned, and with
// the same nothing happens, as the page may not have heard the answer.
func (s *Service) SetPageKey(ctx context.Context, token, key string) error {
	if !PageKeyFormed(key) {
		return ErrPageKeyTaken
	}
	res, err := s.db.ExecContext(ctx, `UPDATE sessions SET page_key = ? WHERE token_hash = ? AND app = 0 AND (page_key IS NULL OR page_key = ?)`,
		hashToken(key), hashToken(token), hashToken(key))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return cmp.Or(err, ErrPageKeyTaken)
	}
	return nil
}

// AuthenticateSession is Authenticate, saying also what is known of the session.
func (s *Service) AuthenticateSession(ctx context.Context, token string) (User, Session, error) {
	if len(token) != sessionTokenLen {
		return User{}, Session{}, ErrSessionNotFound
	}
	h := hashToken(token)
	now := s.now()
	var userID string
	var lastSeen, expires int64
	var app bool
	var page sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id, last_seen_at, expires_at, app, page_key FROM sessions WHERE token_hash = ?`, h).Scan(&userID, &lastSeen, &expires, &app, &page)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && expires <= now.UnixMilli()) {
		return User{}, Session{}, ErrSessionNotFound
	}
	if err != nil {
		return User{}, Session{}, err
	}
	s.note(used{session: h}, now, now.Sub(time.UnixMilli(lastSeen)) > touchInterval)
	u, err := s.User(ctx, userID)
	if errors.Is(err, ErrNotFound) || (err == nil && u.Disabled) {
		return User{}, Session{}, ErrSessionNotFound
	}
	return u, Session{App: app, page: page.String}, err
}

// SessionLives reports whether a token still opens its session, for an answer that goes on for hours. It is no
// use of the session: one left open must not keep it from ending.
func (s *Service) SessionLives(ctx context.Context, token string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ? AND u.disabled_at IS NULL`, hashToken(token), s.now().UnixMilli()).Scan(&n)
	return n > 0, err
}

// used is a session, by the hash of its token, or an app password, by its id.
type used struct{ session, app string }

// seen is when what is used was last used, in milliseconds.
type seen map[used]int64

// noteWait is how long a request waits for note's write: enough on a server with nothing else to do.
const noteWait = 50 * time.Millisecond

// note keeps in mind when something was last used. It is written down now and then only (due), and then for
// everything: a computer that is on asks every half minute, and written every five minutes that kept the disk of the
// database from ever sleeping (ADR 0096). The write is apart from the request. A page that is only read must not wait
// for its turn among the writes: with a long one under way a list took ten seconds, for this line (ADR 0053).
func (s *Service) note(what used, at time.Time, due bool) {
	s.seenMu.Lock()
	if s.seen == nil {
		s.seen = seen{}
	}
	s.seen[what] = max(s.seen[what], at.UnixMilli())
	s.seenMu.Unlock()
	if !due || !s.noting.CompareAndSwap(false, true) {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer s.noting.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		s.SaveSeen(ctx) // not written: the next request does it
	}()
	select {
	case <-done:
	case <-time.After(noteWait):
	}
}

// SaveSeen writes down when each session and app password was last used: once a day, and when the server stops.
func (s *Service) SaveSeen(ctx context.Context) error {
	s.seenMu.Lock()
	all := maps.Clone(s.seen)
	s.seenMu.Unlock()
	if len(all) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for what, at := range all {
		if what.app != "" {
			_, err = tx.ExecContext(ctx, `UPDATE app_passwords SET last_used_at = ? WHERE id = ?`, at, what.app)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE token_hash = ?`,
				at, at+SessionTTL.Milliseconds(), what.session)
		}
		if err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	for what, at := range all {
		if s.seen[what] == at { // not used again meanwhile
			delete(s.seen, what)
		}
	}
	return nil
}

// lastUsed is when something was last used, given what is written down.
func (s *Service) lastUsed(what used, written int64) int64 {
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	return max(s.seen[what], written)
}

// MarkApp makes a session the app's: after the account password was typed in the app, for a session
// the app got through a browser's sign-in (review F1). Only a session the app itself started, as its
// User-Agent at the start says (a page cannot set it): a browser's session never becomes the app's,
// whoever sends its token. Answers whether it did.
func (s *Service) MarkApp(ctx context.Context, token string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE sessions SET app = 1 WHERE token_hash = ? AND user_agent LIKE 'KeptBox %'`, hashToken(token))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Service) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// PurgeExpired removes expired sessions.
func (s *Service) PurgeExpired(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, s.now().UnixMilli())
	return err
}

// --- Administration ----------------------------------------------------------

// Users lists all accounts, oldest first.
func (s *Service) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// OptionalInt tells "not sent" (Set false) from "null" (Set, Value nil).
type OptionalInt struct {
	Set   bool
	Value *int64
}

func (o *OptionalInt) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var v int64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// Changes to an account by an administrator. Fields not sent stay as they
// are; "quota_bytes": null means unlimited.
type UserChange struct {
	DisplayName *string     `json:"display_name"`
	Email       *string     `json:"email"`
	IsAdmin     *bool       `json:"is_admin"`
	QuotaBytes  OptionalInt `json:"quota_bytes"`
	Disabled    *bool       `json:"disabled"`
	Password    *string     `json:"password"`
}

// UpdateUser applies an administrator's change. actorID is the admin making
// it: nobody can lock themselves out, and the last active administrator
// cannot be demoted or disabled.
func (s *Service) UpdateUser(ctx context.Context, actorID, id string, c UserChange) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	if err := s.lockUsers(ctx, tx); err != nil {
		return User{}, err
	}
	u, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
	if err != nil {
		return User{}, err
	}
	now := s.now().UnixMilli()

	losesAdmin := (c.IsAdmin != nil && !*c.IsAdmin && u.IsAdmin) || (c.Disabled != nil && *c.Disabled && u.IsAdmin && !u.Disabled)
	if losesAdmin {
		if id == actorID {
			return User{}, fmt.Errorf("%w: you cannot remove your own administrator access or disable yourself", ErrInvalidInput)
		}
		var admins int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE is_admin = 1 AND disabled_at IS NULL`).Scan(&admins); err != nil {
			return User{}, err
		}
		if admins <= 1 {
			return User{}, ErrLastAdmin
		}
	}
	if c.DisplayName != nil {
		name := strings.TrimSpace(*c.DisplayName)
		if name == "" || len(name) > 100 {
			return User{}, fmt.Errorf("%w: enter a name of up to 100 characters", ErrInvalidInput)
		}
		u.DisplayName = name
	}
	if c.Email != nil {
		email := strings.TrimSpace(*c.Email)
		if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
			return User{}, fmt.Errorf("%w: enter a valid email address", ErrInvalidInput)
		}
		var taken int
		tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE lower(email) = lower(?) AND id != ?`, email, id).Scan(&taken)
		if taken > 0 {
			return User{}, ErrEmailTaken
		}
		u.Email = email
	}
	if c.IsAdmin != nil {
		u.IsAdmin = *c.IsAdmin
	}
	if c.QuotaBytes.Set {
		if q := c.QuotaBytes.Value; q != nil && *q < 0 {
			return User{}, fmt.Errorf("%w: quota cannot be negative", ErrInvalidInput)
		}
		u.QuotaBytes = c.QuotaBytes.Value
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET display_name = ?, email = ?, is_admin = ?, quota_bytes = ?, updated_at = ? WHERE id = ?`,
		u.DisplayName, u.Email, u.IsAdmin, u.QuotaBytes, now, id); err != nil {
		return User{}, err
	}
	if c.Disabled != nil && *c.Disabled != u.Disabled {
		if *c.Disabled {
			if id == actorID {
				return User{}, fmt.Errorf("%w: you cannot disable yourself", ErrInvalidInput)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE users SET disabled_at = ? WHERE id = ?`, now, id); err != nil {
				return User{}, err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
				return User{}, err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE users SET disabled_at = NULL WHERE id = ?`, id); err != nil {
			return User{}, err
		}
		u.Disabled = *c.Disabled
	}
	if c.Password != nil {
		if err := checkPassword(*c.Password); err != nil {
			return User{}, err
		}
		hash, err := HashPassword(*c.Password)
		if err != nil {
			return User{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id); err != nil {
			return User{}, err
		}
		// A reset password signs the account out everywhere, and its app passwords end, as with a change
		// of one's own (L5). Passkeys stay: they are the person's way back in.
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
			return User{}, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM app_passwords WHERE user_id = ?`, id); err != nil {
			return User{}, err
		}
	}
	return u, tx.Commit()
}

// ChangePassword lets a user change their own password. Every other session
// of theirs is signed out; the one making the change (keepToken) stays. Their app passwords end too, unless keepApps:
// all of it or nothing, else a failure in between leaves the old ways in open behind a new password.
func (s *Service) ChangePassword(ctx context.Context, userID, current, next, keepToken string, keepApps bool) error {
	var hash sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&hash); err != nil {
		return err
	}
	if !hash.Valid {
		return ErrNoPassword // a session alone must not be able to give such an account a password
	}
	ok, err := VerifyPassword(hash.String, current)
	if err != nil {
		return err
	}
	if !ok {
		return ErrWrongPassword
	}
	if err := checkPassword(next); err != nil {
		return err
	}
	newHash, err := HashPassword(next)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Hashing takes a moment, in which the account may have been disabled or the session signed out: it would come back
	// to end every other session, the one that signed it out too.
	if err := holdAccount(ctx, tx, userID); err != nil {
		return err
	}
	if keepToken != "" {
		if err := s.stillIn(ctx, tx, userID, keepToken); err != nil {
			return err
		}
	}
	// Only over the password that was checked: an administrator may have set another while this one was hashed.
	res, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ? AND password_hash = ?`,
		newHash, s.now().UnixMilli(), userID, hash.String)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrWrongPassword
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash != ?`, userID, hashToken(keepToken)); err != nil {
		return err
	}
	if err := totpDrop(ctx, tx, userID); err != nil {
		return err
	}
	if !keepApps {
		if _, err := tx.ExecContext(ctx, `DELETE FROM app_passwords WHERE user_id = ?`, userID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
