package desktop

import (
	"io/fs"
	"syscall"
)

// hiddenHere says whether the system hides it, whatever its name (UF_HIDDEN, as chflags hidden sets it).
var hiddenHere = func(d fs.DirEntry) bool {
	fi, err := d.Info()
	if err != nil {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Flags&0x8000 != 0
}
