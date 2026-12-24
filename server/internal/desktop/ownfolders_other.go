//go:build !linux && !windows

package desktop

func systemFolders(home string) []OwnFolder { return homeFolders(home) }
