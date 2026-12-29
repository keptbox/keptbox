//go:build linux || darwin

package desktop_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A file in the place of another, as big and with the same date. Only when it last changed tells them apart (ADR 0120); on Windows the
// same is tried in onwindows.

// swap writes a file with the date of the one before.
func (w *world) swap(rel, content string) {
	w.t.Helper()
	p := filepath.Join(w.local, rel)
	was, err := os.Stat(p)
	if err != nil {
		w.t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond) // a disk notes the time in steps
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
	if err := os.Chtimes(p, was.ModTime(), was.ModTime()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) dated(rel, content string) {
	w.t.Helper()
	w.write(rel, content)
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(w.local, rel), old, old); err != nil {
		w.t.Fatal(err)
	}
}

func TestAFileOfTheSameSizeAndDateIsNoticed(t *testing.T) {
	for _, up := range ways {
		w := newWorld(t)
		w.way(up)
		w.dated("a.txt", "one")
		w.sync()
		w.swap("a.txt", "two")
		w.sync()
		if got := w.there()["a.txt"]; got != "two" {
			t.Errorf("up=%v: %q on the server", up, got)
		}
	}
}

// The state of a version that did not write down when a file last changed.
func TestFromBeforeTheLastChangeWasKept(t *testing.T) {
	for _, up := range ways {
		w := newWorld(t)
		w.way(up)
		for _, name := range []string{"stays.txt", "swapped before.txt", "swapped after.txt"} {
			w.dated(name, "one")
		}
		w.sync()
		part := "base"
		if up {
			part = "sent"
		}
		read := func() (map[string]any, map[string]any) {
			b, err := os.ReadFile(w.e.F.State)
			if err != nil {
				t.Fatal(err)
			}
			var all map[string]any
			numbers := json.NewDecoder(bytes.NewReader(b))
			numbers.UseNumber() // the times are longer than a float holds
			if err := numbers.Decode(&all); err != nil {
				t.Fatal(err)
			}
			return all, all[part].(map[string]any)
		}
		all, files := read()
		reading := map[string]any{}
		for name, one := range files {
			e := one.(map[string]any)
			if e["ctime"] == nil {
				t.Fatalf("up=%v: %s has none to begin with", up, name)
			}
			delete(e, "ctime")
			if name == "swapped before.txt" {
				e["read"] = time.Now().Add(-3 * time.Hour).UnixNano()
			} else {
				reading[name] = e["read"]
			}
		}
		b, _ := json.Marshal(all)
		if err := os.WriteFile(w.e.F.State, b, 0o600); err != nil {
			t.Fatal(err)
		}
		w.swap("swapped before.txt", "two")
		w.way(up) // started again, from that state
		w.sync()
		if got := w.there()["swapped before.txt"]; got != "two" {
			t.Errorf("up=%v: swapped before: %q on the server", up, got)
		}
		_, files = read()
		for name, was := range reading {
			if e := files[name].(map[string]any); e["ctime"] == nil || e["read"] != was {
				t.Errorf("up=%v: %s: kept %v, read at %v and then at %v", up, name, e["ctime"], was, e["read"])
			}
		}
		// With nothing else to do, from then on.
		w.swap("swapped after.txt", "two")
		w.sync()
		if got := w.there(); got["swapped after.txt"] != "two" || got["stays.txt"] != "one" {
			t.Errorf("up=%v: %v", up, got)
		}
	}
}
