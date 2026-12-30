package drive_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// inFiles is what is in a folder, each file as place=content.
func (e *env) inFiles(id, at string) (out []string) {
	e.t.Helper()
	items, err := e.d.List(e.ctx, e.user.ID, id)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, n := range items {
		if n.IsDir() {
			out = append(out, e.inFiles(n.ID, at+n.Name+"/")...)
		} else {
			out = append(out, at+n.Name+"="+e.read(n.ID))
		}
	}
	slices.Sort(out)
	return out
}

// backFromTrash is what comes back from the trash, likewise.
func (e *env) backFromTrash() (out []string) {
	e.t.Helper()
	items, err := e.d.ListTrash(e.ctx, e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, n := range items {
		name := n.Name
		if n, err = e.d.Restore(e.ctx, e.user.ID, n.ID); err != nil {
			e.t.Fatalf("%s does not come back: %v", name, err)
		}
		if n.IsDir() {
			out = append(out, e.inFiles(n.ID, name+"/")...)
		} else {
			out = append(out, name+"="+e.read(n.ID))
		}
	}
	slices.Sort(out)
	return out
}

func (e *env) expect(what string, got []string, want ...string) {
	e.t.Helper()
	if slices.Sort(want); !slices.Equal(got, want) {
		e.t.Errorf("%s: %q, want %q", what, got, want)
	}
}

// The server stopped after something had made way, and something else had come into its place: neither is lost, and both are where a person finds them.
func TestWhatMadeWayWhenTheServerStoppedIsInTheTrash(t *testing.T) {
	for _, onDisk := range []bool{false, true} {
		for _, olds := range []string{"file", "folder"} {
			for _, news := range []string{"file", "folder"} {
				for _, how := range []string{"copied", "moved", "by hand"} {
					t.Run(fmt.Sprintf("%s, %s over %s, disk %v", how, news, olds, onDisk), func(t *testing.T) {
						e, disk, top := writableDisk(t)
						base := disk
						if !onDisk {
							top, base = e.mkdir(e.root, "Top"), e.disk("Top")
						}
						put := func(kind, name, says string) (drive.Node, func(string) []string) {
							if kind == "file" {
								return e.upload(top, name, says, ""), func(at string) []string { return []string{at + "=" + says} }
							}
							n := e.mkdir(top, name)
							e.upload(n, "in.txt", says, "")
							e.upload(e.mkdir(n, "Sub"), says+".txt", says, "")
							return n, func(at string) []string {
								return []string{at + "/in.txt=" + says, at + "/Sub/" + says + ".txt=" + says}
							}
						}
						was, wasIn := put(olds, "place", "old")
						is, isIn := put(news, "came", "new")
						want := isIn("place")
						over := drive.TrashItem{ID: was.ID, Rev: was.Rev}
						if olds == "folder" {
							n, err := e.d.Get(e.ctx, e.user.ID, was.ID)
							if err != nil {
								t.Fatal(err)
							}
							over.Rev = n.Rev
						}
						switch how {
						case "copied":
							want = append(want, isIn("came")...)
							// All is copied under another name first, and only then takes the place: from that step on nothing is committed.
							dead, trash := false, filepath.Join(e.cfg.StateDir(), "trash", was.ID)
							if onDisk {
								trash = filepath.Join(disk, ".keptbox", "trash", was.ID)
							}
							e.d.SetBeforeCommit(func() error {
								if _, err := os.Lstat(trash); err == nil {
									dead = true
								}
								if dead {
									return errors.New("killed")
								}
								return nil
							})
							_, err := e.d.CopyOver(e.ctx, e.user.ID, is.ID, top.ID, "place", &over, false)
							e.d.SetBeforeCommit(nil)
							if !dead || err == nil {
								t.Fatalf("it did not stop where it should have: %v", err)
							}
						case "moved":
							e.dies(func() error {
								_, err := e.d.MoveOver(e.ctx, e.user.ID, drive.TrashItem{ID: is.ID, Rev: is.Rev}, top.ID, "place", over)
								return err
							})
						case "by hand":
							e.dies(func() error { return e.d.Trash(e.ctx, e.user.ID, was.ID, over.Rev) })
							if err := os.Rename(filepath.Join(base, "came"), filepath.Join(base, "place")); err != nil {
								t.Fatal(err)
							}
						}
						e.housekeeping()
						e.housekeeping()
						got := slices.DeleteFunc(e.inFiles(top.ID, ""), func(s string) bool { return !strings.HasPrefix(s, "place") && !strings.HasPrefix(s, "came") })
						e.expect("in its place", got, want...)
						e.expect("in the trash", e.backFromTrash(), wasIn("place")...)
						if res := e.housekeeping(); res.Changed() {
							t.Errorf("once more: %+v", res)
						}
					})
				}
			}
		}
	}
}

// Into the locked folder likewise: it is in there then, and in no list.
func TestWhatWasBeingLockedIsLockedWhenSomethingIsInItsPlace(t *testing.T) {
	e := setup(t)
	n := e.upload(e.root, "a.jpg", "old", "")
	e.dies(func() error { _, _, err := e.d.LockMany(e.ctx, e.user.ID, []string{n.ID}); return err })
	if err := os.WriteFile(e.disk("a.jpg"), []byte("new"), 0o640); err != nil {
		t.Fatal(err)
	}
	e.housekeeping()
	e.expect("in its place", e.inFiles(e.root.ID, ""), "a.jpg=new")
	if got := e.readLocked(n.ID); got != "old" {
		t.Errorf("in the locked folder: %q", got)
	}
	if vs := e.versionsOf(e.child(e.root.ID, "a.jpg").ID); len(vs) != 0 {
		t.Errorf("seen among the versions: %q", vs)
	}
	if res := e.housekeeping(); res.Changed() {
		t.Errorf("once more: %+v", res)
	}
}

// Replaced on a disk, which has no versions: what it held is in the disk's trash, for a person to see.
func TestAReplaceOnADiskThatNeverEndedKeepsWhatItHeld(t *testing.T) {
	e, _, top := writableDisk(t)
	f := e.upload(top, "a.txt", "one", "")
	e.dies(e.replaceWith(top, "a.txt", "two"))
	e.housekeeping()
	if got := e.read(f.ID); got != "two" {
		t.Errorf("now %q", got)
	}
	if res := e.housekeeping(); res.Changed() {
		t.Errorf("once more: %+v", res)
	}
	e.expect("in the trash", e.backFromTrash(), "a.txt=one")
}

// Moved to the trash before a scan had put back what the stopped server, or a disk that went away, had left elsewhere: it comes back from there with all it held.
func TestWhatIsTrashedBeforeItWasPutBackHoldsWhatItHeld(t *testing.T) {
	for _, onDisk := range []bool{false, true} {
		for _, left := range []string{"replaced", "replaced, and kept as a version too", "trashed"} {
			for _, many := range []bool{false, true} {
				if onDisk && strings.Contains(left, "version") {
					continue // a disk has none
				}
				t.Run(fmt.Sprintf("%s, disk %v, many %v", left, onDisk, many), func(t *testing.T) {
					e, disk, top := writableDisk(t)
					if !onDisk {
						top, disk = e.mkdir(e.root, "Top"), e.disk("Top")
					}
					f := e.upload(top, "a.txt", "one", "")
					if left == "trashed" {
						e.dies(func() error { return e.d.Trash(e.ctx, e.user.ID, f.ID, f.Rev) })
					} else {
						e.dies(e.replaceWith(top, "a.txt", "two"))
						if err := os.Remove(filepath.Join(disk, "a.txt")); err != nil {
							t.Fatal(err)
						}
					}
					if strings.Contains(left, "version") {
						e.upload(top, "b.txt", "one", "")
						e.upload(top, "b.txt", "three", "replace")
					}
					if many {
						if _, refused, err := e.d.TrashMany(e.ctx, e.user.ID, []drive.TrashItem{{ID: f.ID, Rev: f.Rev}}); err != nil || len(refused) > 0 {
							t.Fatal(refused, err)
						}
					} else if err := e.d.Trash(e.ctx, e.user.ID, f.ID, f.Rev); err != nil {
						t.Fatal(err)
					}
					e.housekeeping()
					e.expect("in the trash", e.backFromTrash(), "a.txt=one")
				})
			}
		}
	}
}
