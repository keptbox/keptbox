package db_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// The database and its copies hold keys: nobody else on the machine reads them, also those an earlier version made for everybody.
func TestTheDatabaseIsNotForEverybody(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no such rights")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "db.sqlite")
	for _, before := range []os.FileMode{0, 0o644, 0o666} {
		if before != 0 {
			if err := os.Chmod(path, before); err != nil {
				t.Fatal(err)
			}
		}
		d, err := db.Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Exec(`CREATE TABLE IF NOT EXISTS t (n INTEGER)`); err != nil {
			t.Fatal(err)
		}
		os.Remove(filepath.Join(dir, "copy.sqlite"))
		if err := db.BackupTo(t.Context(), d, filepath.Join(dir, "copy.sqlite")); err != nil {
			t.Fatal(err)
		}
		if err := db.BackupTo(t.Context(), d, filepath.Join(dir, "copy.sqlite")); err == nil {
			t.Error("a copy went over another")
		}
		all, err := filepath.Glob(filepath.Join(dir, "*"))
		if err != nil || len(all) < 2 {
			t.Fatal(all, err)
		}
		for _, p := range all {
			if fi, err := os.Stat(p); err != nil || fi.Mode().Perm()&0o007 != 0 || fi.Mode().Perm()&0o600 != 0o600 {
				t.Errorf("from %o: %s %v %v", before, filepath.Base(p), fi.Mode(), err)
			}
		}
		d.Close()
	}
}

func TestADatabaseThatCannotBeWrittenIsSaid(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("whoever this is writes everywhere")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "db.sqlite")
	d, err := db.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Run(t.Context(), d, migrate.Embedded(), filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	if err := db.CheckWritable(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	d.Close()
	if err := os.Chmod(path, 0o440); err != nil {
		t.Fatal(err)
	}
	if d, err = db.Open(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := db.CheckWritable(t.Context(), d); !errors.Is(err, db.ErrReadOnly) {
		t.Error(err)
	}
}

// The database can be on another disk with only a link to it in the data folder.
func TestTheDatabaseBehindALinkIsNotForEverybodyEither(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no such rights")
	}
	there := filepath.Join(t.TempDir(), "elsewhere.sqlite")
	d, err := db.Open(t.Context(), there)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	if err := os.Chmod(there, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "db.sqlite")
	if err := os.Symlink(there, link); err != nil {
		t.Fatal(err)
	}
	if d, err = db.Open(t.Context(), link); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`CREATE TABLE t (n INTEGER)`); err != nil {
		t.Fatal(err)
	}
	all, err := filepath.Glob(there + "*")
	if err != nil || len(all) == 0 {
		t.Fatal(all, err)
	}
	for _, p := range all {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm()&0o007 != 0 {
			t.Errorf("%s %v %v", filepath.Base(p), fi.Mode(), err)
		}
	}
}
