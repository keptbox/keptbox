package desktop

import (
	"os"
	"path/filepath"
	"strings"
)

func battery() (has, on bool) { return batteryIn("/sys/class/power_supply") }

// batteryIn reads the kernel's list of what the computer takes its power from. The batteries of a mouse or a headset are in it
// too, with a scope of their own.
func batteryIn(dir string) (has, on bool) {
	all, _ := os.ReadDir(dir)
	plugged := false
	for _, d := range all {
		read := func(name string) string {
			b, _ := os.ReadFile(filepath.Join(dir, d.Name(), name))
			return strings.TrimSpace(string(b))
		}
		if read("scope") == "Device" {
			continue
		}
		switch read("type") {
		case "Mains", "USB", "Wireless":
			if o := read("online"); o != "" && o != "0" {
				plugged = true
			}
		case "Battery":
			has = true
			on = on || read("status") == "Discharging"
		}
	}
	return has, on && !plugged
}
