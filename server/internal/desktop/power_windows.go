package desktop

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var getPower = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

func battery() (has, on bool) {
	var s struct { // SYSTEM_POWER_STATUS
		line, flag, percent, saver byte
		left, full                 uint32
	}
	ok, _, _ := getPower.Call(uintptr(unsafe.Pointer(&s)))
	if ok == 0 || s.flag&128 != 0 { // none, or not known (255)
		return false, false
	}
	return true, s.line == 0 // 1: plugged in, 255: not known
}
