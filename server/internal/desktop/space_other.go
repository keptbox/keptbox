//go:build !unix && !windows

package desktop

import "math"

// Keep the existing download behavior on systems without statfs.
func diskSpace(string) (int64, int64, error) { return math.MaxInt64, 0, nil }
