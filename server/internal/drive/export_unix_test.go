//go:build unix

package drive

import "os"

func atDir(dir string, f func(fd int) error) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return f(int(d.Fd()))
}

// RenameNoReplaceIn is renameNoReplace within one folder, for tests.
func RenameNoReplaceIn(dir, from, to string) error {
	return atDir(dir, func(fd int) error { return renameNoReplace(fd, from, fd, to) })
}

// MoveAcross is the cross-file-system move, for tests (run on one file system).
func MoveAcross(srcDir, from, dstDir, to string) error {
	return atDir(srcDir, func(s int) error {
		return atDir(dstDir, func(d int) error { return moveAcross(s, from, d, to) })
	})
}

// WhileMovingAcross has f called when the copy is in its place, and the file still in its own; nil for no more.
func WhileMovingAcross(f func()) { whileMovingAcross = f }
