//go:build windows

package winfs

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The Explorer's part (desktop/windows/marks, ADR 0091) is the one thing of KeptBox's that needs an administrator: Windows reads which
// signs there are from the computer's part of the registry alone. It is carried inside the program, and put into Program Files, where
// nothing that runs as the person can change what the Explorer loads.

// signNames are the three signs by their class. Windows takes the first fifteen names of all programs, and spaces come first.
var signNames = []struct{ class, name string }{
	{"{8E1F4B50-6C0D-4C1A-9B57-3A7D2C90E1A4}", "  KeptBox1"},
	{"{8E1F4B51-6C0D-4C1A-9B57-3A7D2C90E1A4}", "  KeptBox2"},
	{"{8E1F4B52-6C0D-4C1A-9B57-3A7D2C90E1A4}", "  KeptBox3"},
}

const (
	allSigns   = `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\ShellIconOverlayIdentifiers`
	allClasses = `SOFTWARE\Classes\CLSID`
	signsFile  = "KeptBoxMarks-"
)

// ErrRefused is a person, or whoever looks after the computer, who said no to what needs an administrator.
var ErrRefused = errors.New("Windows was not given leave")

func signsFolder() (string, error) {
	p, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	return filepath.Join(p, "KeptBox"), err
}

// SignsThere says whether the Explorer's part is in place.
func SignsThere() bool {
	for _, s := range signNames {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, allClasses+`\`+s.class+`\InprocServer32`, registry.QUERY_VALUE)
		if err != nil {
			return false
		}
		file, _, err := k.GetStringValue("")
		k.Close()
		if err != nil {
			return false
		}
		if _, err := os.Stat(file); err != nil {
			return false
		}
		k, err = registry.OpenKey(registry.LOCAL_MACHINE, allSigns+`\`+s.name, registry.QUERY_VALUE)
		if err != nil {
			return false
		}
		k.Close()
	}
	return true
}

// OwnSigns is the Explorer's part as this program carries it.
func OwnSigns() ([]byte, error) {
	res, err := windows.FindResource(0, "KEPTBOXMARKS", windows.ResourceID(10)) // RT_RCDATA
	if err != nil {
		return nil, err
	}
	return windows.LoadResourceData(0, res)
}

// PutSigns puts the Explorer's part in place, as an administrator.
func PutSigns(dll []byte) error {
	dir, err := signsFolder()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Under a name of its own: the Explorer holds the one it has loaded.
	sum := sha256.Sum256(dll)
	file := filepath.Join(dir, fmt.Sprintf("%s%x.dll", signsFile, sum[:6]))
	if was, err := os.ReadFile(file); err != nil || !bytes.Equal(was, dll) {
		if err := os.WriteFile(file, dll, 0o644); err != nil {
			return err
		}
	}
	for _, s := range signNames {
		for _, e := range []struct{ key, name, to string }{
			{allClasses + `\` + s.class, "", "KeptBox"},
			{allClasses + `\` + s.class + `\InprocServer32`, "", file},
			{allClasses + `\` + s.class + `\InprocServer32`, "ThreadingModel", "Apartment"},
			{allSigns + `\` + s.name, "", s.class},
		} {
			k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, e.key, registry.SET_VALUE)
			if err != nil {
				return err
			}
			err = k.SetStringValue(e.name, e.to)
			k.Close()
			if err != nil {
				return err
			}
		}
	}
	removeSigns(dir, file)
	PlacesChanged()
	return nil
}

// TakeSigns takes the Explorer's part away again, as an administrator.
func TakeSigns() error {
	var failed error
	for _, s := range signNames {
		for _, key := range []string{allSigns + `\` + s.name, allClasses + `\` + s.class + `\InprocServer32`, allClasses + `\` + s.class} {
			if err := registry.DeleteKey(registry.LOCAL_MACHINE, key); err != nil && !errors.Is(err, registry.ErrNotExist) {
				failed = errors.Join(failed, err)
			}
		}
	}
	if dir, err := signsFolder(); err == nil {
		removeSigns(dir, "")
		if os.Remove(dir) != nil { // empty now, or when Windows has started again
			atStart(dir)
		}
	}
	PlacesChanged()
	return failed
}

// removeSigns removes the files but keep; one the Explorer holds goes when Windows starts the next time.
func removeSigns(dir, keep string) {
	in, _ := os.ReadDir(dir)
	for _, f := range in {
		p := filepath.Join(dir, f.Name())
		if strings.HasPrefix(f.Name(), signsFile) && strings.HasSuffix(f.Name(), ".dll") && p != keep && os.Remove(p) != nil {
			atStart(p)
		}
	}
}

func atStart(p string) {
	if name, err := windows.UTF16PtrFromString(p); err == nil {
		windows.MoveFileEx(name, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
	}
}

type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	hwnd       windows.Handle
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instApp    windows.Handle
	idList     uintptr
	class      *uint16
	keyClass   windows.Handle
	hotKey     uint32
	icon       windows.Handle
	process    windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// AsAdmin runs program with one word as an administrator, after Windows has asked the person, and waits for its end.
func AsAdmin(program, word string) error {
	info := shellExecuteInfo{mask: 0x40 | 0x100, show: windows.SW_HIDE} // SEE_MASK_NOCLOSEPROCESS, SEE_MASK_NOASYNC
	info.size = uint32(unsafe.Sizeof(info))
	var err error
	for to, s := range map[**uint16]string{&info.verb: "runas", &info.file: program, &info.parameters: word} {
		if *to, err = windows.UTF16PtrFromString(s); err != nil {
			return err
		}
	}
	if ok, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return ErrRefused
		}
		return err
	}
	if info.process == 0 {
		return errors.New("Windows started nothing")
	}
	defer windows.CloseHandle(info.process)
	if s, err := windows.WaitForSingleObject(info.process, uint32(time.Minute/time.Millisecond)); err != nil || s != windows.WAIT_OBJECT_0 {
		return errors.New("it did not end")
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("it ended with %d", code)
	}
	return nil
}
