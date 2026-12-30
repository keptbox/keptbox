package desktop

import "github.com/keptbox/keptbox/server/internal/winfs"

// bornAt is the same for all on a disk that never gives a number twice: NTFS counts in it how often its place was used. FAT and exFAT, which give
// them again, are known by their having no time of the last change. The date a file was made is no help here: programs set it as they like.
func bornAt(p string) int64 {
	if winfs.ChangeTime(p) == 0 {
		return notTold
	}
	return 1
}
