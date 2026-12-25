package desktop_test

import "syscall"

// hide hides a file as the Finder's own `chflags hidden` does.
func hide(p string) error { return syscall.Chflags(p, 0x8000) }
