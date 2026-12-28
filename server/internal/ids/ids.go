// Package ids generates identifiers.
package ids

import (
	"crypto/rand"
	"encoding/base64"

	"github.com/oklog/ulid/v2"
)

// entropy is the system's own randomness. The library's (ulid.Make) begins in one of about two billion places, so that one number gives away
// all the others; numbers made in the same millisecond still follow each other, by a random step.
var entropy = &ulid.LockedMonotonicReader{MonotonicReader: ulid.Monotonic(rand.Reader, 0)}

// New returns a new ULID string: sortable by creation time, unique, and not to be worked out from others.
func New() string { return ulid.MustNew(ulid.Now(), entropy).String() }

// Valid reports whether s is written as New writes an identifier.
func Valid(s string) bool {
	id, err := ulid.ParseStrict(s)
	return err == nil && id.String() == s
}

// Token returns a random 256-bit URL-safe secret.
func Token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
