package desktop

import (
	"os"
	"strings"
)

// hostname is the name of this computer.
func hostname() string {
	h, _ := os.Hostname()
	return computerName(h)
}

// computerName is host without what macOS adds for the network it is on.
func computerName(host string) string {
	if name := strings.TrimSuffix(host, ".local"); name != "" {
		return name
	}
	return host
}
