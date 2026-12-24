//go:build windows

package onwindows

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// The signs on files (ADR 0091): KeptBoxMarks.dll, loaded and asked as the Explorer does it (desktop/windows/marks/try.cpp), and the
// program that answers. KEPT_TRY_MARKS is the folder both were made in.
func TestTheExplorersSigns(t *testing.T) {
	made := os.Getenv("KEPT_TRY_MARKS")
	if made == "" {
		t.Skip("KEPT_TRY_MARKS is not set")
	}
	w := begin(t)
	c, err := desktop.Open(filepath.Join(t.TempDir(), "KeptBox", "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	c.Interval = time.Hour
	if err := c.SignIn(t.Context(), os.Getenv("KEPT_TRY_SERVER"), "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	w.write("Belgeler/ağaç.txt", "kept")
	if err := c.Choose(w.local, w.folder, "try"); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "elsewhere.txt")
	os.WriteFile(outside, []byte("x"), 0o600)
	beside := w.local + "2" // begins as the kept folder does, and is not in it
	paths := []string{w.abs("Belgeler/ağaç.txt"), filepath.Join(strings.ToUpper(w.local), "Belgeler"), outside, beside, w.abs("yeni.txt")}
	signs := func() string {
		t.Helper()
		out, err := exec.Command(filepath.Join(made, "try.exe"), append([]string{filepath.Join(made, "KeptBoxMarks.dll")}, paths...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if strings.Contains(string(out), "slow") {
			t.Errorf("the Explorer was kept waiting:\n%s", out)
		}
		return strings.Join(strings.Fields(strings.ReplaceAll(string(out), " soon", "")), " ")
	}
	until := func(what, want string) {
		t.Helper()
		got := ""
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			if got = signs(); got == want {
				return
			}
		}
		t.Fatalf("%s: %s, not %s", what, got, want)
	}
	const none = "none none none none none"
	until("no program runs", none)

	ctx, stop := context.WithCancel(t.Context())
	l, err := desktop.Listen(filepath.Join(t.TempDir(), "running"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ran, served := make(chan struct{}), make(chan struct{})
	go func() { c.Run(ctx); close(ran) }()
	go func() { c.Serve(ctx, l); close(served) }()
	for end := time.Now().Add(30 * time.Second); c.Mark(paths[0]) != desktop.MarkKept; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never kept")
		}
	}
	until("nobody asked for signs", none)
	if c.ExplorerAsks() {
		t.Fatal("asked, though no folder was named")
	}
	c.SetInFileManager(true)
	until("turned on", "kept kept none none none")
	if !c.ExplorerAsks() {
		t.Fatal("it does not know that it was asked")
	}
	c.Pause(true)
	w.write("yeni.txt", "waits")
	until("a new file while it is paused", "kept kept none none going")
	c.Pause(false)
	until("sent", "kept kept none none kept")
	c.SetInFileManager(false)
	until("turned off", none)
	c.SetInFileManager(true)
	until("on again", "kept kept none none kept")
	stop()
	<-ran
	<-served
	until("the program ended", none)
}
