// Package vaulttest opens a vault for tests, as the apps do, and shares no code with what seals: a fault made on both sides would pass
// unseen. The formats are in docs/adr/0017 and 0029.
package vaulttest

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
	"encoding/binary"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Item is what a sealed name says of its file.
type Item struct {
	FileID  string `json:"file_id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Size    int64  `json:"size"`
	Mtime   int64  `json:"mtime"`
	Folder  string `json:"folder"`
	FileKey string `json:"file_key"`
	From    string `json:"-"` // whose it is, on the vault's list
}

func (i Item) Path() string { return path.Join(i.Folder, i.Name) }

type listed struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Folders []string `json:"folders"`
}

// Vault is an open vault.
type Vault struct{ key []byte }

func gcm(key []byte) cipher.AEAD {
	c, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	g, err := cipher.NewGCM(c)
	if err != nil {
		panic(err)
	}
	return g
}

func some(n int) []byte { b := make([]byte, n); rand.Read(b); return b }

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func from64(s string) []byte { b, _ := base64.StdEncoding.DecodeString(s); return b }

func seal(key, plain []byte, label string) string {
	n := some(12)
	return b64(gcm(key).Seal(n, n, plain, []byte(label)))
}

func open(key []byte, sealed, label string) ([]byte, error) {
	b := from64(sealed)
	if len(b) < 28 {
		return nil, errors.New("too short")
	}
	return gcm(key).Open(nil, b[:12], b[12:], []byte(label))
}

func derive(secret, salt []byte, purpose string) []byte {
	k, err := hkdf.Key(sha256.New, secret, salt, purpose, 32)
	if err != nil {
		panic(err)
	}
	return k
}

func (v *Vault) sub(purpose string) []byte { return derive(v.key, make([]byte, 32), purpose) }

func slot(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 3, 65536, 1, 32)
}

// New makes a vault, and its header.
func New(password string) (*Vault, string) {
	v := &Vault{some(32)}
	b, _ := json.Marshal(map[string]any{"version": 1, "kdf": map[string]int{"m": 65536, "t": 3, "p": 1}})
	return v, v.WithPassword(set(string(b), "by_recovery", b64(some(60))), password)
}

func set(header, field string, value any) string {
	var all map[string]any
	json.Unmarshal([]byte(header), &all)
	all[field] = value
	b, _ := json.Marshal(all)
	return string(b)
}

// WithPassword is the header after the password was changed.
func (v *Vault) WithPassword(header, password string) string {
	salt := some(16)
	return set(set(header, "salt", b64(salt)), "by_password", seal(slot(password, salt), v.key, "KBV1 password"))
}

// WithRecovery is the header after the recovery key was made anew.
func (v *Vault) WithRecovery(header string) string { return set(header, "by_recovery", b64(some(60))) }

func (v *Vault) list(header string) (out []listed) {
	var h struct{ Droppers string }
	json.Unmarshal([]byte(header), &h)
	if h.Droppers == "" {
		return nil
	}
	b, err := open(v.sub("KBV1 meta"), h.Droppers, "KBV1 droppers")
	if err != nil || json.Unmarshal(b, &out) != nil {
		panic("the list does not open")
	}
	return out
}

// Devices are the names on the vault's list, each with its folders.
func (v *Vault) Devices(header string) map[string][]string {
	out := map[string][]string{}
	for _, d := range v.list(header) {
		out[d.Name] = d.Folders
	}
	return out
}

// With puts a device on the list, as the phone app does. ids says whether the header tells in the open who is on it.
func (v *Vault) With(header, key, name string, folders []string, ids bool) string {
	return v.save(header, append(v.list(header), listed{key, name, folders}), ids)
}

// Without takes a device off the list.
func (v *Vault) Without(header, name string) string {
	return v.save(header, slices.DeleteFunc(v.list(header), func(d listed) bool { return d.Name == name }), true)
}

func (v *Vault) save(header string, list []listed, ids bool) string {
	b, _ := json.Marshal(list)
	header = set(header, "droppers", seal(v.sub("KBV1 meta"), b, "KBV1 droppers"))
	if ids {
		all := []string{}
		for _, d := range list {
			sum := sha256.Sum256(from64(d.Key))
			all = append(all, b64(sum[:8]))
		}
		header = set(header, "dropper_ids", all)
	}
	return header
}

// Dropped opens a dropped name, from one on the header's list, into one of its folders.
func (v *Vault) Dropped(header, value string) (Item, error) {
	box, err := ecdh.X25519().NewPrivateKey(v.sub("KBV1 drop box"))
	if err != nil {
		return Item{}, err
	}
	keys := map[string][]string{}
	names := map[string]string{}
	for _, d := range v.list(header) {
		keys[d.Key], names[d.Key] = d.Folders, d.Name
	}
	i, key, err := OpenName(box, keys, value)
	i.From = names[key]
	return i, err
}

// OpenName opens a dropped name with the box's private key. on are those who may drop, by their public keys, and where.
func OpenName(box *ecdh.PrivateKey, on map[string][]string, value string) (i Item, key string, err error) {
	all, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "d1."))
	if err != nil || !strings.HasPrefix(value, "d1.") || len(all) < 32+8+12+16+64 {
		return i, "", errors.New("not a dropped name")
	}
	eph, id, sealed, signature := all[:32], all[32:40], all[40:len(all)-64], all[len(all)-64:]
	for k := range on {
		if sum := sha256.Sum256(from64(k)); bytes.Equal(sum[:8], id) {
			key = k
		}
	}
	if key == "" {
		return i, "", errors.New("not on the list")
	}
	public := box.PublicKey().Bytes()
	if !ed25519.Verify(from64(key), slices.Concat([]byte("KBD1 meta signature"), public, eph, id, sealed), signature) {
		return i, "", errors.New("changed")
	}
	other, err := ecdh.X25519().NewPublicKey(eph)
	if err != nil {
		return i, "", err
	}
	secret, err := box.ECDH(other)
	if err != nil {
		return i, "", err
	}
	plain, err := open(derive(secret, slices.Concat(eph, public), "KBD1 meta"), b64(sealed), "KBD1 meta")
	if err != nil {
		return i, "", err
	}
	if err := json.Unmarshal(plain, &i); err != nil {
		return i, "", err
	}
	if !slices.ContainsFunc(on[key], func(f string) bool { return i.Folder == f || strings.HasPrefix(i.Folder, f+"/") }) {
		return i, "", errors.New("outside its folders: " + i.Folder)
	}
	return i, key, nil
}

// Own is an item's name once the vault took it in.
func (v *Vault) Own(i Item) string {
	b, _ := json.Marshal(i)
	return seal(v.sub("KBV1 meta"), b, "KBV1 meta")
}

// Named opens such a name.
func (v *Vault) Named(name string) (i Item, err error) {
	b, err := open(v.sub("KBV1 meta"), name, "KBV1 meta")
	if err != nil {
		return i, err
	}
	return i, json.Unmarshal(b, &i)
}

// Unseal opens a sealed file with the key in its name.
func Unseal(i Item, file []byte) ([]byte, error) {
	const header, chunk = 80, 1<<20 + 16
	id := from64(i.FileID)
	if len(file) < header || string(file[:4]) != "KBV1" || !bytes.Equal(file[4:20], id) {
		return nil, errors.New("not this file")
	}
	g, rest, out := gcm(from64(i.FileKey)), file[header:], []byte{}
	for n := uint64(0); len(rest) > 0; n++ {
		part := rest[:min(len(rest), chunk)]
		rest = rest[len(part):]
		nonce := make([]byte, 12)
		if len(rest) == 0 {
			nonce[0] = 1
		}
		binary.BigEndian.PutUint64(nonce[4:], n)
		plain, err := g.Open(nil, nonce, part, slices.Concat(file[:20], nonce[4:], nonce[:1]))
		if err != nil {
			return nil, err
		}
		out = append(out, plain...)
	}
	if int64(len(out)) < i.Size || len(bytes.Trim(out[i.Size:], "\x00")) != 0 {
		return nil, errors.New("the padding is not zeros")
	}
	return out[:i.Size], nil
}
