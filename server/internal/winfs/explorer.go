//go:build windows

package winfs

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// A folder as a place of its own in the Explorer (ADR 0091): in the menu at the left, and in This PC beside the disks. Windows reads such a
// place from the person's own part of the registry; nobody has to be asked, and no file is added.

const (
	placeClasses = `Software\Classes\CLSID`
	ourPlaces    = `Software\KeptBox\Places` // which are ours, for the uninstaller
	hiddenIcons  = `Software\Microsoft\Windows\CurrentVersion\Explorer\HideDesktopIcons\NewStartPanel`
)

// placeLists are where the Explorer looks for places: what is on the desktop is at the left, but for the desktop itself it is hidden.
var placeLists = []string{
	`Software\Microsoft\Windows\CurrentVersion\Explorer\Desktop\NameSpace`,
	`Software\Microsoft\Windows\CurrentVersion\Explorer\MyComputer\NameSpace`,
}

// placeID is the class a folder gets: always the same one for the same folder.
func placeID(folder string) string {
	h := sha256.Sum256([]byte("keptbox place " + strings.ToLower(folder)))
	h[6], h[8] = h[6]&0x0f|0x80, h[8]&0x3f|0x80 // a GUID of one's own making
	return fmt.Sprintf("{%X-%X-%X-%X-%X}", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

// PutPlace makes folder a place called name, with the icon of program.
func PutPlace(folder, name, program string) error {
	id := placeID(folder)
	class := placeClasses + `\` + id
	type entry struct {
		key, name string
		to        any
	}
	in := []entry{
		{ourPlaces, id, folder}, // first: whatever is left half done is found again
		{class, "", name},
		{class, "SortOrderIndex", uint32(0x42)},
		{class, "System.IsPinnedToNameSpaceTree", uint32(1)},
		{class + `\DefaultIcon`, "", program + ",0"},
		{class + `\InProcServer32`, "", expand(`%SystemRoot%\system32\shell32.dll`)},
		{class + `\Instance`, "CLSID", "{0E5AAE11-A475-4c5b-AB00-C66DE400274E}"}, // Windows' own: a folder that stands for another
		{class + `\Instance\InitPropertyBag`, "Attributes", uint32(0x11)},
		{class + `\Instance\InitPropertyBag`, "TargetFolderPath", folder},
		{class + `\ShellFolder`, "FolderValueFlags", uint32(0x28)},
		{class + `\ShellFolder`, "Attributes", uint32(0xF080004D)},
		{hiddenIcons, id, uint32(1)},
	}
	for _, l := range placeLists {
		in = append(in, entry{l + `\` + id, "", name})
	}
	for _, e := range in {
		if err := put(e.key, e.name, e.to); err != nil {
			return fmt.Errorf("%s: %w", e.key, err)
		}
	}
	PlacesChanged()
	return nil
}

type expand string

func put(key, name string, to any) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	switch v := to.(type) {
	case uint32:
		return k.SetDWordValue(name, v)
	case expand:
		return k.SetExpandStringValue(name, string(v))
	}
	return k.SetStringValue(name, to.(string))
}

// TakePlace takes away what PutPlace made for folder.
func TakePlace(folder string) error { return takePlace(placeID(folder)) }

func takePlace(id string) error {
	var failed error
	missing := func(err error) bool { return err == nil || errors.Is(err, registry.ErrNotExist) }
	for _, l := range placeLists {
		if err := registry.DeleteKey(registry.CURRENT_USER, l+`\`+id); !missing(err) {
			failed = errors.Join(failed, err)
		}
	}
	class := placeClasses + `\` + id
	for _, k := range []string{`\ShellFolder`, `\Instance\InitPropertyBag`, `\Instance`, `\InProcServer32`, `\DefaultIcon`, ``} {
		if err := registry.DeleteKey(registry.CURRENT_USER, class+k); !missing(err) {
			failed = errors.Join(failed, err)
		}
	}
	last := []string{hiddenIcons}
	if failed == nil {
		last = append(last, ourPlaces)
	}
	for _, key := range last {
		k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
		if err != nil {
			continue
		}
		if err := k.DeleteValue(id); !missing(err) {
			failed = errors.Join(failed, err)
		}
		k.Close()
	}
	PlacesChanged()
	return failed
}

// LeavePlaces takes away every place this program made.
func LeavePlaces() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, ourPlaces, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	ids, err := k.ReadValueNames(-1)
	k.Close()
	for _, id := range ids {
		err = errors.Join(err, takePlace(id))
	}
	if err == nil {
		registry.DeleteKey(registry.CURRENT_USER, ourPlaces)
		registry.DeleteKey(registry.CURRENT_USER, `Software\KeptBox`)
	}
	return err
}

var changeNotify = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify")

// PlacesChanged has the Explorer read its places again.
func PlacesChanged() { changeNotify.Call(0x08000000, 0, 0, 0) } // SHCNE_ASSOCCHANGED
