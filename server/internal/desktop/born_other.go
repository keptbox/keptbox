//go:build !linux && !darwin && !windows

package desktop

func bornAt(string) int64 { return notTold }
