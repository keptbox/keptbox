package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/disks"
)

// movingMark says a folder holds an unfinished copy: it can be thrown away, and nothing else can. In it is a word
// that the data folder has too, in movingWord, for as long as the copy goes on.
const (
	movingMark = ".kept-moving"
	movingWord = ".kept/moving"
)

// spaceFor is a variable so tests can have a disk that is too small.
var spaceFor = disks.Space

// moveCommand takes the data to another disk (ADR 0025). The old copy stays until --remove-old.
func moveCommand(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("kept move", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envOr("KEPT_DATA_DIR", "./data"), "data directory (env KEPT_DATA_DIR)")
	force := fs.Bool("force", false, "move even to a file system that is not advised")
	found := fs.String("found", "", "the data is already in this folder: the disk got another path")
	removeOld := fs.Bool("remove-old", false, "delete the old copy left by a move")
	if err := fs.Parse(args); err != nil {
		return err
	}
	named, err := filepath.Abs(*dataDir)
	if err != nil {
		return err
	}
	switch {
	case *removeOld:
		return removeOldCopy(named, stdout)
	case *found != "":
		return pointToFound(named, *found, stdout)
	case fs.NArg() != 1:
		return errors.New("usage: kept move [--data-dir dir] [--force] <folder>; kept move --found <folder>; kept move --remove-old")
	}
	target, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return err
	}
	return moveData(named, target, *force, stdout)
}

func moveData(named, target string, force bool, stdout io.Writer) error {
	cfg, err := located(named)
	if err != nil {
		return err
	}
	from := cfg.DataDir
	if !config.HasData(from) {
		return fmt.Errorf("there is no KeptBox data in %s", from)
	}
	if in := config.Real(cfg.FastState()); cfg.FastDir != "" && (config.Real(target) == in || strings.HasPrefix(config.Real(target), in+string(filepath.Separator))) {
		return fmt.Errorf("%s is where the database is; choose a folder elsewhere", target)
	}
	// Also where links lead: a copy into itself never ends.
	realFrom, realTarget := config.Real(from), config.Real(target)
	if realTarget == realFrom || strings.HasPrefix(realTarget, realFrom+string(filepath.Separator)) || strings.HasPrefix(realFrom, realTarget+string(filepath.Separator)) {
		return fmt.Errorf("%s and %s are inside each other; choose a folder elsewhere", from, target)
	}
	release, err := lockAll(cfg)
	if errors.Is(err, db.ErrLocked) {
		return errors.New("the server is running: stop it first, nothing was changed")
	}
	if err != nil {
		return err
	}
	defer release()

	report := disks.Check(target)
	if cfg.FastDir != "" {
		report = report.OfFiles()
	}
	if len(report.Problems) > 0 && !force {
		return fmt.Errorf("%s (%s); nothing was changed. To go on anyway, add --force", strings.Join(report.Problems, "; "), report.Type)
	}
	for _, note := range append(report.Problems, report.Warnings...) {
		fmt.Fprintln(stdout, "Note:", note)
	}
	if err := clearTarget(from, target); err != nil {
		return err
	}
	size, err := disks.Size(from, skipMoving)
	if err != nil {
		return err
	}
	if free, _, ok := spaceFor(target); ok && free < size+size/100+(64<<20) {
		return fmt.Errorf("%s has %d MB free and the data needs %d MB; nothing was changed", target, free>>20, size>>20)
	}
	if cfg.FastDir == "" { // else it stays where it is, and the data find it there (ADR 0139)
		if err := leaveWAL(cfg); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "Copying %d MB to %s\n", size>>20, target)
	if err := os.MkdirAll(target, 0o750); err != nil {
		return err
	}
	word := []byte(rand.Text())
	if err := os.WriteFile(filepath.Join(from, movingWord), word, 0o600); err != nil {
		return err
	}
	defer os.Remove(filepath.Join(from, movingWord))
	if err := os.WriteFile(filepath.Join(target, movingMark), word, 0o640); err != nil {
		return err
	}
	fail := func(err error) error {
		os.RemoveAll(target) // it has the mark: only what was just copied
		return fmt.Errorf("%w; the data is still in %s and nothing was changed", err, from)
	}
	lost, err := disks.Copy(from, target, skipMoving, nil)
	if err != nil {
		return fail(err)
	}
	for _, rel := range lost {
		fmt.Fprintln(stdout, "Note: this file system cannot hold the link", rel)
	}
	fmt.Fprintln(stdout, "Comparing the copy with the original")
	if err := disks.Same(from, target, skipMoving, nil); err != nil {
		return fail(err)
	}
	if err := os.Remove(filepath.Join(target, movingMark)); err != nil {
		return fail(err)
	}
	if err := config.PointTo(named, target); err != nil {
		return fail(err)
	}
	if err := config.LeaveMoved(from, target); err != nil {
		fmt.Fprintln(stdout, "Note: the old copy could not be marked as one:", err)
	}
	fmt.Fprintf(stdout, "Done: the data is now in %s, and the start command stays the same.\n", target)
	if from == named {
		fmt.Fprintln(stdout, "The old copy is still here. When everything works, delete it with: kept move --remove-old")
	} else {
		fmt.Fprintf(stdout, "The old copy is still in %s. When everything works, you can delete that folder.\n", from)
	}
	return nil
}

// notMoved is what belongs to one disk or one run.
var notMoved = []string{"location", "location.tmp", ".kept/server.lock", ".kept/reserve", ".kept/reserve.tmp", ".kept/reserve-last", ".kept/reserve-last.tmp", ".kept/moved-to", movingWord}

func skipMoving(rel string) bool { return slices.Contains(notMoved, filepath.ToSlash(rel)) }

// clearTarget accepts a folder that is empty or missing, or an unfinished copy of ours. A folder
// with anything else in it is someone's, and stays as it is.
func clearTarget(from, target string) error {
	entries, err := os.ReadDir(target)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(entries) == 0) {
		return nil
	}
	if err != nil {
		return err
	}
	if unfinished(from, target) {
		return os.RemoveAll(target)
	}
	return fmt.Errorf("%s is not empty; nothing was changed", target)
}

// unfinished reports whether target is a copy of from that was cut off. The mark alone does not say so: anyone
// who may write on that disk can make a file of that name. Its word has to be the one the data folder has.
func unfinished(from, target string) bool {
	mark, err := os.Lstat(filepath.Join(target, movingMark))
	if err != nil || !mark.Mode().IsRegular() || mark.Size() > 100 {
		return false
	}
	there, err := os.ReadFile(filepath.Join(target, movingMark))
	if err != nil || len(there) == 0 {
		return false
	}
	here, err := os.ReadFile(filepath.Join(from, movingWord))
	return err == nil && bytes.Equal(here, there)
}

// leaveWAL folds the journal into the database, so that the copy is one file, and so that a disk
// without shared memory can open it. The server goes back to WAL by itself where it can.
func leaveWAL(cfg config.Config) error {
	if db.IsPostgres(cfg.Database) {
		return nil // on PostgreSQL the database does not move with the data folder
	}
	ctx := context.Background()
	d, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	if _, err := d.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return err
	}
	_, err = d.ExecContext(ctx, `PRAGMA journal_mode=DELETE`)
	return err
}

func pointToFound(named, found string, stdout io.Writer) error {
	target, err := filepath.Abs(found)
	if err != nil {
		return err
	}
	if !config.HasData(target) {
		return fmt.Errorf("there is no KeptBox data in %s; nothing was changed", target)
	}
	if err := errors.Join(config.PointTo(named, target), config.Unmoved(target)); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "The data is now looked for in %s.\n", target)
	return nil
}

// removeOldCopy deletes what a move left in the folder named at start, and only with the new
// copy there to read.
func removeOldCopy(named string, stdout io.Writer) error {
	target, err := config.Follow(named)
	if err != nil {
		return err
	}
	if target == named {
		return errors.New("this data was not moved, so this is the only copy; nothing was deleted")
	}
	cfg, err := located(named)
	if err != nil {
		return err
	}
	for _, old := range []string{"files", ".kept"} {
		dir := filepath.Join(named, old)
		if cfg.FastDir != "" && config.Real(dir) == config.Real(cfg.FastState()) {
			continue // on the disk the data were on before is the database now
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "Deleted the old copy. The data is in %s.\n", target)
	return nil
}
