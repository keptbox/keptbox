package drive

import (
	"fmt"
	"testing"
)

// An app that begins uploads and gives them up does not fill the memory with their unfinished checksums. One that is being
// sent keeps its own, and one that was let go is hashed from the disk at the end.
func TestUnfinishedChecksumsAreFew(t *testing.T) {
	s := newUploadState()
	s.busy["sent"] = &uploadHolder{}
	s.hasher("sent", 0)
	s.hasher("first", 0)
	for i := range 5000 {
		s.hasher(fmt.Sprint(i), 0)
		if s.hasher("first", 0) == nil { // asked for again and again: never the one longest unused
			t.Fatal("lost while in use")
		}
	}
	if len(s.hashers) > mostHashes {
		t.Fatalf("%d are kept", len(s.hashers))
	}
	if s.hashers["sent"] == nil || s.hashers["first"] == nil || s.hashers["4999"] == nil || s.hashers["10"] != nil {
		t.Fatal("the wrong ones were let go")
	}
	s.busy["10"] = &uploadHolder{}
	if s.hasher("10", 512) != nil {
		t.Fatal("goes on with a checksum that misses the beginning")
	}
}
