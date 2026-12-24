//go:build !linux

package desktop

// PutShareEntries is Linux's: elsewhere the installer or the program's own part does it.
func PutShareEntries(string) error { return nil }
