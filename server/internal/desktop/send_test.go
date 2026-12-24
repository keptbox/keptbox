package desktop_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// What the person sends from the system's Share menu (ADR 0098), against the real server.

func put(t *testing.T, name, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return name
}

func gather(t *testing.T, paths ...string) *desktop.Sending {
	t.Helper()
	s, err := desktop.Gather(context.Background(), paths)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSendingFilesAndFolders(t *testing.T) {
	w, dir := newWorld(t), t.TempDir()
	one := put(t, filepath.Join(dir, "one.txt"), "one")
	put(t, filepath.Join(dir, "Trip", "a.jpg"), "aa")
	put(t, filepath.Join(dir, "Trip", "Day 1", "b.jpg"), "bbb")
	put(t, filepath.Join(dir, "Trip", ".DS_Store"), "clutter")
	os.MkdirAll(filepath.Join(dir, "Trip", "Empty"), 0o755)
	outside := put(t, filepath.Join(t.TempDir(), "secret.txt"), "not chosen")
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(dir, "Trip", "link")); err != nil {
			t.Fatal(err)
		}
	}
	s := gather(t, one, filepath.Join(dir, "Trip"))
	if s.Files != 3 || s.Bytes != 8 {
		t.Fatalf("%d files, %d bytes", s.Files, s.Bytes)
	}
	if runtime.GOOS != "windows" && s.Left != 1 {
		t.Errorf("%d left out", s.Left)
	}
	var last desktop.SendProgress
	if failed := w.r.Send(w.ctx, w.synced.ID, s, func(p desktop.SendProgress) { last = p }); failed != nil {
		t.Fatalf("%+v", failed.Why)
	}
	want := map[string]string{"one.txt": "one", "Trip/": "", "Trip/a.jpg": "aa", "Trip/Day 1/": "", "Trip/Day 1/b.jpg": "bbb", "Trip/Empty/": ""}
	got := w.there()
	for p, content := range want {
		if strings.HasSuffix(p, "/") {
			continue
		}
		if got[p] != content {
			t.Errorf("%s is %q", p, got[p])
		}
	}
	if _, there := child(w, child2(w, "Trip"), "Empty"); !there {
		t.Error("the empty folder did not go")
	}
	for p := range got {
		if strings.Contains(p, "link") || strings.Contains(p, "DS_Store") {
			t.Errorf("%s went", p)
		}
	}
	if last.Done != 3 || last.Sent != 8 {
		t.Errorf("said last: %+v", last)
	}
}

func child2(w *world, name string) string { n, _ := child(w, w.synced.ID, name); return n.ID }

func TestSendingNeverReplacesWhatIsThere(t *testing.T) {
	w, dir := newWorld(t), t.TempDir()
	w.upload(w.synced, "report.txt", "the server's")
	mine := put(t, filepath.Join(dir, "report.txt"), "mine")
	other := put(t, filepath.Join(dir, "x", "report.txt"), "another of that name")
	if failed := w.r.Send(w.ctx, w.synced.ID, gather(t, mine, other), nil); failed != nil {
		t.Fatalf("%+v", failed.Why)
	}
	all := map[string]bool{}
	for _, content := range w.there() {
		all[content] = true
	}
	if got := w.there(); got["report.txt"] != "the server's" || !all["mine"] || !all["another of that name"] {
		t.Fatalf("%v", got)
	}
}

func TestSendingAgainWhatDidNotGo(t *testing.T) {
	w, dir := newWorld(t), t.TempDir()
	good, gone := put(t, filepath.Join(dir, "good.txt"), "good"), put(t, filepath.Join(dir, "gone.txt"), "gone")
	s := gather(t, good, gone)
	os.Remove(gone)
	failed := w.r.Send(w.ctx, w.synced.ID, s, nil)
	if failed == nil || failed.Files != 1 || len(failed.Why) != 1 || failed.Why[0].Path != gone || !errors.Is(failed.Why[0].Err, os.ErrNotExist) {
		t.Fatalf("%+v", failed)
	}
	if got := w.there(); !reflect.DeepEqual(got, map[string]string{"good.txt": "good"}) {
		t.Fatalf("%v", got)
	}
	put(t, gone, "gone")
	if again := w.r.Send(w.ctx, w.synced.ID, failed, nil); again != nil {
		t.Fatalf("%+v", again.Why)
	}
	if got := w.there(); !reflect.DeepEqual(got, map[string]string{"good.txt": "good", "gone.txt": "gone"}) {
		t.Fatalf("%v", got)
	}
}

func TestSendingStopped(t *testing.T) {
	w, dir := newWorld(t), t.TempDir()
	s := gather(t, put(t, filepath.Join(dir, "a.txt"), "a"), put(t, filepath.Join(dir, "b.txt"), "b"))
	ctx, stop := context.WithCancel(w.ctx)
	stop()
	failed := w.r.Send(ctx, w.synced.ID, s, nil)
	if failed == nil || failed.Files != 2 {
		t.Fatalf("%+v", failed)
	}
	if got := w.there(); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestSendingAFolderWhereAFileOfThatNameIs(t *testing.T) {
	w, dir := newWorld(t), t.TempDir()
	w.upload(w.synced, "Trip", "a file called Trip")
	put(t, filepath.Join(dir, "Trip", "a.jpg"), "aa")
	failed := w.r.Send(w.ctx, w.synced.ID, gather(t, filepath.Join(dir, "Trip")), nil)
	if failed == nil || failed.Files != 1 || len(failed.Why) != 1 { // said once, not for each file
		t.Fatalf("%+v", failed)
	}
	if got := w.there(); !reflect.DeepEqual(got, map[string]string{"Trip": "a file called Trip"}) {
		t.Fatalf("%v", got)
	}
}

func TestNothingToSend(t *testing.T) {
	if _, err := desktop.Gather(context.Background(), []string{filepath.Join(t.TempDir(), "no such file")}); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

// The files a second KeptBox, started by the menu, leaves for the one that runs.
func TestHandingIn(t *testing.T) {
	c, err := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.HandedIn(); got != nil {
		t.Fatalf("%v", got)
	}
	dir := filepath.Dir(c.SettingsFile())
	a, b := put(t, filepath.Join(dir, "a b\n.txt"), "a"), put(t, filepath.Join(dir, "b.txt"), "b")
	if err := desktop.HandIn(c.SettingsFile(), []string{a}); err != nil {
		t.Fatal(err)
	}
	if err := desktop.HandIn(c.SettingsFile(), []string{b}); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "send", "broken.json"), "{")
	got := c.HandedIn()
	if len(got) != 2 || (got[0] != a && got[1] != a) || (got[0] != b && got[1] != b) {
		t.Fatalf("%q", got)
	}
	if got := c.HandedIn(); got != nil {
		t.Fatalf("again: %q", got)
	}
	// What was left long ago is not suddenly asked about when the program starts.
	if err := desktop.HandIn(c.SettingsFile(), []string{a}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	left, _ := filepath.Glob(filepath.Join(dir, "send", "*"))
	for _, p := range left {
		os.Chtimes(p, old, old)
	}
	if got := c.HandedIn(); got != nil {
		t.Fatalf("old: %q", got)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "send", "*")); len(left) != 0 {
		t.Errorf("left lying: %v", left)
	}
}
