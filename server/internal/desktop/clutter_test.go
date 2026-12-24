package desktop_test

import (
	"os"
	"path/filepath"
	"testing"
)

// A folder deleted on the server goes here too, although the system left a file of its own in it, as Finder does in every folder it
// shows. It goes to the trash with it. What a person or an open program may still want keeps the folder here.
func TestAFolderWithTheSystemsOwnFilesGoes(t *testing.T) {
	for name, goes := range map[string]bool{".DS_Store": true, "Thumbs.db": true, "desktop.ini": true, "._a.txt": true,
		"~$letter.docx": false, "half.part": false, "notes.tmp": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.write("stays.txt", "1")
			w.write("Trip/Day 1/a.txt", "2")
			w.sync()
			for _, dir := range []string{"Trip", "Trip/Day 1"} {
				if err := os.WriteFile(filepath.Join(w.local, dir, name), []byte("own"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			n := w.at("Trip")
			if err := w.d.Trash(w.ctx, w.user.ID, n.ID, n.Rev); err != nil {
				t.Fatal(err)
			}
			w.approve()
			w.e.Sync(w.ctx)
			_, err := os.Stat(filepath.Join(w.local, "Trip"))
			if goes != os.IsNotExist(err) {
				t.Fatalf("gone: %v, wanted %v", os.IsNotExist(err), goes)
			}
			left := 0
			filepath.WalkDir(w.local, func(p string, d os.DirEntry, err error) error {
				if err == nil && d.Name() == name {
					left++
				}
				return nil
			})
			if left != 2 {
				t.Fatalf("%d of the 2 are left, in place or in the trash", left)
			}
		})
	}
}
