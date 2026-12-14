//go:build windows

package desktop

import (
	"io/fs"

	"golang.org/x/sys/windows"
)

// inode is not in what a listing gives on Windows: fileID reads it, for the few paths that need it.
func inode(fs.FileInfo) uint64 { return 0 }

// fileID is the file's index on its volume (NTFS keeps it across renames), with the volume's serial.
func fileID(path string) uint64 {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return 0
	}
	return uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow) ^ uint64(info.VolumeSerialNumber)<<48
}
