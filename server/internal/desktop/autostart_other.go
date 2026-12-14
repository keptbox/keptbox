//go:build !windows

package desktop

func windowsRunKey(bool, string) bool { return false }
