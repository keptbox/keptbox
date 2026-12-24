package desktop

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
)

// A deletion through the view that could not be kept must not reach the state file through another save
// that ran meanwhile: after a restart the missing name would be sent to the server's trash.
func TestFailedUnlinkStaysOutOfOtherSaves(t *testing.T) {
	e := viewEngine(t)
	for _, p := range []string{"a", "b"} {
		e.base[p] = Entry{NodeID: p, Online: true, Size: 1}
	}
	e.publish(false)
	if err := e.prepare(); err != nil {
		t.Fatal(err)
	}
	v := e.View()
	root := fuse.InHeader{NodeId: 1}
	var entry fuse.EntryOut
	if code := v.Lookup(nil, &root, "a", &entry); code != fuse.OK {
		t.Fatal(code)
	}
	started, resume := make(chan struct{}), make(chan struct{})
	first := true
	e.tempWriter = func(f *os.File) io.Writer {
		if strings.HasPrefix(filepath.Base(f.Name()), ".state-") && first {
			first = false
			close(started)
			<-resume
			return fullDisk{f}
		}
		return f
	}
	unlinked := make(chan fuse.Status, 1)
	go func() { unlinked <- v.Unlink(nil, &root, "a") }()
	<-started
	saved := make(chan error, 1)
	go func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		saved <- e.save("b")
	}()
	time.Sleep(50 * time.Millisecond) // the other save takes its snapshot now, if it can
	close(resume)
	if code := <-unlinked; code == fuse.OK {
		t.Fatal("the unlink was kept though its save failed")
	}
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(e.F.State)
	if err != nil {
		t.Fatal(err)
	}
	var st state
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Online["a"]; !ok {
		t.Fatalf("the failed deletion of a reached the state file: %s", b)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.base["a"].Online {
		t.Error("a was not put back")
	}
}
