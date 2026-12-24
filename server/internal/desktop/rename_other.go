//go:build !linux && !windows && !darwin

package desktop

func renameNew(from, to string) error { return renameReserved(from, to) }
