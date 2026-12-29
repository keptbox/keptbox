// Package vaultdrop puts files into a vault that is locked, as a phone does (docs/adr/0029): sealed here, readable by the vault alone,
// and signed, so that the vault knows whose they are. The formats are those of web/src/lib/vault/crypto.ts and mobile/lib/vault.dart,
// byte for byte; the tests open what each of them made.
//
// A computer never keeps what opens the vault. The password is typed once, to read the drop box's public key from the vault itself and to
// write this computer on the vault's list. What stays is a signing key and that public key: enough to add, not to read.
package vaultdrop

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"
)

var (
	ErrPassword = errors.New("wrong vault password")
	ErrUnsafe   = errors.New("the vault on the server looks changed, and is not safe to open")
	ErrFull     = errors.New("the vault's list of devices is full")
	ErrLongName = errors.New("its name and folders are too long for the vault")
)

// The server's limits (drive.MaxVaultHeader, drive.MaxVaultMeta).
const (
	maxHeader = 8 << 10
	maxMeta   = 8 << 10
)

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b) // never fails: it ends the program instead
	return b
}

func gcm(key []byte) cipher.AEAD {
	c, err := aes.NewCipher(key)
	if err != nil {
		panic(err) // a key of another length: a fault of this program
	}
	g, err := cipher.NewGCM(c)
	if err != nil {
		panic(err)
	}
	return g
}

// seal encrypts with a fresh random nonce, which goes in front.
func seal(key, plain []byte, label string) []byte {
	nonce := random(12)
	return gcm(key).Seal(nonce, nonce, plain, []byte(label))
}

func open(key, sealed []byte, label string) ([]byte, error) {
	if len(sealed) < 12+tag {
		return nil, errors.New("too short")
	}
	return gcm(key).Open(nil, sealed[:12], sealed[12:], []byte(label))
}

func derive(secret, salt []byte, purpose string) []byte {
	key, err := hkdf.Key(sha256.New, secret, salt, purpose, 32)
	if err != nil {
		panic(err)
	}
	return key
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// toJSON is v as the apps write it: letters as they are, not as \u003c, or a long name would be too long for the server.
func toJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// --- The vault's header --------------------------------------------------------

// Header is what the server keeps of the vault: its key, sealed for the password and for the recovery key. Fields that are not known here
// stay as they are.
type Header struct {
	all        map[string]json.RawMessage
	m, t, p    int
	salt       []byte
	byPassword []byte
}

// ParseHeader reads a header, and refuses one with settings that make the password cheap to guess: the server stores it, and one that was
// taken over could have changed it. The same limits as headerIsSafe in the web app.
func ParseHeader(s string) (*Header, error) {
	h := &Header{}
	if err := json.Unmarshal([]byte(s), &h.all); err != nil || h.all == nil {
		return nil, ErrUnsafe
	}
	var version int
	var kdf struct{ M, T, P *int }
	var salt, sealed string
	for name, to := range map[string]any{"version": &version, "kdf": &kdf, "salt": &salt, "by_password": &sealed} {
		if json.Unmarshal(h.all[name], to) != nil {
			return nil, ErrUnsafe
		}
	}
	if version != 1 || kdf.M == nil || kdf.T == nil || kdf.P == nil {
		return nil, ErrUnsafe
	}
	h.m, h.t, h.p = *kdf.M, *kdf.T, *kdf.P
	if h.m < 64<<10 || h.m > 1<<21 || h.t < 3 || h.t > 64 || h.p < 1 || h.p > 16 {
		return nil, ErrUnsafe
	}
	var err error
	if h.salt, err = base64.StdEncoding.DecodeString(salt); err != nil || len(h.salt) < 16 {
		return nil, ErrUnsafe
	}
	if h.byPassword, err = base64.StdEncoding.DecodeString(sealed); err != nil {
		return nil, ErrUnsafe
	}
	return h, nil
}

// marks tell one vault from another without opening it (marksOf in the app's vault.dart): its key as sealed for the recovery key and for
// the password. Each is made anew when that is changed, both only with a new vault.
func (h *Header) marks() []string {
	var out []string
	for _, slot := range []string{"by_recovery", "by_password"} {
		var v string
		if json.Unmarshal(h.all[slot], &v) != nil {
			continue
		}
		sum := sha256.Sum256([]byte(slot + " " + v))
		out = append(out, b64(sum[:]))
	}
	return out
}

// Listed says whether a device is on the vault's list, as far as the header says so in the open: the list itself is sealed, and beside it
// are the short numbers of who is on it, which each dropped name carries too. known is false where no app wrote them yet.
func (h *Header) Listed(d *Dropper) (on, known bool) {
	var ids []string
	if json.Unmarshal(h.all["dropper_ids"], &ids) != nil || ids == nil {
		return false, false
	}
	return slices.Contains(ids, b64(d.id())), true
}

// Vault is an open vault, for as long as it takes to put this computer on its list.
type Vault struct {
	h    *Header
	meta []byte // opens names, and the list
	box  *ecdh.PrivateKey
}

// Open opens the vault with its password. It takes a while: that is what keeps others from trying many.
func (h *Header) Open(password string) (*Vault, error) {
	key, err := open(argon2.IDKey([]byte(norm.NFKC.String(password)), h.salt, uint32(h.t), uint32(h.m), uint8(h.p), 32), h.byPassword, "KBV1 password")
	if err != nil {
		return nil, ErrPassword
	}
	return h.with(key)
}

func (h *Header) with(vaultKey []byte) (*Vault, error) {
	if len(vaultKey) != 32 {
		return nil, ErrUnsafe
	}
	zeros := make([]byte, 32)
	box, err := ecdh.X25519().NewPrivateKey(derive(vaultKey, zeros, "KBV1 drop box"))
	if err != nil {
		return nil, err
	}
	return &Vault{h: h, meta: derive(vaultKey, zeros, "KBV1 meta"), box: box}, nil
}

// Device is one on the vault's list: its public key, its name, and the vault's folders it may drop into.
type Device struct {
	Key     string
	Name    string
	Folders []string
}

func (v *Vault) list() (raw []map[string]json.RawMessage, err error) {
	var sealed string
	if have, ok := v.h.all["droppers"]; !ok || string(have) == "null" {
		return nil, nil
	} else if json.Unmarshal(have, &sealed) != nil {
		return nil, ErrUnsafe
	}
	b, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return nil, ErrUnsafe
	}
	if b, err = open(v.meta, b, "KBV1 droppers"); err != nil || json.Unmarshal(b, &raw) != nil {
		return nil, ErrUnsafe
	}
	return raw, nil
}

func deviceOf(raw map[string]json.RawMessage) (d Device) {
	json.Unmarshal(raw["key"], &d.Key)
	json.Unmarshal(raw["name"], &d.Name)
	json.Unmarshal(raw["folders"], &d.Folders)
	return d
}

// Devices are those on the vault's list.
func (v *Vault) Devices() ([]Device, error) {
	raw, err := v.list()
	var out []Device
	for _, r := range raw {
		out = append(out, deviceOf(r))
	}
	return out, err
}

// With is the header's text with d on the list under name, allowed to drop into folders only. What others wrote there stays.
func (v *Vault) With(d *Dropper, name string, folders []string) (string, error) {
	raw, err := v.list()
	if err != nil {
		return "", err
	}
	mine := map[string]json.RawMessage{}
	at := slices.IndexFunc(raw, func(r map[string]json.RawMessage) bool { return deviceOf(r).Key == d.Key() })
	if at >= 0 {
		mine = raw[at]
	} else {
		raw = append(raw, mine)
	}
	for field, value := range map[string]any{"key": d.Key(), "name": name, "folders": folders} {
		if mine[field], err = toJSON(value); err != nil {
			return "", err
		}
	}
	ids := []string{}
	for _, r := range raw {
		if key, err := base64.StdEncoding.DecodeString(deviceOf(r).Key); err == nil {
			ids = append(ids, b64(idOf(key)))
		}
	}
	text, err := toJSON(raw)
	if err != nil {
		return "", err
	}
	all := map[string]json.RawMessage{}
	for k, have := range v.h.all {
		all[k] = have
	}
	if all["droppers"], err = toJSON(b64(seal(v.meta, text, "KBV1 droppers"))); err != nil {
		return "", err
	}
	if all["dropper_ids"], err = toJSON(ids); err != nil {
		return "", err
	}
	out, err := toJSON(all)
	if err == nil && len(out) > maxHeader {
		err = ErrFull
	}
	return string(out), err
}

// --- A device that may drop ----------------------------------------------------

// Dropper is what this computer keeps: its signing key, the drop box as the open vault said it, and which vault that was. It is a secret of
// this computer, and opens nothing.
type Dropper struct {
	Seed []byte   `json:"seed"`
	Box  []byte   `json:"box"`
	Of   []string `json:"of"`
}

// NewDropper makes one for an open vault: only then is the box known to be the right one. Never from what the server says of it, or a
// server could hand out a box of its own and read all that is dropped.
func (v *Vault) NewDropper() *Dropper {
	return &Dropper{Seed: random(ed25519.SeedSize), Box: v.box.PublicKey().Bytes(), Of: v.h.marks()}
}

// Fits says whether d was made for this very vault, now that it is open.
func (v *Vault) Fits(d *Dropper) bool {
	return d.Whole() && bytes.Equal(d.Box, v.box.PublicKey().Bytes())
}

// Whole says whether nothing of it is missing.
func (d *Dropper) Whole() bool {
	return d != nil && len(d.Seed) == ed25519.SeedSize && len(d.Box) == 32 && len(d.Of) > 0
}

// As is d with the vault noted as it is now: its password or its recovery key may have been changed since. What is sealed is for the
// same box as before, whatever the header says.
func (d *Dropper) As(h *Header) *Dropper {
	now := *d
	now.Of = h.marks()
	return &now
}

// Noted says whether d is noted for the vault just as this header has it.
func (d *Dropper) Noted(h *Header) bool { return slices.Equal(d.Of, h.marks()) }

// BoxName tells the box it seals for from another.
func (d *Dropper) BoxName() string { return b64(d.Box) }

// SumOf is the SHA-256 of a sealed name in hex, by which the server is asked whether it still is that one.
func SumOf(name string) string {
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:])
}

// IsFor says whether the vault of this header may be the one d is for. One that was started over has another box: what is sealed for the
// old one, nobody can open.
func (d *Dropper) IsFor(h *Header) bool {
	return slices.ContainsFunc(h.marks(), func(m string) bool { return slices.Contains(d.Of, m) })
}

func (d *Dropper) pair() ed25519.PrivateKey { return ed25519.NewKeyFromSeed(d.Seed) }
func (d *Dropper) public() []byte           { return d.pair().Public().(ed25519.PublicKey) }

// Key is its public key, as the list has it.
func (d *Dropper) Key() string { return b64(d.public()) }

func idOf(public []byte) []byte {
	sum := sha256.Sum256(public)
	return sum[:8]
}

func (d *Dropper) id() []byte { return idOf(d.public()) }

// Meta is what a dropped name says of its file.
type Meta struct {
	FileID  string `json:"file_id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Size    int64  `json:"size"`
	Mtime   int64  `json:"mtime"` // milliseconds
	Folder  string `json:"folder,omitempty"`
	FileKey string `json:"file_key"`
}

// Prefix begins every dropped name; one that the vault took in has none.
const Prefix = "d1."

// Name seals what a file is: for the vault alone to read, and for this computer alone to have made.
func (d *Dropper) Name(m Meta) (string, error) {
	if m.Name == "" || strings.Contains(m.Name, "/") || !PlainPath(m.Name) || m.Folder != "" && !PlainPath(m.Folder) || m.Size < 0 {
		return "", fmt.Errorf("%q cannot be a name in the vault", m.Name)
	}
	plain, err := toJSON(m)
	if err != nil {
		return "", err
	}
	box, err := ecdh.X25519().NewPublicKey(d.Box)
	if err != nil {
		return "", err
	}
	once, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	shared, err := once.ECDH(box) // refuses a point of low order
	if err != nil {
		return "", err
	}
	eph := once.PublicKey().Bytes()
	sealed := seal(derive(shared, slices.Concat(eph, d.Box), "KBD1 meta"), plain, "KBD1 meta")
	signature := ed25519.Sign(d.pair(), signed(d.Box, eph, d.id(), sealed))
	out := Prefix + b64(slices.Concat(eph, d.id(), sealed, signature))
	if len(out) > maxMeta {
		return "", ErrLongName
	}
	return out, nil
}

func signed(box, eph, id, sealed []byte) []byte {
	return slices.Concat([]byte("KBD1 meta signature"), box, eph, id, sealed)
}

// PlainPath says whether p is names with "/" between them, none of which leads anywhere: no "..", no empty one. The vault asks the same of
// a dropped file's folder.
func PlainPath(p string) bool {
	for name := range strings.SplitSeq(p, "/") {
		if name == "" || name == "." || name == ".." || strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			return false
		}
	}
	return true
}
