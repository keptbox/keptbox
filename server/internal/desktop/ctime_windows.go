package desktop

import (
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/keptbox/keptbox/server/internal/winfs"
)

// ctime is not in what Go reads of a file on Windows: see changeTimes and ctimeAt (ADR 0120).
func ctime(fs.FileInfo) int64 { return 0 }

// ctimeAt is of the one file at p, asked for by itself.
func ctimeAt(p string, _ fs.FileInfo) int64 { return winfs.ChangeTime(p) }

// changeTimes reads them folder by folder, while a tree is walked: a file of its own would have to be opened for each.
type changeTimes struct{ open []folderTimes } // the folder looked at and those above it

type folderTimes struct {
	dir string
	at  map[string]int64
}

// of is 0 for a file that came after its folder was listed, and for all in a folder that cannot be listed this way: size and time tell then.
func (c *changeTimes) of(p string, _ fs.FileInfo) int64 {
	dir, name := filepath.Split(p)
	for n := len(c.open); n > 0 && !strings.HasPrefix(dir, c.open[n-1].dir); n-- {
		c.open = c.open[:n-1]
	}
	if n := len(c.open); n == 0 || c.open[n-1].dir != dir {
		at, _ := winfs.ChangeTimes(dir)
		c.open = append(c.open, folderTimes{dir, at})
	}
	return c.open[len(c.open)-1].at[name]
}
