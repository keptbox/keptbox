// Package ids generates identifiers.
package ids

import (
	"crypto/rand"
	"encoding/base64"

	"github.com/oklog/ulid/v2"
)

// New returns a new ULID string: sortable by creation time, unique.
func New() string { return ulid.Make().String() }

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
