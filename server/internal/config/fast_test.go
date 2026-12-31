package config

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func taken(t *testing.T, dir string) Config {
	t.Helper()
	c := Config{DataDir: t.TempDir()}
	if err := errors.Join(c.EnsureDirs(), c.BeginFast(dir), c.SwitchFast(dir)); err != nil {
		t.Fatal(err)
	}
	return c
}

// The power goes just after the database is in use there, and before the word that it is being taken there is gone: the folder is not an
// unfinished one, which would be cleared.
func TestTheFolderInUseIsNeverAnUnfinishedOne(t *testing.T) {
	dir := t.TempDir()
	c := taken(t, dir)
	note, err := os.ReadFile(filepath.Join(c.StateDir(), fastNote))
	if err == nil {
		err = os.WriteFile(filepath.Join(c.StateDir(), fastComing), note, 0o640)
	}
	if err != nil {
		t.Fatal(err)
	}
	if !HasData(dir) { // by which whoever attaches the disk it is on leaves it alone, an older KeptBox too
		t.Fatal("the folder says nothing of what is in it")
	}
	if c.Unfinished(dir) || c.Former(dir) || Vacant(dir) {
		t.Fatal("the folder in use would be taken for one to fill")
	}
	if err := c.SwitchFast(""); err != nil {
		t.Fatal(err)
	}
	if !c.Former(dir) {
		t.Fatal("it is not known any more")
	}
	// What cannot be read is no reason to take it for one that is free.
	if err := os.WriteFile(filepath.Join(c.StateDir(), fastNote), []byte("?"), 0o640); err != nil {
		t.Fatal(err)
	}
	if c.Former(dir) {
		t.Fatal("which one is in use is not known")
	}
	if _, err := c.WithFast(""); err == nil {
		t.Fatal("a note that cannot be read was passed over")
	}
}

// Somebody copied the folder to a new SSD by hand and named that one: it is used once the old one is away.
func TestTheFolderThatIsNamedComesFirst(t *testing.T) {
	old, next := t.TempDir(), t.TempDir()
	c := taken(t, old)
	if err := os.CopyFS(next, os.DirFS(old)); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(old, link); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ want, dir string }{{"", old}, {t.TempDir(), old}, {FastOff, old}, {link, link}} {
		if got, err := c.WithFast(x.want); err != nil || got.FastDir != x.dir {
			t.Errorf("%q: %q %v", x.want, got.FastDir, err)
		}
	}
	// With both there, one may be a week older than the other: that is not for KeptBox to guess.
	if got, err := c.WithFast(next); !errors.Is(err, ErrTwoFolders) || got.FastDir != "" {
		t.Fatalf("%q %v", got.FastDir, err)
	}
	if err := os.Rename(old, old+".away"); err != nil {
		t.Fatal(err)
	}
	if got, err := c.WithFast(next); err != nil || got.FastDir != next {
		t.Fatalf("%q %v", got.FastDir, err)
	}
}

// Another server's database is never opened for this one's, whether its folder is named or lies where this one's was.
func TestAnotherServersFastFolderIsNotThisOnes(t *testing.T) {
	old, theirs := t.TempDir(), t.TempDir()
	c := taken(t, old)
	taken(t, theirs)
	if got, err := c.WithFast(theirs); err != nil || got.FastDir != old {
		t.Fatalf("%q %v", got.FastDir, err)
	}
	if err := errors.Join(os.Rename(old, old+".away"), os.Rename(theirs, old)); err != nil {
		t.Fatal(err)
	}
	if got, err := c.WithFast(""); !errors.Is(err, ErrDiskMissing) || got.FastDir != "" {
		t.Fatalf("%q %v", got.FastDir, err)
	}
}

// A copy of the data folder, made by hand for a trial or for safety, has the note with it. A server on the copy would work on the live database.
func TestACopyOfTheDataFolderLeavesTheDatabaseAlone(t *testing.T) {
	fast := t.TempDir()
	c := taken(t, fast)
	copied := Config{DataDir: filepath.Join(t.TempDir(), "copy")}
	if err := os.CopyFS(copied.DataDir, os.DirFS(c.DataDir)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"", fast, FastOff} {
		if got, err := copied.WithFast(want); !errors.Is(err, ErrTwoFolders) || got.FastDir != "" {
			t.Fatalf("%q: %q %v", want, got.FastDir, err)
		}
	}
	if _, err := c.WithFast(""); err != nil {
		t.Fatal(err)
	}
	// With a copy of the fast folder as well, named, it is a server of its own beside the other one.
	both := filepath.Join(t.TempDir(), "both")
	if err := os.CopyFS(both, os.DirFS(fast)); err != nil {
		t.Fatal(err)
	}
	if got, err := copied.WithFast(both); err != nil || got.FastDir != both {
		t.Fatalf("%q %v", got.FastDir, err)
	}
	// It is the one to go on with: whoever says so by taking the note out of the other one, or by moving with KeptBox.
	for _, how := range []func() error{
		func() error { return LeaveMoved(c.DataDir, copied.DataDir) },
		func() error { return errors.Join(Unmoved(c.DataDir), os.Remove(filepath.Join(c.StateDir(), fastNote))) },
	} {
		if err := how(); err != nil {
			t.Fatal(err)
		}
		if got, err := copied.WithFast(""); err != nil || got.FastDir != fast {
			t.Fatalf("%q %v", got.FastDir, err)
		}
	}
	got, _ := copied.WithFast("")
	if err := got.NoteFast(); err != nil {
		t.Fatal(err)
	}
	if _, owner, err := readNote(got.FastMark()); err != nil || owner != copied.DataDir {
		t.Fatalf("the mark still names %q: %v", owner, err)
	}
}

func TestTheFastFolderSetting(t *testing.T) {
	here, _ := os.Getwd()
	for in, want := range map[string]string{"": "", " ": "", "off": FastOff, "no": FastOff, "0": FastOff, "/ssd/x/": "/ssd/x", " /ssd ": "/ssd", "ssd": filepath.Join(here, "ssd")} {
		if got, err := fastSetting(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if _, err := fastSetting("/ssd\n/x"); err == nil {
		t.Error("a name of two lines")
	}
}

// The hidden folder with the database is no place for a disk or for backups.
func TestNothingElseGoesIntoTheFolderWithTheDatabase(t *testing.T) {
	dir := t.TempDir()
	c, link := taken(t, dir), filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(dir, stateName), link); err != nil {
		t.Fatal(err)
	}
	load := func(args ...string) error {
		_, err := Load(append([]string{"--data-dir", c.DataDir}, args...), func(string) string { return "" }, io.Discard)
		return err
	}
	state := filepath.Join(dir, stateName)
	for _, bad := range []string{state, filepath.Join(state, "old"), link} {
		if err := load("--disks", "alice:X="+bad); err == nil || !strings.Contains(err.Error(), "database is there") {
			t.Errorf("a disk at %s: %v", bad, err)
		}
		if err := load("--backup-targets", "x="+bad); err == nil || !strings.Contains(err.Error(), "database is there") {
			t.Errorf("backups at %s: %v", bad, err)
		}
	}
	for _, bad := range []string{state, filepath.Join(state, "data")} {
		if _, err := Load([]string{"--data-dir", bad, "--fast-dir", dir}, func(string) string { return "" }, io.Discard); err == nil {
			t.Errorf("the data folder at %s", bad)
		}
	}
	other := t.TempDir() // not there yet: the first start with the setting
	if err := load("--fast-dir", other, "--backup-targets", "x="+filepath.Join(other, stateName)); err == nil {
		t.Error("backups where the database will be")
	}
	// Beside it there is room for both, and a place at rclone is none on this machine.
	if err := load("--disks", "alice:X="+dir, "--backup-targets", "x="+filepath.Join(dir, "backups")+";y=rclone:"+state); err != nil {
		t.Error(err)
	}
}
