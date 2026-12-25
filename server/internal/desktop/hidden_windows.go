package desktop

import (
	"io/fs"
	"syscall"
)

// hiddenHere says whether the system hides it, whatever its name.
var hiddenHere = func(d fs.DirEntry) bool {
	fi, err := d.Info()
	if err != nil {
		return false
	}
	a, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return ok && a.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}
