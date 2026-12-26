package dav

import (
	"io/fs"
	"os"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// The webdav package goes on with a list when something in it went meanwhile, but only when the error is of this
// kind. With another it stopped, and wrote its error behind the end of the XML.
func TestWhatIsGoneIsToldAsAPathError(t *testing.T) {
	err := osErr(drive.ErrNotFound)
	if _, ok := err.(*fs.PathError); !ok || !os.IsNotExist(err) {
		t.Errorf("%T %v", err, err)
	}
}
