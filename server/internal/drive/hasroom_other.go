//go:build !linux

package drive

import "os"

func hasRoom(*os.File, int64) error { return nil }
