//go:build !unix

package disks

func space(string) (free, total int64, ok bool) { return 0, 0, false }

func canWrite(string) bool { return true }
