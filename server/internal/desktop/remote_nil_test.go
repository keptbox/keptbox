package desktop

import "testing"

// Signed out while a window asks: that is an answer, not the end of the program.
func TestAskingWhenNobodyIsSignedIn(t *testing.T) {
	r := (&Client{}).Remote()
	if _, err := r.Root(t.Context()); err == nil {
		t.Error("the top")
	}
	if _, err := r.Disks(t.Context()); err == nil {
		t.Error("the disks")
	}
	if _, err := r.Children(t.Context(), "x"); err == nil {
		t.Error("a folder")
	}
	if _, err := r.Mkdir(t.Context(), "x", "y"); err == nil {
		t.Error("a new folder")
	}
}
