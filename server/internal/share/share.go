// Package share manages public links to files and folders.
//
// A link is a 256-bit random token. It reaches only the shared node and what
// is inside it (the drive checks every request's ancestors), only while the
// node is not in the trash, and only until it is revoked, expires or runs out
// of downloads. A password, if set, is stored as an Argon2id hash. Entering it
// gives a cookie signed for that link and that password: changing the
// password locks everyone out again.
package share

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/filetypes"
	"github.com/keptbox/keptbox/server/internal/ids"
)

var (
	ErrNotFound         = errors.New("this link does not exist or was turned off")
	ErrExpired          = errors.New("this link has expired")
	ErrExhausted        = errors.New("this link has reached its download limit")
	ErrPasswordRequired = errors.New("this link is protected by a password")
	ErrBadPassword      = errors.New("wrong password")
	ErrInvalid          = errors.New("invalid link settings")
	ErrNotAllowed       = errors.New("this link does not allow that")
)

// UnlockTTL is how long an entered password is remembered.
const UnlockTTL = 12 * time.Hour

type Link struct {
	ID            string `json:"id"`
	NodeID        string `json:"node_id"`
	OwnerID       string `json:"-"`
	Token         string `json:"token"`
	HasPassword   bool   `json:"has_password"`
	AllowDownload bool   `json:"allow_download"`
	AllowUpload   bool   `json:"allow_upload"`
	ExpiresAt     *int64 `json:"expires_at"`
	MaxDownloads  *int64 `json:"max_downloads"`
	DownloadCount int64  `json:"download_count"`
	// MaxUploadBytes caps what an upload link can receive in total.
	MaxUploadBytes *int64 `json:"max_upload_bytes"`
	UploadedBytes  int64  `json:"uploaded_bytes"`
	// UploadTypes are the kinds of files an upload link takes (ADR 0112); nil for every kind.
	UploadTypes []string `json:"upload_types"`
	CreatedAt   int64    `json:"created_at"`
	// OpenCount is how often it was opened by others, OpenedAt when last: never by whom.
	OpenCount int64  `json:"open_count"`
	OpenedAt  *int64 `json:"opened_at"`
	// RecipientID limits the link to one account; Recipient is its username.
	RecipientID *string `json:"-"`
	Recipient   *string `json:"recipient"`
	// Name tells links apart in the list; nil without one.
	Name *string `json:"name"`
	// Items are the nodes of a link for several (K813), in order, the first being NodeID; empty for a
	// link to one node.
	Items []string `json:"items,omitempty"`

	passwordHash string
}

// Options are the settings of a new link.
type Options struct {
	Password      string `json:"password"`
	ExpiresAt     *int64 `json:"expires_at"`    // Unix ms; nil = never
	MaxDownloads  *int64 `json:"max_downloads"` // nil = unlimited
	AllowDownload bool   `json:"allow_download"`
	AllowUpload   bool   `json:"allow_upload"` // folders only
	// MaxUploadBytes caps the total an upload link can receive (nil = no cap).
	MaxUploadBytes *int64 `json:"max_upload_bytes"`
	// UploadTypes are the kinds of files an upload link takes (ADR 0112); none for every kind.
	UploadTypes []string `json:"upload_types"`
	// RecipientID makes this a link for that account only.
	RecipientID *string `json:"-"`
	Name        string  `json:"name"`
	// Items makes a link for several nodes (K813); set by the caller, who has checked each. The first is
	// the nodeID given to Create.
	Items []string `json:"-"`
}

// MaxLinkItems bounds how many items one link carries.
const MaxLinkItems = 1000

// MaxLinkName bounds a link's name.
const MaxLinkName = 120

// cleanName is a link's name as kept: trimmed, nil when empty.
func cleanName(name string) (*string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	if len([]rune(name)) > MaxLinkName {
		return nil, fmt.Errorf("%w: a link's name is at most %d characters", ErrInvalid, MaxLinkName)
	}
	return &name, nil
}

type Service struct {
	db     *sql.DB
	secret []byte
	now    func() time.Time
}

// New loads (or creates, on first start) the key that signs unlock cookies.
func New(ctx context.Context, db *sql.DB) (*Service, error) {
	var hexKey string
	err := db.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'link_secret'`).Scan(&hexKey)
	if errors.Is(err, sql.ErrNoRows) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		hexKey = hex.EncodeToString(key)
		if _, err := db.ExecContext(ctx, `INSERT INTO server_settings (key, value) VALUES ('link_secret', ?) ON CONFLICT DO NOTHING`, hexKey); err != nil {
			return nil, err
		}
		// Another process may have won the race: use whatever is stored.
		if err := db.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'link_secret'`).Scan(&hexKey); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	secret, err := hex.DecodeString(hexKey)
	if err != nil || len(secret) < 32 {
		return nil, fmt.Errorf("server_settings.link_secret is corrupt")
	}
	return &Service{db: db, secret: secret, now: time.Now}, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

const linkCols = `share_links.id, share_links.node_id, share_links.created_by, share_links.token, share_links.password_hash, share_links.allow_download, share_links.allow_upload, share_links.expires_at, share_links.max_downloads, share_links.download_count, share_links.max_upload_bytes, share_links.uploaded_bytes, share_links.created_at, share_links.recipient_id, (SELECT username FROM users WHERE users.id = share_links.recipient_id), share_links.name, share_links.open_count, share_links.opened_at, share_links.upload_types, (SELECT group_concat(node_id, ',') FROM (SELECT node_id FROM share_link_items WHERE link_id = share_links.id ORDER BY position))`

func scan(row interface{ Scan(...any) error }) (Link, error) {
	var l Link
	var token, pw, items, types sql.NullString
	err := row.Scan(&l.ID, &l.NodeID, &l.OwnerID, &token, &pw, &l.AllowDownload, &l.AllowUpload, &l.ExpiresAt,
		&l.MaxDownloads, &l.DownloadCount, &l.MaxUploadBytes, &l.UploadedBytes, &l.CreatedAt, &l.RecipientID, &l.Recipient, &l.Name, &l.OpenCount, &l.OpenedAt, &types, &items)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, ErrNotFound
	}
	l.Token, l.passwordHash, l.HasPassword = token.String, pw.String, pw.Valid
	if types.String != "" {
		l.UploadTypes = filetypes.Split(types.String)
	}
	if items.Valid && items.String != "" {
		l.Items = strings.Split(items.String, ",")
	}
	return l, err
}

// Create makes a link to node nodeID (owned by ownerID; isDir tells whether it
// is a folder). The caller has checked that the owner can reach the node.
func (s *Service) Create(ctx context.Context, ownerID, nodeID string, isDir bool, o Options) (Link, error) {
	switch {
	case !o.AllowDownload && !o.AllowUpload:
		return Link{}, fmt.Errorf("%w: a link must allow viewing or uploading", ErrInvalid)
	case o.AllowUpload && !isDir:
		return Link{}, fmt.Errorf("%w: only folders can receive uploads", ErrInvalid)
	case o.ExpiresAt != nil && *o.ExpiresAt <= s.now().UnixMilli():
		return Link{}, fmt.Errorf("%w: the expiry date is in the past", ErrInvalid)
	case o.MaxDownloads != nil && (*o.MaxDownloads < 1 || *o.MaxDownloads > 1_000_000):
		return Link{}, fmt.Errorf("%w: the download limit must be between 1 and 1,000,000", ErrInvalid)
	case o.MaxUploadBytes != nil && (!o.AllowUpload || *o.MaxUploadBytes < 1):
		return Link{}, fmt.Errorf("%w: an upload limit needs an upload link and a positive size", ErrInvalid)
	case o.Password != "" && (len([]rune(o.Password)) < 4 || len(o.Password) > auth.MaxPasswordLen):
		return Link{}, fmt.Errorf("%w: the password must be at least 4 characters", ErrInvalid)
	case len(o.Items) > 0 && (len(o.Items) < 2 || len(o.Items) > MaxLinkItems || o.Items[0] != nodeID):
		return Link{}, fmt.Errorf("%w: a link for several takes 2 to 1000 items", ErrInvalid)
	case len(o.Items) > 0 && (o.AllowUpload || o.RecipientID != nil):
		return Link{}, fmt.Errorf("%w: a link for several items is for viewing and downloading", ErrInvalid)
	}
	types, err := filetypes.Clean(o.UploadTypes)
	if err != nil {
		return Link{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if len(types) > 0 && !o.AllowUpload {
		return Link{}, fmt.Errorf("%w: kinds of files are for a link that takes uploads", ErrInvalid)
	}
	var pw any
	if o.Password != "" {
		h, err := auth.HashPassword(o.Password)
		if err != nil {
			return Link{}, err
		}
		pw = h
	}
	name, err := cleanName(o.Name)
	if err != nil {
		return Link{}, err
	}
	token := ids.Token()
	l := Link{ID: ids.New(), NodeID: nodeID, OwnerID: ownerID, Token: token, HasPassword: pw != nil,
		AllowDownload: o.AllowDownload, AllowUpload: o.AllowUpload, ExpiresAt: o.ExpiresAt, MaxDownloads: o.MaxDownloads,
		MaxUploadBytes: o.MaxUploadBytes, UploadTypes: types, CreatedAt: s.now().UnixMilli(), RecipientID: o.RecipientID, Name: name}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Link{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO share_links (id, node_id, token_hash, token, password_hash, allow_download, allow_upload, expires_at, max_downloads, max_upload_bytes, created_by, created_at, recipient_id, name, upload_types)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, nodeID, hashToken(token), token, pw, o.AllowDownload, o.AllowUpload, o.ExpiresAt, o.MaxDownloads, o.MaxUploadBytes, ownerID, l.CreatedAt, o.RecipientID, name, typesColumn(types)); err != nil {
		return Link{}, err
	}
	for i, id := range o.Items {
		if _, err := tx.ExecContext(ctx, `INSERT INTO share_link_items (link_id, node_id, position) VALUES (?, ?, ?)`, l.ID, id, i); err != nil {
			return Link{}, err
		}
	}
	if len(o.Items) > 0 {
		l.Items = append([]string(nil), o.Items...)
	}
	return l, tx.Commit()
}

// ForNode lists the active links to a node.
func (s *Service) ForNode(ctx context.Context, ownerID, nodeID string) ([]Link, error) {
	return s.list(ctx, `SELECT `+linkCols+` FROM share_links WHERE created_by = ? AND node_id = ? AND revoked_at IS NULL ORDER BY created_at DESC`,
		ownerID, nodeID)
}

// All lists the owner's active links, newest first.
func (s *Service) All(ctx context.Context, ownerID string) ([]Link, error) {
	return s.list(ctx, `SELECT `+linkCols+` FROM share_links WHERE created_by = ? AND revoked_at IS NULL ORDER BY created_at DESC`, ownerID)
}

// SharedWith lists the links made for an account. Links of a disabled account
// stop working with it, so they are left out; so are those that ran out, and those with a password, which
// tell nothing before it, not even a name (Update gives none any more).
func (s *Service) SharedWith(ctx context.Context, userID string) ([]Link, error) {
	return s.list(ctx, `SELECT `+linkCols+` FROM share_links JOIN users u ON u.id = share_links.created_by
		WHERE recipient_id = ? AND revoked_at IS NULL AND u.disabled_at IS NULL AND share_links.password_hash IS NULL
			AND (share_links.expires_at IS NULL OR share_links.expires_at > ?)
			AND (share_links.max_downloads IS NULL OR share_links.download_count < share_links.max_downloads)
		ORDER BY share_links.created_at DESC`, userID, s.now().UnixMilli())
}

func (s *Service) list(ctx context.Context, q string, args ...any) ([]Link, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Link{}
	for rows.Next() {
		l, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Change is a change to a link's settings. Fields not sent stay as they are;
// null removes a limit; an empty password removes the password. What a link
// is for (viewing or uploading) cannot change.
type Change struct {
	ExpiresAt      auth.OptionalInt `json:"expires_at"`
	MaxDownloads   auth.OptionalInt `json:"max_downloads"`
	MaxUploadBytes auth.OptionalInt `json:"max_upload_bytes"`
	Password       *string          `json:"password"`
	Name           *string          `json:"name"`
	AllowDownload  *bool            `json:"allow_download"`
	AllowUpload    *bool            `json:"allow_upload"` // folders only
	UploadTypes    OptionalTypes    `json:"upload_types"`
}

// OptionalTypes tells "not sent" (Set false) from "null", which like an empty list is every kind of file.
type OptionalTypes struct {
	Set   bool
	Value []string
}

func (o *OptionalTypes) UnmarshalJSON(b []byte) error {
	o.Set, o.Value = true, nil
	return json.Unmarshal(b, &o.Value)
}

// typesColumn is the kinds as they are kept: NULL for every kind.
func typesColumn(types []string) any {
	if len(types) == 0 {
		return nil
	}
	return filetypes.Join(types)
}

// Update changes a link's settings. A new password locks out everyone who
// entered the old one: the unlock cookie is tied to the password's hash.
func (s *Service) Update(ctx context.Context, ownerID, id string, c Change) (Link, error) {
	l, err := s.own(ctx, ownerID, id)
	if err != nil {
		return Link{}, err
	}
	// What it allows: the same rules as when it was made. A link for one account stays a way to view.
	if l.RecipientID != nil && ((c.AllowDownload != nil && *c.AllowDownload != l.AllowDownload) || (c.AllowUpload != nil && *c.AllowUpload != l.AllowUpload)) {
		return Link{}, fmt.Errorf("%w: a link for one person is for viewing; turn it off to stop it", ErrInvalid)
	}
	if l.RecipientID != nil && c.Password != nil && *c.Password != "" {
		return Link{}, fmt.Errorf("%w: a link for one person asks them to sign in, and takes no password", ErrInvalid)
	}
	if c.AllowDownload != nil {
		l.AllowDownload = *c.AllowDownload
	}
	if c.AllowUpload != nil && *c.AllowUpload != l.AllowUpload {
		if *c.AllowUpload && len(l.Items) > 0 {
			return Link{}, fmt.Errorf("%w: a link for several items is for viewing and downloading", ErrInvalid)
		}
		if *c.AllowUpload {
			var kind string
			if err := s.db.QueryRowContext(ctx, `SELECT kind FROM nodes WHERE id = ?`, l.NodeID).Scan(&kind); err != nil {
				return Link{}, err
			}
			if kind != "dir" {
				return Link{}, fmt.Errorf("%w: only folders can receive uploads", ErrInvalid)
			}
		}
		l.AllowUpload = *c.AllowUpload
		if !l.AllowUpload {
			l.MaxUploadBytes, l.UploadTypes = nil, nil // no cap on what it no longer takes, and no kinds of it
		}
	}
	if !l.AllowDownload && !l.AllowUpload {
		return Link{}, fmt.Errorf("%w: a link must allow viewing or uploading", ErrInvalid)
	}
	if c.Name != nil {
		if l.Name, err = cleanName(*c.Name); err != nil {
			return Link{}, err
		}
	}
	if c.ExpiresAt.Set {
		if v := c.ExpiresAt.Value; v != nil && *v <= s.now().UnixMilli() {
			return Link{}, fmt.Errorf("%w: the expiry date is in the past", ErrInvalid)
		}
		l.ExpiresAt = c.ExpiresAt.Value
	}
	if c.MaxDownloads.Set {
		if v := c.MaxDownloads.Value; v != nil && (*v < 1 || *v > 1_000_000) {
			return Link{}, fmt.Errorf("%w: the download limit must be between 1 and 1,000,000", ErrInvalid)
		}
		l.MaxDownloads = c.MaxDownloads.Value
	}
	if c.MaxUploadBytes.Set {
		if v := c.MaxUploadBytes.Value; v != nil && (!l.AllowUpload || *v < 1) {
			return Link{}, fmt.Errorf("%w: an upload limit needs an upload link and a positive size", ErrInvalid)
		}
		l.MaxUploadBytes = c.MaxUploadBytes.Value
	}
	if c.UploadTypes.Set {
		types, err := filetypes.Clean(c.UploadTypes.Value)
		if err != nil {
			return Link{}, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if len(types) > 0 && !l.AllowUpload {
			return Link{}, fmt.Errorf("%w: kinds of files are for a link that takes uploads", ErrInvalid)
		}
		l.UploadTypes = types
	}
	// Only what this change sets is written: two changes made at once (a new password here, a new name
	// there) never undo each other by writing back what the other read.
	var sets []string
	var args []any
	set := func(col string, v any) { sets, args = append(sets, col+" = ?"), append(args, v) }
	if c.AllowDownload != nil {
		set("allow_download", l.AllowDownload)
	}
	if c.AllowUpload != nil {
		set("allow_upload", l.AllowUpload)
		if !l.AllowUpload && !c.MaxUploadBytes.Set {
			set("max_upload_bytes", nil)
		}
		if !l.AllowUpload && !c.UploadTypes.Set {
			set("upload_types", nil)
		}
	}
	if c.Name != nil {
		set("name", l.Name)
	}
	if c.ExpiresAt.Set {
		set("expires_at", l.ExpiresAt)
	}
	if c.MaxDownloads.Set {
		set("max_downloads", l.MaxDownloads)
	}
	if c.MaxUploadBytes.Set {
		set("max_upload_bytes", l.MaxUploadBytes)
	}
	if c.UploadTypes.Set {
		set("upload_types", typesColumn(l.UploadTypes))
	}
	if c.Password != nil {
		var pw any
		if *c.Password != "" {
			if len([]rune(*c.Password)) < 4 || len(*c.Password) > auth.MaxPasswordLen {
				return Link{}, fmt.Errorf("%w: the password must be at least 4 characters", ErrInvalid)
			}
			if pw, err = auth.HashPassword(*c.Password); err != nil {
				return Link{}, err
			}
		}
		l.HasPassword = pw != nil
		set("password_hash", pw)
	}
	if len(sets) == 0 {
		return l, nil
	}
	// What this change leaves alone and still needs is asked again as it is written: two changes at once, each right by
	// itself, must not make a link that allows nothing, or one with a limit on uploads it does not take.
	needs := ""
	if c.AllowDownload != nil && !*c.AllowDownload && c.AllowUpload == nil {
		needs += ` AND allow_upload = 1`
	}
	if c.AllowUpload != nil && !*c.AllowUpload && c.AllowDownload == nil {
		needs += ` AND allow_download = 1`
	}
	if (c.MaxUploadBytes.Set && c.MaxUploadBytes.Value != nil || len(l.UploadTypes) > 0 && c.UploadTypes.Set) && c.AllowUpload == nil {
		needs += ` AND allow_upload = 1`
	}
	res, err := s.db.ExecContext(ctx, `UPDATE share_links SET `+strings.Join(sets, ", ")+` WHERE id = ? AND revoked_at IS NULL`+needs,
		append(args, l.ID)...)
	if err != nil {
		return Link{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if needs == "" {
			return Link{}, ErrNotFound // turned off meanwhile
		}
		return Link{}, fmt.Errorf("%w: this link was changed at the same moment; look at it again", ErrInvalid)
	}
	return s.own(ctx, ownerID, l.ID) // as it is now: another change may have come between
}

func (s *Service) own(ctx context.Context, ownerID, id string) (Link, error) {
	return scan(s.db.QueryRowContext(ctx,
		`SELECT `+linkCols+` FROM share_links WHERE id = ? AND created_by = ? AND revoked_at IS NULL`, id, ownerID))
}

// Revoke turns a link off for good.
func (s *Service) Revoke(ctx context.Context, ownerID, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE share_links SET revoked_at = ? WHERE id = ? AND created_by = ? AND revoked_at IS NULL`,
		s.now().UnixMilli(), id, ownerID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Resolve finds the link for a token, if it can still be used.
func (s *Service) Resolve(ctx context.Context, token string) (Link, error) {
	if len(token) != 43 { // base64url of 32 bytes
		return Link{}, ErrNotFound
	}
	// Links of a disabled account stop working with it.
	l, err := scan(s.db.QueryRowContext(ctx,
		`SELECT `+linkCols+` FROM share_links JOIN users u ON u.id = share_links.created_by
		 WHERE token_hash = ? AND revoked_at IS NULL AND u.disabled_at IS NULL`, hashToken(token)))
	if err != nil {
		return Link{}, err
	}
	if l.ExpiresAt != nil && *l.ExpiresAt <= s.now().UnixMilli() {
		return l, ErrExpired // with the link: whose it is decides what a stranger is told
	}
	if l.MaxDownloads != nil && l.DownloadCount >= *l.MaxDownloads {
		return l, ErrExhausted // with the link: a download already counted may continue (see Receipt)
	}
	return l, nil
}

// Opened counts one visit of someone who has the link.
func (s *Service) Opened(ctx context.Context, l Link) error {
	_, err := s.db.ExecContext(ctx, `UPDATE share_links SET open_count = open_count + 1, opened_at = ? WHERE id = ? AND revoked_at IS NULL`,
		s.now().UnixMilli(), l.ID)
	return err
}

// TakeDownload counts one download, atomically: two requests at once cannot
// both take the last one.
func (s *Service) TakeDownload(ctx context.Context, l Link) error {
	// Asked together with everything else a download needs: it may have changed since the link was looked up.
	res, err := s.db.ExecContext(ctx,
		`UPDATE share_links SET download_count = download_count + 1
		 WHERE id = ? AND revoked_at IS NULL AND allow_download = 1 AND (expires_at IS NULL OR expires_at > ?)
		 AND (max_downloads IS NULL OR download_count < max_downloads)`, l.ID, s.now().UnixMilli())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	now, err := scan(s.db.QueryRowContext(ctx, `SELECT `+linkCols+` FROM share_links WHERE id = ? AND revoked_at IS NULL`, l.ID))
	switch {
	case err != nil:
		return err
	case !now.AllowDownload:
		return ErrNotAllowed
	case now.ExpiresAt != nil && *now.ExpiresAt <= s.now().UnixMilli():
		return ErrExpired
	}
	return ErrExhausted
}

// GiveBackDownload takes back what TakeDownload counted, for a download that could not be given.
func (s *Service) GiveBackDownload(ctx context.Context, l Link) error {
	_, err := s.db.ExecContext(ctx, `UPDATE share_links SET download_count = download_count - 1 WHERE id = ? AND download_count > 0`, l.ID)
	return err
}

// CheckPassword verifies a password for a protected link.
func (s *Service) CheckPassword(l Link, password string) bool {
	if !l.HasPassword {
		return true
	}
	ok, err := auth.VerifyPassword(l.passwordHash, password)
	return err == nil && ok
}

// UnlockValue returns a cookie value proving the password was entered.
func (s *Service) UnlockValue(l Link) string {
	exp := strconv.FormatInt(s.now().Add(UnlockTTL).Unix(), 10)
	return exp + "." + s.sign(l, exp)
}

// Unlocked reports whether value (from UnlockValue) is valid for l. It is
// tied to the current password hash, so changing the password invalidates it.
func (s *Service) Unlocked(l Link, value string) bool {
	if !l.HasPassword {
		return true
	}
	exp, sig, ok := strings.Cut(value, ".")
	if !ok {
		return false
	}
	t, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || s.now().Unix() >= t {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(s.sign(l, exp)))
}

// ReceiptTTL is how long a counted download can be resumed or seeked in for free: long enough to watch
// a film, short enough not to be a pass to hand on (review L2).
const ReceiptTTL = 2 * time.Hour

// Receipt returns a cookie value proving that a download of nodeID through l
// was counted. Ranges of that file requested with it (seeking in a video,
// resuming) do not count again, even once the limit is used up. Without it,
// every request counts, whatever its Range header says.
// client is who it is for (the rate limits' key: an address, or an IPv6 /64): copied to another
// network it does not work (review L2).
func (s *Service) Receipt(l Link, nodeID, client string) string {
	exp := strconv.FormatInt(s.now().Add(ReceiptTTL).Unix(), 10)
	return exp + "." + s.signReceipt(l, nodeID, client, exp)
}

// ValidReceipt reports whether value (from Receipt) is valid for nodeID through l, for this client.
func (s *Service) ValidReceipt(l Link, nodeID, client, value string) bool {
	exp, sig, ok := strings.Cut(value, ".")
	if !ok {
		return false
	}
	t, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || s.now().Unix() >= t {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(s.signReceipt(l, nodeID, client, exp)))
}

func (s *Service) signReceipt(l Link, nodeID, client, exp string) string {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte("download-receipt\x00" + l.ID + "\x00" + nodeID + "\x00" + client + "\x00" + exp))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (s *Service) sign(l Link, exp string) string {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte(l.ID + "\x00" + exp + "\x00" + l.passwordHash))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
