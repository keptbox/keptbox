//go:build !linux

package desktop

import (
	"errors"
	"os"
)

func (c *Client) mountFolder(e *Engine) error {
	return errors.New("files on demand need Linux")
}

func recoverMount(string) error { return nil }

func canRestoreMode(string, os.FileInfo) error { return errNoDemand }
func restoreMode(*os.File, os.FileMode) error  { return nil }
