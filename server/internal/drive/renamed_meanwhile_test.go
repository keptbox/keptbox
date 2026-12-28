package drive_test

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) renamed(n drive.Node, name string) drive.Node {
	e.t.Helper()
	n, err := e.d.Update(e.ctx, e.user.ID, n.ID, n.Rev, drive.Change{Name: &name})
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

// Pulling the plug hundreds of times showed it: a folder gets its new name on the disk a moment before the list has it, and whoever opened
// a file of it in that moment was told that there is no such file.
func TestAFileOpensWhileItsFolderGetsAnotherName(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	file := e.upload(docs, "a.txt", "what it holds", "")
	onDisk, goOn := make(chan struct{}), make(chan struct{})
	var once sync.Once
	e.d.SetBeforeCommit(func() error {
		once.Do(func() { close(onDisk); <-goOn })
		return nil
	})
	done := make(chan struct{})
	go func() { defer close(done); e.renamed(docs, "Papers") }()
	<-onDisk
	time.AfterFunc(50*time.Millisecond, func() { close(goOn) })
	f, _, err := e.d.Open(e.ctx, e.user.ID, file.ID)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if b, _ := io.ReadAll(f); string(b) != "what it holds" {
		t.Fatalf("%q", b)
	}
}

// writing runs f as soon as the first bytes of a zip are written.
type writing struct {
	bytes.Buffer
	f func()
}

func (w *writing) Write(b []byte) (int, error) {
	if w.f != nil {
		f := w.f
		w.f = nil
		f()
	}
	return w.Buffer.Write(b)
}

// A zip of everything takes hours. It went by the names of the start: with a folder renamed meanwhile the rest was missing, and with
// another folder under the old name, a private one, that one's files went into the zip of a shared folder.
func TestAZipHoldsWhatWasChosenWhateverGetsItsNameMeanwhile(t *testing.T) {
	e := setup(t)
	shared, private, last := e.mkdir(e.root, "Shared"), e.mkdir(e.root, "Private"), e.mkdir(e.root, "Last")
	in := e.mkdir(shared, "In")
	e.upload(e.mkdir(shared, "A"), "first.jpg", strings.Repeat("enough for the first bytes to be written", 500), "")
	e.upload(shared, "1.txt", "shared one", "")
	e.upload(in, "2.txt", "shared two", "")
	out := e.upload(shared, "3.txt", "taken out", "")
	gone := e.upload(shared, "4.txt", "deleted", "")
	e.upload(private, "1.txt", "PRIVATE", "")
	e.upload(e.mkdir(private, "In"), "2.txt", "PRIVATE", "")
	e.upload(private, "3.txt", "PRIVATE", "")
	entries, err := e.d.ZipEntries(e.ctx, e.user.ID, []string{shared.ID})
	if err != nil {
		t.Fatal(err)
	}
	w := &writing{f: func() {
		if _, err := e.d.Update(e.ctx, e.user.ID, out.ID, out.Rev, drive.Change{ParentID: &last.ID}); err != nil {
			t.Fatal(err)
		}
		e.trash(gone)
		e.renamed(shared, "Old")
		e.renamed(private, "Shared")
	}}
	if err := e.d.WriteZip(e.ctx, entries, w, ""); err != nil {
		t.Fatal(err)
	}
	if w.f != nil || len(entries) < 3 {
		t.Fatal("nothing happened meanwhile")
	}
	got := zipNames(t, w.Bytes())
	for name, content := range got {
		if strings.Contains(content, "PRIVATE") {
			t.Fatalf("%s holds what is in the private folder", name)
		}
	}
	if got["Shared/1.txt"] != "shared one" || got["Shared/In/2.txt"] != "shared two" {
		t.Fatalf("%v", got)
	}
	if _, ok := got["Shared/3.txt"]; ok {
		t.Fatal("a file that was taken out of the folder meanwhile is in the zip")
	}
	if _, ok := got["Shared/4.txt"]; ok {
		t.Fatal("a file that was deleted meanwhile is in the zip")
	}
}

// What is chosen from a shared folder and taken out of it while the zip is on its way is not followed to where it is now.
func TestAZipDoesNotFollowWhatIsTakenAway(t *testing.T) {
	e := setup(t)
	shared, private := e.mkdir(e.root, "Shared"), e.mkdir(e.root, "Private")
	in := e.mkdir(e.mkdir(shared, "Between"), "In")
	e.upload(in, "0.jpg", strings.Repeat("enough for the first bytes to be written", 500), "")
	e.upload(in, "1.txt", "second", "")
	entries, err := e.d.ZipEntries(e.ctx, e.user.ID, []string{in.ID})
	if err != nil {
		t.Fatal(err)
	}
	w := &writing{f: func() {
		between, err := e.d.List(e.ctx, e.user.ID, shared.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.d.Update(e.ctx, e.user.ID, between[0].ID, between[0].Rev, drive.Change{ParentID: &private.ID}); err != nil {
			t.Fatal(err)
		}
	}}
	if err := e.d.WriteZip(e.ctx, entries, w, ""); err != nil {
		t.Fatal(err)
	}
	if w.f != nil || len(entries) < 3 {
		t.Fatal("nothing happened meanwhile")
	}
	got := zipNames(t, w.Bytes())
	if got["In/1.txt"] != "" || !strings.Contains(got["_files that could not be read.txt"], "In/1.txt") {
		t.Fatalf("%v", got)
	}
}
