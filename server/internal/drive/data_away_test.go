package drive_test

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// leaves takes the data folder away as a NAS that is not reached any more does: what is there is the empty folder it was mounted on. The
// database is another matter: on PostgreSQL it stays, and SQLite's is open already. Back puts it back and says what was written meanwhile.
func (e *env) leaves() (back func() []string) {
	e.t.Helper()
	dir := e.cfg.DataDir
	if err := errors.Join(os.Rename(dir, dir+".away"), os.Mkdir(dir, 0o750)); err != nil {
		e.t.Fatal(err)
	}
	return func() (under []string) {
		e.t.Helper()
		if err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
			if p != dir {
				under = append(under, strings.TrimPrefix(p, dir))
			}
			return err
		}); err != nil {
			e.t.Fatal(err)
		}
		if err := errors.Join(os.RemoveAll(dir), os.Rename(dir+".away", dir)); err != nil {
			e.t.Fatal(err)
		}
		return under
	}
}

// A data folder that goes while something is being done: that ends and says why, nothing is written where the folder was, on the system's own
// disk, and the server goes on knowing that it is away. One folder made there was enough to make it believe that its disk was back.
func TestADataFolderThatGoes(t *testing.T) {
	type at struct {
		e       *env
		f, gone drive.Node
		up      drive.Upload
	}
	for name, do := range map[string]func(a at) error{
		"a file begun": func(a at) error {
			_, err := a.e.d.CreateUpload(a.e.ctx, a.e.user.ID, a.e.root.ID, "begun.txt", 4, "")
			return err
		},
		"a file sent": func(a at) error {
			_, _, err := a.e.d.WriteUpload(a.e.ctx, a.e.user.ID, a.up.ID, 0, strings.NewReader("sent"))
			return err
		},
		"a file of WebDAV": func(a at) error {
			f, err := a.e.d.TempFile()
			if err == nil {
				f.Close()
			}
			return err
		},
		"one whose folder is known": func(a at) error {
			f, err := a.e.d.TempFor(a.e.ctx, a.e.user.ID, a.e.root.ID)
			if err == nil {
				f.Close()
			}
			return err
		},
		"a folder": func(a at) error { _, err := a.e.d.Mkdir(a.e.ctx, a.e.user.ID, a.e.root.ID, "New", false); return err },
		"a copy":   func(a at) error { _, err := a.e.d.Copy(a.e.ctx, a.e.user.ID, a.f.ID, a.e.root.ID); return err },
		"a zip": func(a at) error {
			_, err := a.e.d.Compress(a.e.ctx, a.e.user.ID, a.e.root.ID, "x.zip", []string{a.f.ID}, "")
			return err
		},
		"to the trash":        func(a at) error { return a.e.d.Trash(a.e.ctx, a.e.user.ID, a.f.ID, a.f.Rev) },
		"back from the trash": func(a at) error { _, err := a.e.d.Restore(a.e.ctx, a.e.user.ID, a.gone.ID); return err },
		"an older version": func(a at) error {
			vs, err := a.e.d.Versions(a.e.ctx, a.e.user.ID, a.f.ID)
			if err != nil || len(vs) == 0 {
				return errors.Join(err, errors.New("no version"))
			}
			_, err = a.e.d.RestoreVersion(a.e.ctx, a.e.user.ID, a.f.ID, vs[0].ID, a.f.Rev)
			return err
		},
		"read": func(a at) error {
			f, _, err := a.e.d.Open(a.e.ctx, a.e.user.ID, a.f.ID)
			if err == nil {
				f.Close()
			}
			return err
		},
		"an account": func(a at) error {
			_, err := auth.New(a.e.db).CreateUser(a.e.ctx, auth.NewUser{Username: "bob", Email: "bob@example.com", Password: "correct horse battery"}, false,
				func(tx *sql.Tx, u auth.User) error {
					_, err := a.e.d.CreateRoot(a.e.ctx, tx, u.ID, u.Username)
					return err
				})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			e.upload(e.root, "a.txt", "zero", "")
			a := at{e: e, f: e.upload(e.root, "a.txt", "one", "replace"), gone: e.upload(e.root, "gone.txt", "gone", "")}
			if err := e.d.Trash(e.ctx, e.user.ID, a.gone.ID, a.gone.Rev); err != nil {
				t.Fatal(err)
			}
			var err error
			if a.up, err = e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "sent.txt", 4, ""); err != nil {
				t.Fatal(err)
			}
			back := e.leaves()
			err = do(a)
			known := e.d.StorageProblem()
			if under := back(); len(under) != 0 {
				t.Errorf("made where it had been: %v", under)
			}
			if !errors.Is(err, drive.ErrStorageOffline) && !errors.Is(err, drive.ErrStorageUnavailable) {
				t.Errorf("it says %v", err)
			}
			if !errors.Is(known, drive.ErrStorageOffline) {
				t.Errorf("then the server believes that the folder is there: %v", known)
			}
			if err := e.d.StorageProblem(); err != nil {
				t.Error("back again:", err)
			}
			if err := do(a); err != nil {
				t.Error("with the folder there again:", err)
			}
		})
	}
}

// Some other program, or a part of the server that knows no better, makes the state folder where the data was. That is not the data.
func TestAStateFolderAloneIsNotTheData(t *testing.T) {
	e := setup(t)
	back := e.leaves()
	if err := os.MkdirAll(filepath.Join(e.cfg.StateDir(), "uploads"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := e.d.StorageProblem(); !errors.Is(err, drive.ErrStorageOffline) {
		t.Errorf("it says %v", err)
	}
	back()
	if err := e.d.StorageProblem(); err != nil {
		t.Error("back again:", err)
	}
}

// The folder goes after a change was made on the disk, and before the database says so. The change does not hold, and once the folder is
// there again it is taken back before the next one.
func TestADataFolderThatGoesBeforeTheCommit(t *testing.T) {
	for name, do := range map[string]func(e *env, f, gone, dir drive.Node) error{
		"a folder": func(e *env, _, _, _ drive.Node) error {
			_, err := e.d.Mkdir(e.ctx, e.user.ID, e.root.ID, "New", false)
			return err
		},
		"a name": func(e *env, f, _, _ drive.Node) error {
			to := "b.txt"
			_, err := e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, drive.Change{Name: &to})
			return err
		},
		"a place": func(e *env, f, _, dir drive.Node) error {
			_, err := e.d.Update(e.ctx, e.user.ID, f.ID, f.Rev, drive.Change{ParentID: &dir.ID})
			return err
		},
		"to the trash": func(e *env, f, _, _ drive.Node) error { return e.d.Trash(e.ctx, e.user.ID, f.ID, f.Rev) },
		"back from the trash": func(e *env, _, gone, _ drive.Node) error {
			_, err := e.d.Restore(e.ctx, e.user.ID, gone.ID)
			return err
		},
		"new content": func(e *env, f, _, _ drive.Node) error {
			u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "a.txt", 3, "replace")
			if err == nil {
				_, _, err = e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader("two"))
			}
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			dir := e.mkdir(e.root, "Dir")
			f, gone := e.upload(e.root, "a.txt", "one", ""), e.upload(e.root, "gone.txt", "gone", "")
			if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
				t.Fatal(err)
			}
			var back func() []string
			e.d.SetBeforeCommit(func() error {
				if back == nil {
					back = e.leaves()
				}
				return nil
			})
			err := do(e, f, gone, dir)
			e.d.SetBeforeCommit(nil)
			if back == nil {
				t.Fatal("nothing was committed")
			}
			// Others ask for something while it is away. What waits to be taken back waits on, all of it and in its order.
			for range 2 {
				if _, err := e.d.Mkdir(e.ctx, e.user.ID, e.root.ID, "Meanwhile", false); !errors.Is(err, drive.ErrStorageOffline) && !errors.Is(err, drive.ErrStorageUnavailable) {
					t.Errorf("a folder made meanwhile: %v", err)
				}
			}
			if under := back(); len(under) != 0 {
				t.Errorf("made where it had been: %v", under)
			}
			if !errors.Is(err, drive.ErrStorageOffline) {
				t.Errorf("it says %v", err)
			}
			e.mkdir(e.root, "Next")
			if got, err := os.ReadFile(e.disk("a.txt")); err != nil || string(got) != "one" {
				t.Errorf("a.txt: %q, %v", got, err)
			}
			for _, p := range []string{"New", "b.txt", "Dir/a.txt", "gone.txt"} {
				if _, err := os.Lstat(e.disk(p)); err == nil {
					t.Errorf("%s is on the disk", p)
				}
			}
			if n, err := e.d.Get(e.ctx, e.user.ID, f.ID); err != nil || n.Name != "a.txt" || n.Rev != f.Rev {
				t.Errorf("the list says %+v, %v", n, err)
			}
			if err := do(e, f, gone, dir); err != nil {
				t.Error("with the folder there again:", err)
			}
		})
	}
}
