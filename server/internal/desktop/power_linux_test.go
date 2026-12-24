package desktop_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestWhetherItRunsOnItsBattery(t *testing.T) {
	type is map[string]string
	mouse := is{"type": "Battery", "scope": "Device", "status": "Discharging"}
	for name, c := range map[string]struct {
		has       map[string]is
		can, want bool
	}{
		"nothing listed":       {nil, false, false},
		"a desktop's mouse":    {map[string]is{"hidpp_battery_0": mouse}, false, false},
		"unplugged":            {map[string]is{"AC": {"type": "Mains", "online": "0"}, "BAT0": {"type": "Battery", "status": "Discharging"}}, true, true},
		"two batteries, one":   {map[string]is{"BAT0": {"type": "Battery", "status": "Not charging"}, "BAT1": {"type": "Battery", "status": "Discharging"}}, true, true},
		"plugged in":           {map[string]is{"AC": {"type": "Mains", "online": "1"}, "BAT0": {"type": "Battery", "status": "Charging"}}, true, false},
		"plugged in, too weak": {map[string]is{"BAT0": {"type": "Battery", "status": "Discharging"}, "ucsi": {"type": "USB", "online": "1"}}, true, false},
		"full":                 {map[string]is{"BAT0": {"type": "Battery", "status": "Full"}}, true, false},
	} {
		dir := t.TempDir()
		for d, files := range c.has {
			os.Mkdir(filepath.Join(dir, d), 0o755)
			for f, text := range files {
				os.WriteFile(filepath.Join(dir, d, f), []byte(text+"\n"), 0o644)
			}
		}
		if has, on := desktop.BatteryIn(dir); has != c.can || on != c.want {
			t.Errorf("%s: %v %v", name, has, on)
		}
	}
}
