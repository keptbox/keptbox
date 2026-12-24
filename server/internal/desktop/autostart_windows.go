//go:build windows

package desktop

import "golang.org/x/sys/windows/registry"

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// windowsRunKey reads (set false) or sets the program in HKCU's Run key; program "" takes it away.
func windowsRunKey(set bool, program string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	if !set {
		_, _, err := k.GetStringValue("KeptBox")
		return err == nil
	}
	if program == "" {
		err := k.DeleteValue("KeptBox")
		return err == nil || err == registry.ErrNotExist
	}
	return k.SetStringValue("KeptBox", `"`+program+`" --hidden`) == nil
}
