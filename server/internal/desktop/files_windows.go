package desktop

import (
	"path/filepath"

	"github.com/keptbox/keptbox/server/internal/winfs"
)

func renameNew(from, to string) error { return winfs.Move(from, to) }

// replaceFile puts from in the place of to. Not os.Rename: a virus scanner that looks at one of them would fail it.
func replaceFile(from, to string) error { return winfs.Replace(from, to) }

func diskSpace(path string) (free, total int64, err error) { return winfs.Space(path) }

// hideOwn has Explorer leave the engine's own folder out: a dot in front does not hide a name here.
func hideOwn(root string) { winfs.Hide(filepath.Join(root, Kept)) }
