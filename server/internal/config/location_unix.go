//go:build unix

package config

import (
	"os"
	"path/filepath"
	"syscall"
)

// sameDiskAsRoot looks at the nearest folder that exists: the rest will be created there.
func sameDiskAsRoot(path string) bool {
	var root, here syscall.Stat_t
	if syscall.Stat("/", &root) != nil {
		return false
	}
	for {
		if err := syscall.Stat(path, &here); err == nil {
			return here.Dev == root.Dev
		} else if !os.IsNotExist(err) {
			return false
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}
