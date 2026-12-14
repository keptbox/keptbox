//go:build !unix

package drive

func statfs(string) (free, total int64, ok bool) { return 0, 0, false }
