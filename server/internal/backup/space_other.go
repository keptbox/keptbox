//go:build !unix

package backup

func statFree(string) (int64, bool) { return 0, false }

func totalSpace(string) int64 { return 0 }
