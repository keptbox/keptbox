package names

import (
	"errors"
	"testing"
)

// The folder of KeptBox's own things has other names on other systems. Windows opens it under its short name as well, and an old Mac disk
// (HFS+) does not see the joiners in a name: a folder of such a name in a shared one would be filled into it.
func TestKeptBoxsOwnFolderUnderItsOtherNames(t *testing.T) {
	for _, name := range []string{".keptbox", ".KeptBox", ".\u212Aeptbox", "KEPTBO~1", "keptbo~2", "KeptBo~14", ".kept\u200cbox", ".\u200dKEPTBOX", ".keptbox\u200e", "\u200f.keptbox"} {
		if got, err := Clean(name); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q is let in as %q", name, got)
		}
	}
	for _, name := range []string{"keptbox", ".keptbox-notes", "keptbo~", "keptbo~x", "keptbo~1.txt", "my keptbo~1", "می\u200cخواهم", "👨\u200d👩\u200d👧"} {
		if _, err := Clean(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}
