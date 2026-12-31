package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/pgrun"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// The tests may run in a container themselves (tools/managed-postgres.sh), where their folders are its own.
func init() { ofContainer = func(string) bool { return false } }

// wanting is the configuration of a start with KEPT_FAST_DIR=fast.
func wanting(t *testing.T, data, fast string) config.Config {
	t.Helper()
	t.Setenv("KEPT_FAST_DIR", fast)
	cfg, err := located(data)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// settled is a start that takes the database where it is wanted.
func settled(t *testing.T, data, fast string) config.Config {
	t.Helper()
	cfg, err := settleFast(t.Context(), wanting(t, data, fast), quiet)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// holds reads what the test wrote into the database, and writes a new number: the old copy never has that one.
func holds(t *testing.T, cfg config.Config, want, next int) {
	t.Helper()
	d, err := db.OpenThere(t.Context(), cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.QueryRow(`SELECT n FROM t`).Scan(&n); err != nil || n != want {
		t.Fatalf("the database at %s has %d, not %d: %v", cfg.DBPath(), n, want, err)
	}
	if _, err := d.Exec(`UPDATE t SET n = ?`, next); err != nil {
		t.Fatal(err)
	}
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
}

func TestTheDatabaseGoesToTheFastFolderAndComesBack(t *testing.T) {
	data, ssd := server(t), t.TempDir()
	write(t, filepath.Join(ssd, "somebody's.txt"), "x") // the disk may have other things on it
	write(t, filepath.Join(data, ".kept", "thumbs", "a-1-256.jpg"), "small")
	write(t, filepath.Join(data, ".kept", "reserve"), "x")
	write(t, filepath.Join(data, ".kept", "trash", "t"), "deleted")

	cfg := settled(t, data, ssd)
	if cfg.FastDir != ssd || cfg.DBPath() != filepath.Join(ssd, ".kept", "db.sqlite") {
		t.Fatalf("%+v", cfg)
	}
	holds(t, cfg, 7, 8)
	if there(filepath.Join(data, ".kept", "db.sqlite")) || there(filepath.Join(data, ".kept", "reserve")) {
		t.Fatal("the old database is still in its place, or the room for it")
	}
	old, _ := filepath.Glob(filepath.Join(data, ".kept", "backups", "db-before-move-*.sqlite"))
	if len(old) != 1 {
		t.Fatalf("the old one is not among the copies: %q", old)
	}
	for _, p := range []string{filepath.Join(data, "files", "alice", "a.txt"), filepath.Join(data, ".kept", "trash", "t"), filepath.Join(ssd, "somebody's.txt")} {
		if !there(p) {
			t.Fatal(p, "is gone")
		}
	}
	if !slices.Equal(cfg.PicturesFrom(), []string{filepath.Join(data, ".kept", "thumbs")}) {
		t.Fatalf("%q", cfg.PicturesFrom())
	}

	// The next starts, and commands that have not the setting, find it there.
	for _, fast := range []string{ssd, ""} {
		if cfg = settled(t, data, fast); cfg.FastDir != ssd {
			t.Fatalf("with %q: %+v", fast, cfg)
		}
	}
	holds(t, cfg, 8, 9)
	if !config.HasData(data) || !config.HasData(ssd) || !config.IsFast(ssd) || config.IsFast(data) {
		t.Fatal("the folders are not known for what they are")
	}

	cfg = settled(t, data, "off")
	if cfg.FastDir != "" || cfg.DBPath() != filepath.Join(data, ".kept", "db.sqlite") {
		t.Fatalf("%+v", cfg)
	}
	holds(t, cfg, 9, 10)
	if there(filepath.Join(ssd, ".kept", "db.sqlite")) || !config.IsFast(ssd) {
		t.Fatal("the one that is not used any more is where the one in use was, or nothing says any more what the folder is")
	}
	cfg = settled(t, data, "off")
	holds(t, cfg, 10, 11)

	// And to the same folder again: as after a look at an older version, which needs the database in the data folder.
	saysThere := func(want string) {
		t.Helper()
		if text, err := os.ReadFile(filepath.Join(ssd, "KeptBox.txt")); err != nil || !strings.Contains(string(text), want) {
			t.Fatalf("%q %v", text, err)
		}
	}
	saysThere("not here any more")
	prev := preview.New(cfg.ThumbsDir(), 1, quiet)
	prev.From(cfg.PicturesFrom())
	bringPictures(t.Context(), cfg, prev, quiet)
	saysThere("can be deleted")
	if cfg = settled(t, data, ssd); cfg.FastDir != ssd {
		t.Fatalf("%+v", cfg)
	}
	holds(t, cfg, 11, 12)
	saysThere("Please do not delete it")
	if old, _ := filepath.Glob(filepath.Join(ssd, ".kept", "old", "db-*.sqlite")); len(old) != 1 {
		t.Fatalf("the database from before that was in it: %q", old)
	}
	// Not that of another data folder, though it was in the same place.
	if _, err := settleFast(t.Context(), wanting(t, server(t), ssd), quiet); err == nil || !strings.Contains(err.Error(), "another data folder") {
		t.Fatalf("%v", err)
	}
}

func TestSomebodysOwnFileInTheFastFolderStays(t *testing.T) {
	data, ssd := server(t), t.TempDir()
	write(t, filepath.Join(ssd, "KeptBox.txt"), "my notes about it")
	settled(t, data, ssd)
	settled(t, data, "off")
	if text, err := os.ReadFile(filepath.Join(ssd, "KeptBox.txt")); err != nil || string(text) != "my notes about it" {
		t.Fatalf("%q %v", text, err)
	}
}

func TestTheFastFolderChangesItsDiskOrItsPath(t *testing.T) {
	data, first, second := server(t), t.TempDir(), t.TempDir()
	holds(t, settled(t, data, first), 7, 8)
	cfg := settled(t, data, second)
	if cfg.FastDir != second {
		t.Fatalf("%+v", cfg)
	}
	holds(t, cfg, 8, 9)
	// A container sees the same folder under another path.
	moved := filepath.Join(t.TempDir(), "ssd")
	if err := os.Rename(second, moved); err != nil {
		t.Fatal(err)
	}
	if cfg = settled(t, data, moved); cfg.FastDir != moved {
		t.Fatalf("%+v", cfg)
	}
	holds(t, cfg, 9, 10)
	if cfg = settled(t, data, ""); cfg.FastDir != moved {
		t.Fatalf("the new path was not written down: %+v", cfg)
	}
}

// With the power cut at any step, the next start has the database, and never an older one.
func TestCutOffAtAnyStepTheDatabaseIsThere(t *testing.T) {
	cut := errors.New("the power went")
	defer func(was func(string) error) { cutHere = was }(cutHere)
	for _, step := range []string{"begun", "on its way", "placing", "copied", "noted", "switched"} {
		for _, way := range []string{"there", "back", "again there"} {
			t.Run(step+" "+way, func(t *testing.T) {
				data, ssd := server(t), t.TempDir()
				want := ssd
				if way != "there" {
					settled(t, data, ssd)
				}
				if way == "back" {
					want = "off"
				}
				if way == "again there" {
					settled(t, data, "off")
				}
				cutHere = func(at string) error {
					if at == step {
						return cut
					}
					return nil
				}
				if _, err := settleFast(t.Context(), wanting(t, data, want), quiet); !errors.Is(err, cut) {
					t.Fatalf("%v", err)
				}
				cutHere = func(string) error { return nil }
				// The settings may be other ones by then.
				cfg := settled(t, data, "")
				holds(t, cfg, 7, 8)
				cfg = settled(t, data, want)
				if (cfg.FastDir == ssd) != (way != "back") {
					t.Fatalf("%+v", cfg)
				}
				holds(t, cfg, 8, 9)
				holds(t, settled(t, data, ""), 9, 10)
			})
		}
	}
}

// Most servers have one disk, or all of KeptBox on a big one, and never hear of this setting. Nothing of theirs is touched: no file is made, moved or
// written to. The same with "off" where nothing was ever taken elsewhere.
func TestWithoutTheSettingNothingIsTouched(t *testing.T) {
	data := server(t)
	write(t, filepath.Join(data, ".kept", "thumbs", "a-1-256.jpg"), "a picture")
	write(t, filepath.Join(data, ".kept", "reserve"), "room")
	all := func() (out []string) {
		err := filepath.WalkDir(data, func(p string, e os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			fi, err := e.Info()
			if err != nil {
				return err
			}
			text := ""
			if fi.Mode().IsRegular() {
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				text = fmt.Sprintf("%x", sha256.Sum256(b))
			}
			out = append(out, fmt.Sprint(p, " ", fi.Mode(), " ", fi.ModTime().UnixNano(), " ", text))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	was := all()
	for _, setting := range []string{"", "off"} {
		cfg, err := settleFast(t.Context(), wanting(t, data, setting), quiet)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.FastDir != "" || cfg.FastState() != cfg.StateDir() || cfg.DBPath() != filepath.Join(data, ".kept", "db.sqlite") {
			t.Errorf("KEPT_FAST_DIR=%q: %+v", setting, cfg)
		}
		if is := all(); !slices.Equal(is, was) {
			t.Errorf("KEPT_FAST_DIR=%q\nwas %s\nis  %s", setting, strings.Join(was, "\n    "), strings.Join(is, "\n    "))
		}
	}
}

func TestAFolderThatCannotHaveTheDatabaseIsRefused(t *testing.T) {
	other, full, linked := server(t), t.TempDir(), filepath.Join(t.TempDir(), "link")
	inUse := t.TempDir()
	settled(t, server(t), inUse)
	data := server(t)
	if err := os.Symlink(filepath.Join(data, "files"), linked); err != nil {
		t.Fatal(err)
	}
	locked := t.TempDir()
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func(was func(string) bool) { ofContainer = was }(ofContainer)
	refused := func(name, fast, why string) {
		t.Helper()
		cfg, err := settleFast(t.Context(), wanting(t, data, fast), quiet)
		if err == nil || !strings.Contains(err.Error(), why) || !strings.Contains(err.Error(), "Nothing was changed") {
			t.Fatalf("%s: %v", name, err)
		}
		if cfg.FastDir != "" {
			t.Fatalf("%s: %+v", name, cfg)
		}
	}
	refused("the data folder", data, "in the data folder")
	refused("where a disk should be", "/mnt/keptbox-no-disk-here", "where disks get mounted")
	refused("in it", filepath.Join(data, "fast"), "in the data folder")
	refused("a link into it", linked, "in the data folder")
	refused("another server's data", other, "a KeptBox's database in it already")
	refused("another server's fast folder", inUse, "a KeptBox's database in it already")
	if os.Getuid() != 0 {
		refused("not writable", locked, "may not write")
	}
	was := spaceFor
	spaceFor = func(string) (int64, int64, bool) { return 100 << 20, 1 << 40, true }
	refused("no room", full, "MB free")
	spaceFor = was
	if there(filepath.Join(full, ".kept")) {
		t.Fatal("something was made in it")
	}
	holds(t, settled(t, data, ""), 7, 8)
	holds(t, config.Config{DataDir: other}, 7, 8)
}

// A stick with FAT on it, or a share, would lose the database.
func TestADiskThatIsNoneForADatabaseIsRefused(t *testing.T) {
	defer func(was func(string) disks.Report) { checkDisk = was }(checkDisk)
	checkDisk = func(string) disks.Report { return disks.Report{Type: "vfat", Problems: []string{"no file over 4 GB"}} }
	data, stick := server(t), t.TempDir()
	if _, err := settleFast(t.Context(), wanting(t, data, stick), quiet); err == nil || !strings.Contains(err.Error(), "no file over 4 GB (vfat)") {
		t.Fatalf("%v", err)
	}
	if there(filepath.Join(stick, ".kept")) {
		t.Fatal("something was written there")
	}
	holds(t, settled(t, data, ""), 7, 8)
}

// What arrives on the other disk is not what was sent: the database stays where it is, and the try after that one goes through.
func TestACopyThatIsNotTheSameIsNotUsed(t *testing.T) {
	defer func(was func(string) error) { cutHere = was }(cutHere)
	data, ssd := server(t), t.TempDir()
	cutHere = func(at string) error {
		if at != "on its way" {
			return nil
		}
		f, err := os.OpenFile(filepath.Join(ssd, ".kept", fastCopy, "db.sqlite"), os.O_RDWR, 0)
		if err != nil {
			return err
		}
		_, err = f.WriteAt([]byte{0xff}, 5000)
		return errors.Join(err, f.Close())
	}
	if _, err := settleFast(t.Context(), wanting(t, data, ssd), quiet); err == nil || !strings.Contains(err.Error(), "Nothing was changed") {
		t.Fatalf("%v", err)
	}
	if there(filepath.Join(ssd, ".kept", "db.sqlite")) {
		t.Fatal("the copy took the place all the same")
	}
	cutHere = func(string) error { return nil }
	holds(t, settled(t, data, ssd), 7, 8)
}

// A database that lies where the one in use should be, but is not that one: an older KeptBox made it, or it could not be put aside before. It
// is kept beside the copies, whichever way the one in use goes next, and never taken for it.
func TestADatabaseThatIsNotTheOneInUseIsPutAside(t *testing.T) {
	const strange = "some other database"
	kept := func(dir string) (n int) {
		all, _ := filepath.Glob(filepath.Join(dir, "db-left-*.sqlite"))
		for _, path := range all {
			if text, _ := os.ReadFile(path); string(text) == strange {
				n++
			}
		}
		return n
	}
	for _, want := range []string{"", "off"} {
		data, ssd := server(t), t.TempDir()
		cfg := settled(t, data, ssd)
		write(t, filepath.Join(data, ".kept", "db.sqlite"), strange)
		holds(t, settled(t, data, want), 7, 8)
		if n := kept(cfg.BackupDir()); n != 1 {
			t.Errorf("KEPT_FAST_DIR=%q: %d of them are among the copies", want, n)
		}
	}
	// In a folder the database was in before, with the power cut while it is taken there again.
	defer func(was func(string) error) { cutHere = was }(cutHere)
	data, ssd := server(t), t.TempDir()
	settled(t, data, ssd)
	settled(t, data, "off")
	write(t, filepath.Join(ssd, ".kept", "db.sqlite"), strange)
	cut := errors.New("the power went")
	cutHere = func(at string) error { return cut }
	if _, err := settleFast(t.Context(), wanting(t, data, ssd), quiet); !errors.Is(err, cut) {
		t.Fatal(err)
	}
	cutHere = func(string) error { return nil }
	holds(t, settled(t, data, ssd), 7, 8)
	if n := kept(filepath.Join(ssd, ".kept", "old")); n != 1 {
		t.Fatalf("%d of them are kept in the fast folder", n)
	}
}

func TestADatabaseThatIsHeldOrGoneIsNotTaken(t *testing.T) {
	refused := func(data, why string) {
		t.Helper()
		if _, err := settleFast(t.Context(), wanting(t, data, t.TempDir()), quiet); err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("%v", err)
		}
	}
	data := server(t)
	path := config.Config{DataDir: data}.DBPath()
	d, err := db.OpenThere(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	reads, err := d.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := reads.QueryRow(`SELECT n FROM t`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE t SET n = 8`); err != nil {
		t.Fatal(err)
	}
	refused(data, "database is locked") // SQLite says so itself
	reads.Rollback()
	d.Close()
	holds(t, settled(t, data, ""), 8, 9)

	// The data folder was used with a database, and there is none.
	write(t, filepath.Join(data, ".kept", "database-id"), "01ABC\n")
	if err := os.Rename(path, path+".away"); err != nil {
		t.Fatal(err)
	}
	refused(data, "the database of this data folder is not in")
}

// The note that says where the database is got lost, or somebody took the database away: no empty one is made in its place, which would be there from
// then on.
func TestADataFolderWithoutItsDatabaseIsLeftAsItIs(t *testing.T) {
	data := server(t)
	write(t, filepath.Join(data, ".kept", "database-id"), "01ABC\n")
	settled(t, data, t.TempDir())
	if err := os.Remove(filepath.Join(data, ".kept", "fast")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KEPT_FAST_DIR", "")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	err := serveUntil(ctx, []string{"--data-dir", data, "--listen", "127.0.0.1:0", "--update-url", "off"}, io.Discard)
	if !errors.Is(err, ErrOtherDatabase) || !strings.Contains(err.Error(), "daily copies are in") || there(filepath.Join(data, ".kept", "db.sqlite")) {
		t.Fatalf("%v", err)
	}
	// Whoever wants to begin anew over it says so, and a folder that never had one begins by itself.
	cfg := config.Config{DataDir: data, NewData: true}
	if err := databaseThere(cfg); err != nil {
		t.Error(err)
	}
	cfg.NewData = false
	if err := databaseThere(cfg); !errors.Is(err, ErrOtherDatabase) {
		t.Error(err)
	}
	if err := os.Remove(filepath.Join(data, ".kept", "database-id")); err != nil {
		t.Fatal(err)
	}
	if err := databaseThere(cfg); err != nil {
		t.Error(err)
	}
}

func TestALinkIsNotTakenForTheDatabase(t *testing.T) {
	data, ssd := server(t), t.TempDir()
	file, by := filepath.Join(data, ".kept", "db.sqlite"), filepath.Join(t.TempDir(), "own.sqlite")
	if err := errors.Join(os.Rename(file, by), os.Symlink(by, file)); err != nil {
		t.Fatal(err)
	}
	if _, err := settleFast(t.Context(), wanting(t, data, ssd), quiet); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Fatalf("%v", err)
	}
	holds(t, settled(t, data, ""), 7, 8)
}

// The disk with the database is not there: the server says so, and does not start as a new one.
func TestWithoutItsFastFolderNothingIsBegunAnew(t *testing.T) {
	data, ssd := server(t), filepath.Join(t.TempDir(), "ssd")
	settled(t, data, ssd)
	away := ssd + ".away"
	if err := os.Rename(ssd, away); err != nil {
		t.Fatal(err)
	}
	for _, fast := range []string{ssd, "", "off", t.TempDir()} {
		for _, empty := range []bool{false, true} { // Docker makes an empty folder for one that is not there
			if empty {
				os.MkdirAll(ssd, 0o750)
			}
			args := []string{"--data-dir", data, "--listen", "127.0.0.1:0", "--update-url", "off", "--fast-dir", fast}
			if err := serveUntil(t.Context(), args, io.Discard); !errors.Is(err, config.ErrDiskMissing) {
				t.Fatalf("%q, empty %v: %v", fast, empty, err)
			}
			os.Remove(ssd)
		}
	}
	if there(filepath.Join(data, ".kept", "db.sqlite")) {
		t.Fatal("a new database was made")
	}
	if err := os.Rename(away, ssd); err != nil {
		t.Fatal(err)
	}
	holds(t, settled(t, data, ""), 7, 8)
}

// The fast disk goes after the server saw it, and before it has opened the database there.
func TestAFastDiskThatGoesWhileTheServerStarts(t *testing.T) {
	for _, left := range []string{"", ".kept"} {
		data, ssd := server(t), filepath.Join(t.TempDir(), "ssd")
		settled(t, data, ssd)
		write(t, filepath.Join(ssd, ".kept", "running"), "")
		pulled := &goes{at: "had stopped without closing", take: func() { // just before it opens the database
			if err := errors.Join(os.Rename(ssd, ssd+".away"), os.MkdirAll(filepath.Join(ssd, left), 0o750)); err != nil {
				t.Error(err)
			}
		}}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		err := serveUntil(ctx, []string{"--data-dir", data, "--fast-dir", ssd, "--listen", "127.0.0.1:0", "--update-url", "off"}, pulled)
		cancel()
		if !there(ssd+".away") || !errors.Is(err, config.ErrDiskMissing) {
			t.Errorf("%q: %v", left, err)
		}
		if there(filepath.Join(ssd, ".kept", "db.sqlite")) || there(filepath.Join(data, ".kept", "db.sqlite")) {
			t.Errorf("%q: a new database was begun", left)
		}
	}
}

// The other way round: the disk with the files is not there.
func TestAFastFolderIsNotTakenForTheData(t *testing.T) {
	data, ssd := server(t), t.TempDir()
	settled(t, data, ssd)
	if err := serveUntil(t.Context(), []string{"--data-dir", t.TempDir(), "--fast-dir", ssd, "--listen", "127.0.0.1:0", "--update-url", "off"}, io.Discard); !errors.Is(err, config.ErrDiskMissing) {
		t.Fatalf("an empty data folder with somebody's database: %v", err)
	}
	if err := serveUntil(t.Context(), []string{"--data-dir", ssd, "--listen", "127.0.0.1:0", "--update-url", "off"}, io.Discard); err == nil || !strings.Contains(err.Error(), "KEPT_FAST_DIR") {
		t.Fatalf("the fast folder as the data folder: %v", err)
	}
}

func TestTheDataMoveWithoutTheirFastFolder(t *testing.T) {
	data, ssd, big := server(t), t.TempDir(), filepath.Join(t.TempDir(), "big")
	holds(t, settled(t, data, ssd), 7, 8)
	for _, into := range []string{filepath.Join(ssd, ".kept"), filepath.Join(ssd, ".kept", "x")} {
		if _, err := move("--data-dir", data, into); err == nil {
			t.Fatalf("the data went into %s", into)
		}
	}
	if out, err := move("--data-dir", data, big); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	cfg := settled(t, data, "")
	if cfg.DataDir != big || cfg.FastDir != ssd {
		t.Fatalf("%+v", cfg)
	}
	holds(t, cfg, 8, 9)
}

// The data went to a big disk, and their old place, on the fast one, is where the database goes: what is left there is not the old copy any more.
func TestTheOldCopyIsRemovedWithoutTheDatabase(t *testing.T) {
	data, big := server(t), filepath.Join(t.TempDir(), "big")
	if out, err := move("--data-dir", data, big); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := settleFast(t.Context(), wanting(t, data, data), quiet); err == nil {
		t.Fatal("the old copy was taken for a place that is free")
	}
	t.Setenv("KEPT_FAST_DIR", "")
	if out, err := move("--data-dir", data, "--remove-old"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	cfg := settled(t, data, data)
	if cfg.DataDir != big || cfg.FastDir != data {
		t.Fatalf("%+v", cfg)
	}
	holds(t, cfg, 7, 8)
	if out, err := move("--data-dir", data, "--remove-old"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	holds(t, settled(t, data, ""), 8, 9)
}

// A data folder that was copied as it is names the same fast folder. Two servers on one database would take each other's files for deleted.
func TestTwoDataFoldersDoNotShareOneFastFolder(t *testing.T) {
	data, ssd := server(t), t.TempDir()
	cfg := settled(t, data, ssd)
	twin := filepath.Join(t.TempDir(), "twin")
	if err := os.CopyFS(twin, os.DirFS(data)); err != nil {
		t.Fatal(err)
	}
	release, err := lockAll(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	other := cfg
	other.DataDir = twin
	if _, err := lockAll(other); !errors.Is(err, db.ErrLocked) {
		t.Fatalf("%v", err)
	}
}

// In a container a folder that nothing is mounted at is thrown away with it.
func TestAFolderOfTheContainerItselfIsRefused(t *testing.T) {
	defer func(was func(string) bool, in func() bool) { ofContainer, inContainer = was, in }(ofContainer, inContainer)
	ofContainer, inContainer = func(string) bool { return true }, func() bool { return true }
	data, ssd := server(t), t.TempDir()
	if _, err := settleFast(context.Background(), wanting(t, data, ssd), quiet); err == nil || !strings.Contains(err.Error(), "inside the container") {
		t.Fatalf("%v", err)
	}
	holds(t, settled(t, data, ""), 7, 8)
}

// The disk with the database is lost. The files and the daily copies are on the other one, and what the documentation says to do goes.
func TestAfterTheFastDiskIsLost(t *testing.T) {
	data, ssd, next := server(t), t.TempDir(), t.TempDir()
	cfg := settled(t, data, ssd)
	copied := filepath.Join(cfg.BackupDir(), "daily-20260101.sqlite")
	if err := errors.Join(copyPlain(cfg.DBPath(), copied), os.RemoveAll(ssd)); err != nil {
		t.Fatal(err)
	}
	if _, err := located(data); !errors.Is(err, config.ErrDiskMissing) || !strings.Contains(err.Error(), cfg.BackupDir()) {
		t.Fatalf("%v", err)
	}
	state := config.Config{DataDir: data}.StateDir()
	if err := errors.Join(os.Remove(filepath.Join(state, "fast")), copyPlain(copied, filepath.Join(state, "db.sqlite"))); err != nil {
		t.Fatal(err)
	}
	holds(t, settled(t, data, next), 7, 8)
	if !there(copied) {
		t.Fatal("the copy is gone")
	}
}

// Whole servers: a data folder of an older version, brought up to date and its database taken to the fast folder at the same start, found there
// at the next one without the setting, and brought back. Everything a person had is there each time.
func TestAnOlderServerGoesToTheFastFolderAndComesBack(t *testing.T) {
	all, _ := filepath.Glob("testdata/upgrade/schema-*.tar.gz")
	if len(all) == 0 {
		t.Fatal("no data folders to upgrade")
	}
	for _, fixture := range []string{all[0], all[len(all)-1]} {
		t.Run(filepath.Base(fixture), func(t *testing.T) {
			data, ssd := t.TempDir(), t.TempDir()
			unpack(t, fixture, data)
			var m upgradeManifest
			raw, err := os.ReadFile(filepath.Join(data, "manifest.json"))
			if err == nil {
				err = json.Unmarshal(raw, &m)
			}
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range []string{ssd, "", config.FastOff} {
				t.Setenv("KEPT_FAST_DIR", want)
				stop, base := startServer(t, data)
				c := signIn(t, base, m.User, m.Password)
				checkEverything(t, c, m)
				if i == 0 {
					checkOnce(t, c, m)
				}
				stop()
				cfg, err := config.Config{DataDir: data}.WithFast("")
				if err != nil {
					t.Fatal(err)
				}
				at, other := ssd, data
				if want == config.FastOff {
					at, other = data, ssd
				}
				if cfg.DBPath() != filepath.Join(at, ".kept", "db.sqlite") || there(filepath.Join(other, ".kept", "db.sqlite")) {
					t.Fatalf("KEPT_FAST_DIR=%q: the database is at %s", want, cfg.DBPath())
				}
				checkSchema(t, cfg)
				if backups, _ := os.ReadDir(config.Config{DataDir: data}.BackupDir()); len(backups) == 0 {
					t.Error("no copy of the database in the data folder")
				}
			}
		})
	}
}

// A server that is new, with the setting from its first start.
func TestANewServerBeginsInTheFastFolder(t *testing.T) {
	data, ssd := filepath.Join(t.TempDir(), "data"), t.TempDir()
	t.Setenv("KEPT_FAST_DIR", ssd)
	stop, base := startServer(t, data)
	c := &client{t: t, base: base}
	req := c.request("POST", "/setup", strings.NewReader(`{"username":"ada","email":"ada@example.com","password":"correct horse battery"}`))
	req.Header.Set("Content-Type", "application/json")
	c.do(req, http.StatusCreated).Body.Close()
	stop()
	if there(filepath.Join(data, ".kept", "db.sqlite")) || !there(filepath.Join(ssd, ".kept", "db.sqlite")) {
		t.Fatal("the database is not where it was wanted")
	}
	t.Setenv("KEPT_FAST_DIR", "")
	_, base = startServer(t, data)
	c = signIn(t, base, "ada", "correct horse battery")
	root := c.json("GET", "/me", nil)["root_id"].(string)
	req = c.request("POST", "/nodes/"+root+"/children", strings.NewReader(`{"name":"Folder","kind":"dir"}`))
	req.Header.Set("Content-Type", "application/json")
	c.do(req, http.StatusCreated).Body.Close()
	if !there(filepath.Join(data, "files", "ada", "Folder")) {
		t.Fatal("the files are not in the data folder")
	}
}

// KeptBox's own PostgreSQL goes to the fast folder with its cluster, one that was left running by a server that was killed too, and comes back
// with every row; the move from SQLite puts it there at once. It needs PostgreSQL's programs (tools/managed-postgres.sh).
func TestKeptBoxsOwnPostgreSQLGoesToTheFastFolder(t *testing.T) {
	if _, err := pgrun.Find(0); err != nil {
		t.Skip("no PostgreSQL here:", err)
	}
	ctx := t.Context()
	plain, ssd := sqliteServer(t), t.TempDir()
	first, err := openDatabase(ctx, plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := bindFolder(ctx, plain, first); err != nil {
		t.Fatal(err)
	}
	first.Close()
	if err := config.RequestDatabaseMove(plain, config.Managed); err != nil {
		t.Fatal(err)
	}
	onPG, pg := movePending(ctx, plain, nil, quiet)
	if pg == nil || !onPG.DatabaseManaged {
		t.Fatalf("not on KeptBox's PostgreSQL: %+v", lastMove(t, plain))
	}
	// It is killed, and its PostgreSQL goes on running: the next start stops it before the files are copied.
	fast := settled(t, plain.DataDir, ssd)
	pg.Stop()
	if !fast.DatabaseManaged || fast.Database != pgrun.Address(filepath.Join(ssd, ".kept")) || there(pgrun.Cluster(plain.StateDir())) {
		t.Fatalf("the cluster is not in the fast folder: %+v", fast)
	}
	reads := func(cfg config.Config) {
		t.Helper()
		up, err := managedUp(ctx, cfg, false)
		if err != nil {
			t.Fatal(err)
		}
		defer up()
		if n := users(t, cfg); n != 1 {
			t.Fatalf("%d users", n)
		}
	}
	reads(fast)
	if aside, _ := filepath.Glob(filepath.Join(plain.BackupDir(), "postgres-before-move-*", "PG_VERSION")); len(aside) != 1 {
		t.Fatalf("the cluster from before: %v", aside)
	}

	// Onto SQLite and into PostgreSQL again, both in the fast folder.
	if pg, err = pgrun.Start(ctx, fast.FastState(), quiet); err != nil {
		t.Fatal(err)
	}
	config.RequestDatabaseMove(fast, config.ToSQLite)
	lite, still := movePending(ctx, fast, pg, quiet)
	still.Stop()
	if lite.DatabaseManaged || users(t, lite) != 1 || !there(filepath.Join(ssd, ".kept", "db.sqlite")) {
		t.Fatalf("not on SQLite: %+v", lastMove(t, plain))
	}
	config.RequestDatabaseMove(lite, config.Managed)
	again, pg := movePending(ctx, lite, nil, quiet)
	pg.Stop()
	if !again.DatabaseManaged || !there(filepath.Join(pgrun.Cluster(again.FastState()), "PG_VERSION")) {
		t.Fatalf("not on PostgreSQL: %+v", lastMove(t, plain))
	}
	reads(again)

	back := settled(t, plain.DataDir, config.FastOff)
	if !back.DatabaseManaged || back.Database != pgrun.Address(plain.StateDir()) || there(pgrun.Cluster(fast.FastState())) {
		t.Fatalf("not back: %+v", back)
	}
	reads(back)

	// The disk with the cluster is lost: on with a copy, on SQLite.
	fast = settled(t, plain.DataDir, ssd)
	copied := filepath.Join(plain.BackupDir(), "daily.keptdump.gz")
	if err := dbBackup([]string{"--data-dir", plain.DataDir, "--to", copied}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.RemoveAll(ssd), os.Remove(filepath.Join(plain.StateDir(), "fast")), os.Remove(plain.DatabaseFile())); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KEPT_FAST_DIR", "")
	if err := databaseCommand([]string{"copy", "--data-dir", plain.DataDir, "--from", copied, "--to", plain.DBPath()}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if last := settled(t, plain.DataDir, ""); last.DatabaseManaged || users(t, last) != 1 {
		t.Fatalf("%+v", last)
	}
}

// A version from before this setting would not find its database: going back to one is refused, with what to do first. To one that has it,
// both go back, the database in the fast folder.
func TestGoingBackToAVersionWithoutTheFastFolder(t *testing.T) {
	exe, plain, r, _ := rollbackSetup(t)
	ssd := t.TempDir()
	cfg := settled(t, plain.DataDir, ssd)
	t.Setenv("KEPT_FAST_DIR", "")
	before, err := os.ReadFile(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	err = rollback(t.Context(), exe, plain.DataDir, true, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "KEPT_FAST_DIR=off") || !strings.Contains(err.Error(), ssd) {
		t.Fatalf("%v", err)
	}
	if after, _ := os.ReadFile(cfg.DBPath()); !bytes.Equal(before, after) || !strings.Contains(says(t, exe), "v2.0.0") {
		t.Fatal("something was changed")
	}
	write(t, exe+".previous", "#!/bin/sh\n[ \"$1\" = version ] && echo 'kept v1.0.0 (x, go)' || { echo '  -fast-dir string' >&2; exit 2; }\n")
	if err := os.Chmod(exe+".previous", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := rollback(t.Context(), exe, plain.DataDir, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, err := schemaOf(t.Context(), cfg); err != nil || got != r.Schema || there(plain.DBPath()) || !strings.Contains(says(t, exe), "v1.0.0") {
		t.Fatalf("schema %d, not %d: %v", got, r.Schema, err)
	}
}
