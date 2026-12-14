package api

import (
	"strings"
	"testing"
)

// K1753: a remote is shown with its kind, so that "server:" says what it is; names may hold spaces.
func TestParseRemotes(t *testing.T) {
	items, types := parseRemotes("server:      webdav\nmy drive:    drive\nold:\n\n  \n")
	if strings.Join(items, "|") != "server:|my drive:|old:" {
		t.Fatalf("items %q", items)
	}
	if types["server:"] != "webdav" || types["my drive:"] != "drive" || len(types) != 2 {
		t.Fatalf("types %v", types)
	}
}
