package desktop_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestStartingWithTheComputer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Run key is the system's")
	}
	desktop.AutostartDir = t.TempDir()
	defer func() { desktop.AutostartDir = "" }()
	if desktop.StartsWithTheComputer() {
		t.Fatal("on before it was set")
	}
	if err := desktop.SetStartWithTheComputer(true, "/opt/Kept Box/keptbox-desktop"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(desktop.AutostartDir)
	if len(entries) != 1 || !desktop.StartsWithTheComputer() {
		t.Fatalf("%v", entries)
	}
	b, _ := os.ReadFile(filepath.Join(desktop.AutostartDir, entries[0].Name()))
	if !strings.Contains(string(b), "--hidden") || !strings.Contains(string(b), "Kept Box") {
		t.Fatalf("%s", b)
	}
	if runtime.GOOS == "linux" && !strings.Contains(string(b), `Exec="/opt/Kept Box/keptbox-desktop" --hidden`) {
		t.Fatalf("the path with a space is not quoted: %s", b)
	}
	if err := desktop.SetStartWithTheComputer(false, ""); err != nil || desktop.StartsWithTheComputer() {
		t.Fatalf("still on: %v", err)
	}
}

// The computer starts the KeptBox opened last, when it starts one at all, and an entry changed by hand stays.
func TestTheComputerStartsTheOneOpenedLast(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Run key is the system's")
	}
	desktop.AutostartDir = t.TempDir()
	defer func() { desktop.AutostartDir = "" }()
	if err := desktop.KeepStartOn("/new"); err != nil || desktop.StartsWithTheComputer() {
		t.Fatal("turned on by itself: ", err)
	}
	const program = "/usr/lib/keptbox-desktop/keptbox-desktop"
	if err := desktop.SetStartWithTheComputer(true, program); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(desktop.AutostartDir)
	entry := filepath.Join(desktop.AutostartDir, entries[0].Name())
	want, _ := os.ReadFile(entry)
	if err := desktop.SetStartWithTheComputer(true, "/old place/keptbox-desktop"); err != nil {
		t.Fatal(err)
	}
	if err := desktop.KeepStartOn(program); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(entry); string(b) != string(want) {
		t.Fatalf("%s", b)
	}
	for _, own := range []string{string(want) + "Hidden=true\n", strings.Replace(string(want), "--hidden", "--hidden --mine", 1), ""} {
		os.WriteFile(entry, []byte(own), 0o644)
		if err := desktop.KeepStartOn("/other"); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(entry); string(b) != own {
			t.Fatalf("changed by hand, and now:\n%s", b)
		}
	}
}
