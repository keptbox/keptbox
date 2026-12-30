package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
)

// Everything on the target is sealed with keys from one passphrase. Each object
// has its own key, from a random salt in front of it, and is split into chunks
// bound to the object's name, their position, and whether they are the last, so
// objects cannot be swapped, reordered or cut off without it being noticed.

const (
	chunkSize = 1 << 20
	tagSize   = 16
	saltSize  = 16
	version   = 1
)

var magic = []byte("KBB1")

// ErrWrongKey means the passphrase does not open this repository.
var ErrWrongKey = errors.New("wrong passphrase, or not a KeptBox backup")

// ErrDamaged means something on the target was changed or cut off.
var ErrDamaged = errors.New("the backup is damaged or was changed")

// Keys are what a passphrase opens.
type Keys struct {
	master []byte
}

// Config is the one object readable without the passphrase, needed to
// derive the key. Check proves that a key is the right one.
type Config struct {
	Version int    `json:"version"`
	Salt    []byte `json:"salt"`
	Memory  uint32 `json:"memory"` // KiB
	Time    uint32 `json:"time"`
	Threads uint8  `json:"threads"`
	Check   []byte `json:"check"`
}

func subKey(master []byte, purpose string, salt []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, master, salt, "KBB1 "+purpose, 32)
}

func checkValue(master []byte) ([]byte, error) { return subKey(master, "check", nil) }

// What deriving a key costs: 64 MB (in KiB), three passes, one thread. Another cost needs another version.
const (
	keyMemory  = 64 << 10
	keyTime    = 3
	keyThreads = 1
)

// NewConfig makes the settings of a new repository, and its keys.
func NewConfig(passphrase string) (Config, Keys, error) {
	c := Config{Version: version, Salt: make([]byte, saltSize), Memory: keyMemory, Time: keyTime, Threads: keyThreads}
	rand.Read(c.Salt)
	master := argon2.IDKey([]byte(passphrase), c.Salt, c.Time, c.Memory, c.Threads, 32)
	check, err := checkValue(master)
	if err != nil {
		return Config{}, Keys{}, err
	}
	c.Check = check
	return c, Keys{master}, nil
}

// Open derives the keys from a passphrase. The settings come from the target, and whoever can write there
// could ask for gigabytes and minutes: only the cost KeptBox itself writes is paid.
func (c Config) Open(passphrase string) (Keys, error) {
	if c.Version != version || len(c.Salt) != saltSize || c.Memory != keyMemory || c.Time != keyTime || c.Threads != keyThreads {
		return Keys{}, ErrWrongKey
	}
	master := argon2.IDKey([]byte(passphrase), c.Salt, c.Time, c.Memory, c.Threads, 32)
	check, err := checkValue(master)
	if err != nil {
		return Keys{}, err
	}
	if !hmac.Equal(check, c.Check) {
		return Keys{}, ErrWrongKey
	}
	return Keys{master}, nil
}

// KeysFrom and Master keep keys between runs, on the server.
func KeysFrom(hexKey string) (Keys, error) {
	master, err := hex.DecodeString(hexKey)
	if err != nil || len(master) != 32 {
		return Keys{}, ErrWrongKey
	}
	return Keys{master}, nil
}

func (k Keys) Master() string { return hex.EncodeToString(k.master) }

// blobName hides a file's content hash: without the key, equal names are all
// the target can learn.
func (k Keys) blobName(contentHash string) (string, error) {
	key, err := subKey(k.master, "names", nil)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(contentHash))
	return hex.EncodeToString(m.Sum(nil)), nil
}

func (k Keys) aead(salt []byte) (cipher.AEAD, error) {
	key, err := subKey(k.master, "objects", salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func nonce(index uint64, last bool) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n[4:], index)
	if last {
		n[0] = 1
	}
	return n
}

func chunkData(name string, index uint64, last bool) []byte {
	return []byte(fmt.Sprintf("KBB1\x00%s\x00%d\x00%t", name, index, last))
}

// SealedSize is how large a plain object of size bytes is on the target.
func SealedSize(size int64) int64 {
	chunks := (size + chunkSize - 1) / chunkSize
	if chunks == 0 {
		chunks = 1
	}
	return int64(len(magic)) + saltSize + size + chunks*tagSize
}

// seal writes r to w, encrypted for the object called name.
func (k Keys) seal(w io.Writer, r io.Reader, name string) error {
	salt := make([]byte, saltSize)
	rand.Read(salt)
	gcm, err := k.aead(salt)
	if err != nil {
		return err
	}
	if _, err := w.Write(append(append([]byte{}, magic...), salt...)); err != nil {
		return err
	}
	cur, next := make([]byte, chunkSize), make([]byte, chunkSize)
	n, err := io.ReadFull(r, cur)
	for index := uint64(0); ; index++ {
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		last := err != nil
		var m int
		var nextErr error
		if !last {
			m, nextErr = io.ReadFull(r, next)
			if errors.Is(nextErr, io.EOF) {
				last = true // the file ended exactly at a chunk
			} else if nextErr != nil && !errors.Is(nextErr, io.ErrUnexpectedEOF) {
				return nextErr
			}
		}
		if _, werr := w.Write(gcm.Seal(nil, nonce(index, last), cur[:n], chunkData(name, index, last))); werr != nil {
			return werr
		}
		if last {
			return nil
		}
		cur, next, n, err = next, cur, m, nextErr
	}
}

// open reads an object back. An error means nothing that was written
// to w from this object can be trusted.
func (k Keys) open(w io.Writer, r io.Reader, name string) error {
	head := make([]byte, len(magic)+saltSize)
	if _, err := io.ReadFull(r, head); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return err // it could not be read: that says nothing about what it is
	} else if err != nil || !bytes.Equal(head[:len(magic)], magic) {
		return ErrDamaged
	}
	gcm, err := k.aead(head[len(magic):])
	if err != nil {
		return err
	}
	cur, next := make([]byte, chunkSize+tagSize), make([]byte, chunkSize+tagSize)
	n, rerr := io.ReadFull(r, cur)
	for index := uint64(0); ; index++ {
		if rerr != nil && !errors.Is(rerr, io.EOF) && !errors.Is(rerr, io.ErrUnexpectedEOF) {
			return rerr
		}
		last := rerr != nil
		var m int
		var nextErr error
		if !last {
			m, nextErr = io.ReadFull(r, next)
			if errors.Is(nextErr, io.EOF) {
				last = true
			} else if nextErr != nil && !errors.Is(nextErr, io.ErrUnexpectedEOF) {
				return nextErr
			}
		}
		plain, err := gcm.Open(nil, nonce(index, last), cur[:n], chunkData(name, index, last))
		if err != nil {
			return ErrDamaged
		}
		if _, err := w.Write(plain); err != nil {
			return err
		}
		if last {
			return nil
		}
		cur, next, n, rerr = next, cur, m, nextErr
	}
}

func (k Keys) sealJSON(v any, name string) ([]byte, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = k.seal(&out, bytes.NewReader(plain), name)
	return out.Bytes(), err
}

func (k Keys) openJSON(r io.Reader, name string, v any) error {
	var plain bytes.Buffer
	if err := k.open(&plain, r, name); err != nil {
		return err
	}
	return json.Unmarshal(plain.Bytes(), v)
}
