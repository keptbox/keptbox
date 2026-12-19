//go:build !linux

package desktop

import (
	"errors"
	"os"
)

func renameNew(from, to string) error {
	if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) {
		return os.ErrExist
	}
	return os.Rename(from, to)
}

func (c *Client) mountFolder(e *Engine) error {
	return errors.New("files on demand need Linux")
}

func recoverMount(string) error { return nil }
