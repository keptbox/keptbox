package drive_test

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// Somebody deletes a file or moves it away on the disk itself, and before the next look at the disk an app sends it again, or saves over it. What was sent is
// answered with yes, so it has to be there, and what was moved away stays as well.
func TestAFileSentAfterItWentFromTheDiskIsThere(t *testing.T) {
	for name, one := range map[string]struct {
		sent, conflict string
		once, moved    bool
		want           []string
	}{
		"the same, over it":              {sent: "as it was", conflict: "replace", want: []string{"as it was"}},
		"the same, over it, moved":       {sent: "as it was", conflict: "replace", moved: true, want: []string{"as it was", "as it was"}},
		"the same, once":                 {sent: "as it was", once: true, want: []string{"as it was"}},
		"something else, over it":        {sent: "another", conflict: "replace", want: []string{"another"}},
		"something else, over it, moved": {sent: "another", conflict: "replace", moved: true, want: []string{"another", "as it was"}},
		"something else, beside it":      {sent: "another", want: []string{"another"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			dir := e.mkdir(e.root, "Docs")
			e.upload(dir, "a.txt", "as it was", "")
			var err error
			if one.moved {
				err = os.Rename(e.disk("Docs", "a.txt"), e.disk("elsewhere.txt"))
			} else {
				err = os.Remove(e.disk("Docs", "a.txt"))
			}
			if err != nil {
				t.Fatal(err)
			}
			u, err := e.d.CreateUpload(e.ctx, e.user.ID, dir.ID, "a.txt", int64(len(one.sent)), one.conflict)
			if err != nil {
				t.Fatal(err)
			}
			if one.once {
				if u, err = e.d.SetUploadOnce(e.ctx, u); err != nil {
					t.Fatal(err)
				}
			}
			_, n, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(one.sent))
			if err != nil || n == nil {
				t.Fatalf("not taken: %v %v", n, err)
			}
			for _, when := range []string{"at once", "after a look at the disk"} {
				if got := e.read(n.ID); got != one.sent {
					t.Errorf("%s: %q", when, got)
				}
				e.scan()
			}
			var all []string
			for _, folder := range []string{e.root.ID, dir.ID} {
				items, err := e.d.List(e.ctx, e.user.ID, folder)
				if err != nil {
					t.Fatal(err)
				}
				for _, it := range items {
					if !it.IsDir() {
						all = append(all, e.read(it.ID))
					}
				}
			}
			if slices.Sort(all); !slices.Equal(all, one.want) {
				t.Errorf("there is %q, want %q", all, one.want)
			}
		})
	}
}
