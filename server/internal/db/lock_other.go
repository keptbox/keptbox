//go:build !unix

package db

// Lock does nothing here: this platform is not one KeptBox runs on in production.
func Lock(string) (func(), error) { return func() {}, nil }
