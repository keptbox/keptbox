//go:build !linux && !windows && !darwin

package desktop

func battery() (has, on bool) { return false, false }
