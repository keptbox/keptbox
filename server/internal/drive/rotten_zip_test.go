package drive_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// rotten gives what a disk with one bad place gives: the beginning, and then an error.
type rotten struct {
	good io.Reader
	err  error
}

func (r rotten) Read(b []byte) (int, error) {
	n, err := r.good.Read(b)
	if err == io.EOF {
		err = r.err
	}
	return n, err
}

// People download everything they have when a disk begins to die. One file with a bad place in it ended that download, each time at the same file.
func TestOneRottenFileDoesNotEndTheDownloadOfAllTheOthers(t *testing.T) {
	e := setup(t)
	bad := strings.Repeat("rotten in the middle ", 5000)
	e.upload(e.root, "a.txt", "one", "")
	e.upload(e.root, "b.jpg", bad, "")
	e.upload(e.root, "c.txt", "three", "")
	broken := errors.New("input/output error")
	e.d.SetZipReads(func(name string, r io.Reader) io.Reader {
		if strings.HasSuffix(name, "b.jpg") {
			return rotten{io.LimitReader(r, 50_000), broken}
		}
		return r
	})
	entries, err := e.d.ZipEntries(e.ctx, e.user.ID, []string{e.root.ID})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := e.d.SendZip(e.ctx, entries, &buf); err != nil {
		t.Fatal(err)
	}
	got := zipNames(t, buf.Bytes())
	if got["a.txt"] != "one" || got["c.txt"] != "three" {
		t.Fatalf("the others are not there: %d files", len(got))
	}
	if got["b.jpg"] != bad[:50_000] {
		t.Fatalf("%d bytes of the rotten file", len(got["b.jpg"]))
	}
	if list := got["_files that could not be read.txt"]; !strings.Contains(list, "b.jpg (only the first 50000 of 105000 bytes)") {
		t.Fatalf("the list says %q", list)
	}
	// A zip that is made on the server is another matter: people delete the originals after it.
	if n, err := e.d.Compress(e.ctx, e.user.ID, e.root.ID, "all", []string{entryOf(e, "b.jpg").ID}, ""); !errors.Is(err, broken) {
		t.Fatalf("a zip was made of it: %v, %v", n.Name, err)
	}
	// And whoever asked for it is gone: that is not the file's fault.
	if err := e.d.SendZip(e.ctx, entries, failing{}); !errors.Is(err, errGone) {
		t.Fatal(err)
	}
}

var errGone = errors.New("nobody is there")

type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, errGone }

func entryOf(e *env, name string) drive.Node {
	e.t.Helper()
	list, err := e.d.List(e.ctx, e.user.ID, e.root.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, n := range list {
		if n.Name == name {
			return n
		}
	}
	e.t.Fatal("no " + name)
	return drive.Node{}
}
