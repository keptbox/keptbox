package desktop

import "github.com/keptbox/keptbox/server/internal/winfs"

type folderWatch = winfs.Watcher

func watchFolder(root string) (*folderWatch, error) { return winfs.Watch(root) }
