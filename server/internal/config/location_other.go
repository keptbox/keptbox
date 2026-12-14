//go:build !unix

package config

func sameDiskAsRoot(string) bool { return false }
