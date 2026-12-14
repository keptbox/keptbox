//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets this test program stand in for an installed `kept` that an update replaces while it runs.
func TestMain(m *testing.M) {
	if next := os.Getenv("KEPT_TEST_REPLACE_WITH"); next != "" {
		exe, err := os.Executable()
		if err == nil {
			err = os.Link(exe, exe+".previous") // as the installer keeps it
		}
		if err == nil {
			err = os.Rename(next, exe)
		}
		if err == nil {
			os.Unsetenv("KEPT_TEST_REPLACE_WITH")
			err = startAgain()
		}
		os.Stderr.WriteString("did not start again: " + err.Error())
		os.Exit(3)
	}
	os.Exit(m.Run())
}

// "Update now" replaces the file under the running server and starts again. Linux then names that file
// "kept (deleted)": the new build has to be found all the same, and not the one kept for going back.
func TestAServerReplacedByAnUpdateStartsAsTheNewOne(t *testing.T) {
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	exe, next := filepath.Join(dir, "kept"), filepath.Join(dir, "next")
	for path, what := range map[string][]byte{exe: program, next: []byte("#!/bin/sh\necho the new build\n")} {
		if err := os.WriteFile(path, what, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "KEPT_TEST_REPLACE_WITH="+next)
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "the new build" {
		t.Fatalf("%v: %s", err, out)
	}
}
