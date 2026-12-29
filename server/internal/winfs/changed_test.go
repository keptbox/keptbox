//go:build windows

package winfs

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWhenSomethingLastChanged(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	write := func(name, content string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// More than one answer of Windows holds, with names of every length.
	names := []string{"ağustos 日本語 😀.txt", strings.Repeat("ü", 120) + ".txt", "a"}
	for i := range 700 {
		names = append(names, fmt.Sprintf("%s%04d.txt", strings.Repeat("x", i%120), i))
	}
	before := time.Now().Add(-5 * time.Second).UnixNano()
	for _, n := range names {
		write(n, "one")
	}
	if err := os.Mkdir(filepath.Join(dir, "a folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	list := func() map[string]int64 {
		t.Helper()
		got, err := ChangeTimes(dir)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := list()
	if got["."] = 0; len(got) != len(names)+3 { // the folder, . and ..
		t.Fatalf("%d of %d are listed", len(got), len(names)+3)
	}
	for _, n := range names {
		if at := got[n]; at < before || at > time.Now().Add(5*time.Second).UnixNano() || at != ChangeTime(filepath.Join(dir, n)) {
			t.Fatalf("%q: %d in the list, %d by itself, now %d", n, at, ChangeTime(filepath.Join(dir, n)), time.Now().UnixNano())
		}
	}

	// Looking at a file and reading it change nothing: a file would be read again for ever.
	time.Sleep(50 * time.Millisecond)
	for range 3 {
		f, err := os.Open(filepath.Join(dir, "a"))
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, f)
		f.Close()
	}
	if now := list(); now["a"] != got["a"] {
		t.Fatal("reading a file changed when it last changed")
	}
	// Another content with the size and the date of the one before.
	write("a", "two")
	if now := list(); now["a"] <= got["a"] || now[names[0]] != got[names[0]] {
		t.Fatalf("written over: %d, then %d", got["a"], now["a"])
	}
}

func TestChangeTimesOfWhatIsNotThere(t *testing.T) {
	dir := t.TempDir()
	if got, err := ChangeTimes(filepath.Join(dir, "no")); err == nil {
		t.Errorf("a folder that is not there: %v", got)
	}
	if at := ChangeTime(filepath.Join(dir, "no")); at != 0 {
		t.Errorf("a file that is not there: %d", at)
	}
	p := filepath.Join(dir, "file")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := ChangeTimes(p); err == nil {
		t.Errorf("a file as a folder: %v", got)
	}
	if got, err := ChangeTimes(t.TempDir()); err != nil || got["file"] != 0 {
		t.Errorf("an empty folder: %v %v", got, err)
	}
	far := dir
	for range 12 {
		far = filepath.Join(far, "a folder with a rather long name")
	}
	if err := os.MkdirAll(far, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(far, "deep.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := ChangeTimes(far); err != nil || got["deep.txt"] == 0 || got["deep.txt"] != ChangeTime(filepath.Join(far, "deep.txt")) {
		t.Errorf("far down: %v %v", got, err)
	}
}

// OneDrive's "Free up space" leaves a file's name here and takes its content away.
func TestAFileWhoseContentIsElsewhereTellsNothing(t *testing.T) {
	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	ticks := at.UnixNano()/100 + 116444736000000000
	for attributes, want := range map[uint32]int64{
		windows.FILE_ATTRIBUTE_ARCHIVE: at.UnixNano(),
		windows.FILE_ATTRIBUTE_NORMAL:  at.UnixNano(),
		windows.FILE_ATTRIBUTE_ARCHIVE | windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS: 0,
		windows.FILE_ATTRIBUTE_ARCHIVE | windows.FILE_ATTRIBUTE_RECALL_ON_OPEN:        0,
		windows.FILE_ATTRIBUTE_ARCHIVE | windows.FILE_ATTRIBUTE_OFFLINE:               0,
	} {
		if got := noted(attributes, ticks); got != want {
			t.Errorf("%x: %d, not %d", attributes, got, want)
		}
	}
	if got := noted(windows.FILE_ATTRIBUTE_ARCHIVE, 0); got != 0 {
		t.Errorf("a disk that notes nothing: %d", got)
	}
}
