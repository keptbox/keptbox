package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The file managers without KDE's Share menu: only of those the computer has, and never over a file of the person's.
func TestTheOtherFileManagers(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("PATH", bin)
	at := func(p string) string { return filepath.Join(home, "data", p) }
	if err := PutShareEntries("/opt/my apps/keptbox-desktop"); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(at("")); len(left) != 0 {
		t.Fatalf("made for none: %v", left)
	}
	for _, name := range []string{"nautilus", "nemo", "thunar"} {
		os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755)
	}
	os.MkdirAll(at("nemo/actions"), 0o755)
	os.WriteFile(at("nemo/actions/app.keptbox.desktop.nemo_action"), []byte("my own"), 0o644)
	if err := PutShareEntries("/opt/my apps/keptbox-desktop"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(at("nemo/actions/app.keptbox.desktop.nemo_action")); string(b) != "my own" {
		t.Errorf("the person's own was written over: %s", b)
	}
	if b, _ := os.ReadFile(at("Thunar/sendto/app.keptbox.desktop.desktop")); !strings.Contains(string(b), "\nExec=\"/opt/my apps/keptbox-desktop\" send %F\n") {
		t.Errorf("Thunar: %s", b)
	}
	os.Remove(at("nemo/actions/app.keptbox.desktop.nemo_action"))
	// Nautilus runs it with the names as they are; the program gets each whole.
	got := filepath.Join(home, "got it")
	program := filepath.Join(home, "it's a program")
	os.WriteFile(program, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+got+"'\n"), 0o755)
	if err := PutShareEntries(program); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(at("nemo/actions/app.keptbox.desktop.nemo_action")); !strings.Contains(string(b), "\nExec=\""+program+"\" send %F\n") || !strings.Contains(string(b), "\nQuote=double\n") {
		t.Errorf("Nemo: %s", b)
	}
	if out, err := exec.Command(at("nautilus/scripts/KeptBox"), "a b.txt", "$x").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if b, _ := os.ReadFile(got); string(b) != "send\na b.txt\n$x\n" {
		t.Errorf("Nautilus: %q", b)
	}
}
