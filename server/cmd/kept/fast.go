package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/pgrun"
	"github.com/keptbox/keptbox/server/internal/preview"
)

// fastCopy is the folder a copy is made in, beside the place it takes once it is whole.
const fastCopy = "fast-copy"

// cutHere is asked at each step of taking the database elsewhere. Tests cut it off there.
var cutHere = func(step string) error { return nil }

// lockAll holds the data folder, and the fast folder with its database: of a data folder copied as it is there are two that name the same one.
func lockAll(cfg config.Config) (func(), error) {
	release, err := db.Lock(lockPath(cfg))
	if err != nil {
		return nil, err
	}
	also, err := lockFast(cfg)
	if err != nil {
		release()
		return nil, err
	}
	return func() { also(); release() }, nil
}

func lockFast(cfg config.Config) (func(), error) {
	if cfg.FastDir == "" {
		return func() {}, nil
	}
	return db.Lock(filepath.Join(cfg.FastState(), "server.lock"))
}

// settleFast takes the database to where the settings want it (KEPT_FAST_DIR), at a start, before anything opens it. It is copied, compared
// and only then used there; the old one stays, among the copies. Cut off at any moment, the server finds the one or the other.
// Call it with the data folder locked.
func settleFast(ctx context.Context, cfg config.Config, log *slog.Logger) (config.Config, error) {
	want := cfg.FastWanted
	switch {
	case want == config.FastOff && cfg.FastDir != "":
		return takeDatabase(ctx, cfg, "", log)
	case want != "" && want != config.FastOff && (cfg.FastDir == "" || config.Real(want) != config.Real(cfg.FastDir)):
		return takeDatabase(ctx, cfg, want, log)
	}
	if cfg.FastDir != "" {
		if err := cfg.NoteFast(); err != nil {
			return cfg, err
		}
		leaveBehind(cfg, cfg.StateDir(), "left", log)
	}
	return cfg, nil
}

// takeDatabase takes the database to the folder to, or back into the data folder ("").
func takeDatabase(ctx context.Context, cfg config.Config, to string, log *slog.Logger) (config.Config, error) {
	next := cfg
	next.FastDir = to
	refused := func(err error) (config.Config, error) {
		where := "KEPT_FAST_DIR=" + cfg.FastWanted
		return cfg, fmt.Errorf("%s: %w. Nothing was changed; the database is in %s", where, err, cfg.FastState())
	}
	if to != "" {
		if err := mayBeFast(cfg, to); err != nil {
			return refused(err)
		}
	}
	take, err := toTake(cfg)
	if err != nil {
		return refused(err)
	}
	others := func(rel string) bool {
		first, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
		return !slices.Contains(take, first)
	}
	if cfg.DatabaseManaged {
		if err := pgrun.Rest(ctx, cfg.FastState(), log); err != nil {
			return refused(err)
		}
	} else if slices.Contains(take, "db.sqlite") {
		if err := leaveWAL(cfg); err != nil {
			return refused(err)
		}
		// SQLite does not say so when another program holds it back from that.
		if fi, err := os.Stat(cfg.DBPath() + "-wal"); err == nil && fi.Size() > 0 {
			return refused(errors.New("another program has the database open"))
		}
	}
	// What was copied by a try that was cut off. Before the room is counted: it takes some.
	os.RemoveAll(filepath.Join(next.FastState(), fastCopy))
	if to != "" && cfg.Unfinished(to) {
		for _, path := range append(sqliteFiles(next.DBPath()), pgrun.Cluster(next.FastState())) {
			if err := os.RemoveAll(path); err != nil {
				return refused(err)
			}
		}
	} else if to != "" && cfg.Former(to) {
		if err := putAside(next, next.FastState(), "left"); err != nil {
			return refused(err)
		}
	}
	size, err := disks.Size(cfg.FastState(), others)
	if err != nil {
		return refused(err)
	}
	if free, _, ok := spaceFor(cmp.Or(to, cfg.StateDir())); ok && free < size+size/100+drive.DiskReserve {
		return refused(fmt.Errorf("there are %d MB free, and it needs %d MB and %d MB to spare", free>>20, size>>20, drive.DiskReserve>>20))
	}
	log.Info("taking the database to another folder", "from", cfg.FastState(), "to", next.FastState(), "megabytes", size>>20)
	if to != "" {
		if err := cfg.BeginFast(to); err != nil {
			return refused(err)
		}
	}
	err = cutHere("begun")
	if err == nil {
		err = copyDatabase(cfg, next, others, take)
	}
	if err == nil {
		err = cutHere("copied")
	}
	if err != nil {
		os.RemoveAll(filepath.Join(next.FastState(), fastCopy))
		return refused(err)
	}
	// The pictures come later, with the server running (bringPictures).
	from := append(cfg.PicturesFrom(), cfg.ThumbsDir())
	from = slices.DeleteFunc(from, func(dir string) bool { return dir == next.ThumbsDir() })
	if err := cfg.SetPicturesFrom(from); err != nil {
		return refused(err)
	}
	if err := cutHere("noted"); err != nil {
		return refused(err)
	}
	if err := cfg.SwitchFast(to); err != nil {
		return refused(err)
	}
	// From here on it is there.
	if err := cutHere("switched"); err != nil {
		return cfg, err
	}
	leaveBehind(next, cfg.FastState(), "before-move", log)
	if cfg.FastDir != "" {
		sayWhatItIs(cfg.FastDir, "KeptBox's database is not here any more, but in "+next.FastState()+".\nThe small pictures in the hidden folder .kept are still being fetched from here.\n")
	}
	if to != "" {
		sayWhatItIs(to, "KeptBox keeps its database and the small pictures here, in the hidden folder .kept.\nPlease do not delete it. The files themselves are in "+cfg.DataDir+".\n")
	}
	if err := os.MkdirAll(next.ThumbsDir(), 0o750); err != nil {
		log.Warn("the folder for small pictures", "err", err)
	}
	log.Info("the database is in its new folder", "at", next.FastState())
	return next.WithSavedDatabase()
}

// toTake names what goes along with the database.
func toTake(cfg config.Config) ([]string, error) {
	there := func(name string) bool {
		_, err := os.Lstat(filepath.Join(cfg.FastState(), name))
		return err == nil
	}
	for _, name := range []string{"db.sqlite", "postgres"} { // somebody's own way to a fast disk: the link would be taken, and not what it leads to
		if fi, err := os.Lstat(filepath.Join(cfg.FastState(), name)); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s is a link; put what it leads to in its place first", filepath.Join(cfg.FastState(), name))
		}
	}
	var take []string
	switch {
	case cfg.DatabaseManaged:
		take = []string{"postgres", "postgres.log"}
	case !db.IsPostgres(cfg.Database):
		if _, err := os.Stat(filepath.Join(cfg.StateDir(), "database-id")); err == nil && !there("db.sqlite") {
			return nil, fmt.Errorf("the database of this data folder is not in %s", cfg.FastState())
		}
		take = []string{"db.sqlite"}
	}
	take = append(take, "last-crash.txt", "running")
	return slices.DeleteFunc(take, func(name string) bool { return !there(name) }), nil
}

// copyDatabase copies what goes along, compares it, and gives it its place.
func copyDatabase(cfg, next config.Config, others func(string) bool, take []string) error {
	into := next.FastState()
	staging := filepath.Join(into, fastCopy)
	if err := os.RemoveAll(staging); err != nil { // of a try that was cut off
		return err
	}
	if err := os.Mkdir(staging, 0o750); err != nil {
		return err
	}
	lost, err := disks.Copy(cfg.FastState(), staging, others, nil)
	if err != nil {
		return err
	}
	if len(lost) > 0 {
		return fmt.Errorf("that file system cannot hold the link %s", lost[0])
	}
	if err := cutHere("on its way"); err != nil {
		return err
	}
	if err := disks.Same(cfg.FastState(), staging, others, nil); err != nil {
		return err
	}
	// Whatever is in its place is not the database, which is still where it was: a copy of an earlier try, or what an older KeptBox made.
	if err := putAside(next, into, "left"); err != nil {
		return err
	}
	for _, name := range take {
		at := filepath.Join(into, name)
		if name == "last-crash.txt" || name == "running" || name == "postgres.log" {
			os.Remove(at)
		}
		if err := cutHere("placing"); err != nil {
			return err
		}
		if _, err := os.Lstat(at); err == nil {
			return fmt.Errorf("%s: %w", at, fs.ErrExist)
		}
		if err := os.Rename(filepath.Join(staging, name), at); err != nil {
			return err
		}
	}
	err = os.Remove(staging)
	config.SyncNames(into)
	return err
}

// putAside puts a database that is not used any more, in the state folder in, among the ones kept on that disk.
func putAside(cfg config.Config, in, why string) error {
	old := cfg.BackupDir()
	if in != cfg.StateDir() {
		old = filepath.Join(in, "old")
	}
	stamp := why + "-" + time.Now().Format("20060102-150405")
	for _, one := range []struct{ from, to []string }{
		{sqliteFiles(filepath.Join(in, "db.sqlite")), sqliteFiles(filepath.Join(old, "db-"+stamp+".sqlite"))},
		{[]string{pgrun.Cluster(in)}, []string{filepath.Join(old, "postgres-"+stamp)}},
	} {
		if _, err := os.Lstat(one.from[0]); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := os.MkdirAll(old, 0o750); err != nil {
			return err
		}
		if _, err := moveAll(one.from, one.to); err != nil {
			return fmt.Errorf("put the database from before aside: %w", err)
		}
	}
	return nil
}

// leaveBehind clears the state folder that has not the database any more: the old one goes among the copies, and what was set aside for it there is
// given back. The server works without this too, so what does not succeed is only said.
func leaveBehind(cfg config.Config, in, why string, log *slog.Logger) {
	if in == cfg.FastState() {
		return
	}
	if err := putAside(cfg, in, why); err != nil {
		log.Warn("the database from before the move stays where it was; it is not used any more", "at", in, "err", err)
	}
	drive.GiveUpRoom(in)
	for _, name := range []string{"running", "last-crash.txt", "postgres.log"} { // they went along
		os.Remove(filepath.Join(in, name))
	}
}

// sayWhatItIs leaves a word in a fast folder, which looks empty: all in it is in a hidden folder. Somebody's own file of that name stays.
func sayWhatItIs(dir, text string) {
	path := filepath.Join(dir, "KeptBox.txt")
	fi, err := os.Lstat(path)
	if err == nil {
		if before, err := os.ReadFile(path); err != nil || !fi.Mode().IsRegular() || !strings.HasPrefix(string(before), "KeptBox") {
			return
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return
	}
	os.WriteFile(path, []byte(text), 0o640)
}

// mayBeFast says why a folder cannot have the database, or nil, and makes it if it is not there.
func mayBeFast(cfg config.Config, dir string) error {
	real, data := config.Real(dir), config.Real(cfg.DataDir)
	if real == data || strings.HasPrefix(real, data+string(filepath.Separator)) {
		return fmt.Errorf("it is in the data folder (%s); choose a folder outside of it", cfg.DataDir)
	}
	if config.WithoutItsDisk(real) {
		return fmt.Errorf("%w: it is where disks get mounted, but on the system disk. Is the disk connected and mounted? For the system disk itself choose a folder elsewhere, such as /var/lib/keptbox-fast", config.ErrDiskMissing)
	}
	if inContainer() && ofContainer(real) {
		return errors.New("it is inside the container and would be gone with it. Mount a folder of the machine there, such as - /path/on/the/ssd:" + dir)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if !disks.CanWrite(dir) {
		return errors.New("KeptBox may not write there: give the folder to the user that the data folder belongs to")
	}
	if report := checkDisk(dir); len(report.Problems) > 0 {
		return fmt.Errorf("%s (%s)", strings.Join(report.Problems, "; "), report.Type)
	}
	if !config.Vacant(dir) && !cfg.Unfinished(dir) && !cfg.Former(dir) {
		return errors.New("there is a KeptBox's database in it already, of another data folder or from before. Choose another folder")
	}
	return nil
}

var checkDisk = disks.Check // tests have a disk of another kind

// ofContainer says whether a folder is in the container's own files, not in one of the machine's that is mounted there. Tests say so themselves.
var ofContainer = func(dir string) bool {
	m, ok := disks.Now().At(dir)
	return ok && m.Point == "/"
}

// bringPictures fetches the small pictures from where they were before the database went elsewhere, while the server runs. What nobody can make
// again is among them: the pictures of films that a phone made.
func bringPictures(ctx context.Context, cfg config.Config, prev *preview.Service, log *slog.Logger) {
	from := cfg.PicturesFrom()
	if len(from) == 0 {
		return
	}
	n, left := prev.Fetch(ctx, from)
	if ctx.Err() != nil {
		return // the next start goes on
	}
	if n > 0 || len(left) > 0 {
		log.Info("small pictures fetched from the folder they were in before", "count", n, "still there", len(left))
	}
	if err := cfg.SetPicturesFrom(left); err != nil {
		log.Warn("where small pictures were before could not be noted", "err", err)
	}
	for _, thumbs := range from {
		if dir := filepath.Dir(filepath.Dir(thumbs)); !slices.Contains(left, thumbs) && cfg.Former(dir) {
			sayWhatItIs(dir, "KeptBox does not use this folder any more; its database is in "+cfg.FastState()+".\nThe hidden folder .kept here has the old database. Both can be deleted.\n")
		}
	}
}
