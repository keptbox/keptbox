//go:build cgo

package desktop

import "github.com/keptbox/keptbox/server/internal/macfs"

type folderWatch = macfs.Watcher

func watchFolder(root string) (*folderWatch, error) { return macfs.Watch(root) }
