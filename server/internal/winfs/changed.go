//go:build windows

package winfs

import (
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// When anything of a file last changed, its content, its name or its dates: the disk notes it by itself, and the usual ways to set a
// file's dates leave it alone. Go's own listing reads it and leaves it out. In nanoseconds since 1970; 0 where a disk does not note it (FAT).

// fullDirInfo is Windows' FILE_FULL_DIR_INFO, one entry of a listing.
type fullDirInfo struct {
	next, _                                 uint32
	created, accessed, written, changed     int64
	size, room                              int64
	attributes, nameLength, extraAttributes uint32
	name                                    [1]uint16
}

// basicInfo is Windows' FILE_BASIC_INFO.
type basicInfo struct {
	created, accessed, written, changed int64
	attributes                          uint32
}

// notHere are the marks of a file whose content another program keeps elsewhere, as OneDrive does after "Free up space": reading it
// fetches it.
const notHere = windows.FILE_ATTRIBUTE_OFFLINE | windows.FILE_ATTRIBUTE_RECALL_ON_OPEN | windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS

// noted is 0 also for a file whose content is not here. Taking it away is a change to the disk, and nothing of the file has changed:
// whoever read it again for that would bring everything back that was to make room.
func noted(attributes uint32, ticks int64) int64 {
	if ticks <= 0 || attributes&notHere != 0 {
		return 0
	}
	f := windows.Filetime{LowDateTime: uint32(ticks), HighDateTime: uint32(ticks >> 32)}
	return max(f.Nanoseconds(), 0)
}

// ChangeTimes is of all that is in a folder, by name, from the folder's listing: no file is opened.
func ChangeTimes(dir string) (map[string]int64, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]int64{}
	buf := make([]uint64, 8*1024) // 64 KB, and in step for the entries' numbers
	size := uintptr(len(buf)) * 8
	const head = unsafe.Offsetof(fullDirInfo{}.name)
	for class := uint32(windows.FileFullDirectoryRestartInfo); ; class = windows.FileFullDirectoryInfo {
		err := windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), class, (*byte)(unsafe.Pointer(&buf[0])), uint32(size))
		switch {
		case errors.Is(err, windows.ERROR_NO_MORE_FILES), errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && class == windows.FileFullDirectoryRestartInfo:
			return out, nil // the second: an empty disk
		case err != nil:
			return nil, &os.PathError{Op: "list", Path: dir, Err: err}
		}
		for at := uintptr(0); ; {
			if at+head > size {
				return nil, &os.PathError{Op: "list", Path: dir, Err: windows.ERROR_INVALID_DATA}
			}
			e := (*fullDirInfo)(unsafe.Add(unsafe.Pointer(&buf[0]), at))
			if at+head+uintptr(e.nameLength) > size {
				return nil, &os.PathError{Op: "list", Path: dir, Err: windows.ERROR_INVALID_DATA}
			}
			out[windows.UTF16ToString(unsafe.Slice(&e.name[0], e.nameLength/2))] = noted(e.attributes, e.changed)
			if e.next == 0 {
				break
			}
			at += uintptr(e.next)
		}
	}
}

// ChangeTime is of the one file at path; 0 when it cannot be asked.
func ChangeTime(path string) int64 {
	p, err := windows.UTF16PtrFromString(long(path))
	if err != nil {
		return 0
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(h)
	var info basicInfo
	if err := windows.GetFileInformationByHandleEx(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return 0
	}
	return noted(info.attributes, info.changed)
}
