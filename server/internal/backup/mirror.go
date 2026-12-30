package backup

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"math"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/keptbox/keptbox/server/internal/disks"
)

// A plain copy (ADR 0019): the user's files as ordinary files on a disk of
// their own, readable without KeptBox. There is nobody to hide them from there.
//
// A copy that follows every change would also follow a mistake or ransomware, so
// nothing is removed from it at once: what was deleted or replaced at the source
// moves to .deleted/<time>/ and goes after MirrorKeepDays.

const (
	MirrorKeepDays = 30
	mirrorFiles    = "files"
	mirrorDeleted  = ".deleted"
	mirrorMark     = ".keptbox-copy"
	mirrorPart     = ".keptbox-part" // the file being written
	mirrorTry      = ".keptbox-try"  // where a name is tried
	mirrorStamp    = "20060102-150405"
	mirrorUnsure   = "-date-unknown" // after the stamp of a run whose clock could not be believed
)

// ErrTargetGone means the disk with the copy is not there. An unmounted disk
// leaves an empty folder, and writing into it would fill the wrong disk.
var ErrTargetGone = errors.New("the backup disk is not connected")

// PrepareMirror marks a folder as a copy, so that later runs can tell the
// disk is really there.
func PrepareMirror(dir, name string) error {
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Join(p, mirrorFiles), 0o750); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(p, mirrorMark), []byte("KeptBox copy\n"), 0o640)
}

// ErrNotYours means the folder a copy goes to holds somebody else's by now: another disk is at its place, or a name was given again.
var ErrNotYours = errors.New("the copy at this place belongs to another account: turn this backup off and on again to start one of your own beside it")

const markWords = "KeptBox copy\n"

// notWhole stands for whose copy it is where the mark is being written by another server right now, or was cut off as it was.
const notWhole = "?"

// whoseMirror reads the mark of a folder: whose copy it is, "" where the mark says nobody, as those before 0.10.6. A folder with something
// in it and no mark is somebody's too, and not ours to write in.
func whoseMirror(dir, name string) (account string, marked, empty bool, err error) {
	p := filepath.Join(dir, name)
	b, err := os.ReadFile(filepath.Join(p, mirrorMark))
	if err == nil {
		of, whole := strings.CutPrefix(string(b), markWords)
		if !whole {
			return notWhole, true, false, nil
		}
		return strings.TrimSpace(of), true, false, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", false, false, err
	}
	list, err := os.ReadDir(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, true, nil
	}
	return "", false, err == nil && len(list) == 0, err
}

// claimMirror finds the folder for an account's plain copy, marks it as theirs and answers its name: their username, or that with a number
// where somebody else's copy is. An account can be deleted and its name given to another person, and a server set up afresh: what is there
// is then neither shown to the new one nor put aside by their first run. since is when the account was made, for marks that say nobody; has
// is the folder they have been using, if any.
func claimMirror(dir, username, account, has string, since time.Time) (string, error) {
	for n := 1; n <= 1000; n++ {
		name := username
		if n > 1 {
			name = fmt.Sprintf("%s-%d", username, n)
		}
		whose, marked, empty, err := whoseMirror(dir, name)
		if err != nil {
			return "", err
		}
		mine := empty || marked && whose == account
		switch {
		case marked && whose == notWhole:
			mine = name == has
		case marked && whose == "":
			fi, err := os.Stat(filepath.Join(dir, name, mirrorMark))
			mine = name == has || err == nil && !fi.ModTime().Before(since)
		}
		if !mine {
			continue
		}
		err = markMirror(dir, name, account, empty)
		if errors.Is(err, fs.ErrExist) {
			continue // another server with its backups on this disk was faster
		}
		return name, err
	}
	return "", ErrNotYours
}

// markMirror says in a folder whose copy it is; first, only if nobody has said it yet.
func markMirror(dir, name, account string, first bool) error {
	open, how := os.OpenRoot, os.O_WRONLY|os.O_TRUNC // one that is there is written to, and none made where its disk was
	if first {
		open, how = beginIn, os.O_WRONLY|os.O_CREATE|os.O_EXCL
	}
	root, err := open(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if first {
		if err := root.MkdirAll(filepath.Join(name, mirrorFiles), 0o750); err != nil {
			return err
		}
	}
	f, err := root.OpenFile(filepath.Join(name, mirrorMark), how, 0o640)
	if err != nil {
		return err
	}
	_, err = f.WriteString(markWords + account + "\n")
	return cmp.Or(err, f.Sync(), f.Close())
}

// ownMirror says whether the copy an account has been using is there and theirs. A mark that says nobody is given their name: only the
// account it was made for has a backup that goes there.
func ownMirror(dir, name, account string) error {
	whose, marked, _, err := whoseMirror(dir, name)
	switch {
	case err != nil || !marked:
		return ErrTargetGone
	case whose == "" || whose == notWhole:
		return markMirror(dir, name, account, false)
	case whose != account:
		return ErrNotYours
	}
	return nil
}

// Mirror brings the copy up to date.
func Mirror(ctx context.Context, dir, name string, src Source, newHash func() hash.Hash, now time.Time) (Result, error) {
	return mirrorTo(ctx, dir, name, src, newHash, now, true)
}

// mirrorTo brings it up to date, and lets what was set aside go for its age only if byAge: when the clock can be believed.
func mirrorTo(ctx context.Context, dir, name string, src Source, newHash func() hash.Hash, now time.Time, byAge bool) (Result, error) {
	var res Result
	base := filepath.Join(dir, name)
	if _, err := os.Stat(filepath.Join(base, mirrorMark)); err != nil {
		return res, ErrTargetGone
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return res, ErrTargetGone
	}
	defer root.Close()
	entries, err := src.Entries(ctx)
	if err != nil {
		return res, err
	}
	holds := readSums(root)
	defer holds.close(nil)
	if err := lookAtCopy(ctx, root, entries, holds, newHash, &res); err != nil {
		return res, err
	}
	// Before touching anything: a copy that stops halfway helps nobody.
	var need int64
	for _, e := range entries {
		if e.Dir {
			continue
		}
		fi, err := root.Lstat(filepath.Join(mirrorFiles, filepath.FromSlash(e.Path)))
		if held := holds.of[e.Path]; err != nil || !looksLike(fi, e) || held != "" && e.Hash != "" && held != e.Hash {
			need += e.Size
		}
	}
	if free, ok := freeSpace(base); ok && need > free {
		return res, tooBig(need, free)
	}
	stamp := freeStamp(root, now, byAge)
	begun := time.Now()
	most := mostOn(base)
	wanted := map[string]bool{}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		rel := filepath.FromSlash(e.Path)
		if !filepath.IsLocal(rel) || path.Clean(e.Path) != e.Path || e.Path == "." {
			return res, fmt.Errorf("unsafe path %q", e.Path)
		}
		wanted[e.Path] = true
		for up := path.Dir(e.Path); up != "." && !wanted[up]; up = path.Dir(up) {
			wanted[up] = true // a folder with something in it that belongs here is not put aside
		}
		target := filepath.Join(mirrorFiles, rel)
		if e.Dir {
			if fi, err := root.Lstat(target); err == nil && !fi.IsDir() {
				if err := keepDeleted(root, e.Path, stamp); err != nil {
					return res, err
				}
			}
			if err := mirrorMkdir(root, target); oddName(err) {
				res.untaken(e.Path, err) // and with it what is in it
			} else if err != nil {
				return res, err
			}
			continue
		}
		if e.Size > most {
			res.untaken(e.Path, syscall.EFBIG)
			continue
		}
		fi, err := root.Lstat(target)
		if err == nil && looksLike(fi, e) {
			held := holds.of[e.Path]
			if e.Hash == "" || held == e.Hash || held == "" && time.Since(begun) >= mirrorReading {
				res.Files++
				continue
			}
			// Nothing is known of it, or something else: the last run may have been cut off before it was in place.
			held, err := sumOf(ctx, root, target, newHash())
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			if err == nil && held == e.Hash {
				if err := holds.put(e.Path, held); err != nil {
					return res, fullError(diskError{err})
				}
				res.Files++
				continue
			}
		}
		if e.Hash == "" {
			res.Skipped++ // not hashed yet: keep what the copy has
			continue
		}
		if err := copyIn(ctx, root, target, e, src, newHash, stamp, holds); err != nil {
			if oddName(err) || errors.Is(err, syscall.EFBIG) {
				res.untaken(e.Path, err)
				continue
			}
			if isDiskError(err) || errors.Is(fullError(err), ErrTargetFull) {
				return res, fullError(err)
			}
			res.Skipped++
			continue
		}
		res.Files++
		res.Uploaded++
		res.Bytes += e.Size
	}
	// A source that suddenly holds nothing is more likely a fault than a choice.
	if len(wanted) == 0 {
		return res, errors.New("nothing to copy: leaving the copy as it is")
	}
	var gone []string
	err = fs.WalkDir(root.FS(), mirrorFiles, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, mirrorFiles), "/")
		if rel == "" {
			return nil
		}
		if !wanted[rel] {
			gone = append(gone, rel)
			if de.IsDir() {
				return fs.SkipDir
			}
		}
		return nil
	})
	if err != nil {
		return res, err
	}
	for _, rel := range gone {
		if err := keepDeleted(root, rel, stamp); err != nil {
			return res, err
		}
	}
	if err := holds.close(wanted); err != nil {
		return res, fullError(err)
	}
	if err := writeOut(root); err != nil { // before anybody is told that it is done
		return res, fullError(diskError{err})
	}
	if !byAge {
		return res, nil
	}
	return res, pruneDeleted(root, now)
}

// How a folder is made and a file put in place; tests put a disk there that does not take every name.
var (
	mirrorMkdir  = func(root *os.Root, name string) error { return root.MkdirAll(name, 0o750) }
	mirrorRename = (*os.Root).Rename
)

// lookAtCopy reads some files of the copy, by chance, and holds them against what the list says (ADR 0125, as lookInto does
// for an encrypted backup). What is not so any more is taken from the list: the run then reads it, and copies it again.
func lookAtCopy(ctx context.Context, root *os.Root, entries []Entry, holds *sums, newHash func() hash.Hash, res *Result) error {
	var there []Entry
	for _, e := range entries {
		if held := holds.of[e.Path]; !e.Dir && e.Hash != "" && held == e.Hash && e.Size <= lookLargest {
			there = append(there, e)
		}
	}
	rand.Shuffle(len(there), func(i, j int) { there[i], there[j] = there[j], there[i] })
	there = there[:min(len(there), lookAllFiles)]
	var read int64
	for round := lookFiles; len(there) > 0; round *= 2 {
		found := 0
		for _, e := range there[:min(round, len(there))] {
			if read >= lookAllBytes {
				return nil
			}
			target := filepath.Join(mirrorFiles, filepath.FromSlash(e.Path))
			if fi, err := root.Lstat(target); err != nil || !looksLike(fi, e) {
				continue // it is copied anyway
			}
			read += e.Size
			sum, err := sumOf(ctx, root, target, newHash())
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err == nil && sum == e.Hash {
				continue
			}
			if _, err := root.Stat(mirrorMark); err != nil { // the disk, and not the file
				return ErrTargetGone
			}
			delete(holds.of, e.Path)
			res.Damaged++
			found++
		}
		there = there[min(round, len(there)):]
		if found == 0 {
			break
		}
	}
	return nil
}

// nameTaken tries a name that some disks do not take (exFAT and FAT32 want none of these signs), on an empty folder.
func nameTaken(root *os.Root, name string) error {
	if !strings.ContainsAny(name, `:?*"<>|\`) && !strings.ContainsFunc(name, unicode.IsControl) && !strings.HasSuffix(name, " ") && !strings.HasSuffix(name, ".") {
		return nil
	}
	defer root.RemoveAll(mirrorTry)
	return mirrorMkdir(root, filepath.Join(mirrorTry, name))
}

// mostOn is how large a file can be on the disk a folder is on.
var mostOn = func(dir string) int64 {
	switch disks.Check(dir).Type {
	case "vfat", "msdos", "fuse.fusefat":
		return 4<<30 - 1
	}
	return math.MaxInt64
}

// looksLike says whether a file of the copy has the size and the date of the person's.
func looksLike(fi fs.FileInfo, e Entry) bool {
	return fi.Mode().IsRegular() && fi.Size() == e.Size && fi.ModTime().UnixMilli() == e.Mtime
}

type diskError struct{ error }

func (d diskError) Unwrap() error { return d.error }

func isDiskError(err error) bool {
	var d diskError
	return errors.As(err, &d)
}

// copyIn writes a file on the same disk, checks it against its hash, and only
// then puts it in place. The file it replaces goes among the deleted ones first: under a name beside its own it
// could take the place of a file that is called so.
func copyIn(ctx context.Context, root *os.Root, target string, e Entry, src Source, newHash func() hash.Hash, stamp string, holds *sums) error {
	in, err := src.Open(ctx, e)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := mirrorMkdir(root, filepath.Dir(target)); err != nil {
		return diskError{err}
	}
	if err := nameTaken(root, filepath.Base(target)); err != nil { // before the whole of it is written
		return diskError{err}
	}
	tmp := mirrorPart // not beside the file: whatever name it had there, one of the person's own could have it too
	out, err := root.Create(tmp)
	if err != nil {
		return diskError{err}
	}
	defer root.Remove(tmp)
	h := newHash()
	_, err = io.Copy(out, io.TeeReader(in, h))
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != e.Hash {
		return errChanged // it changed while being read; the next run gets it
	}
	t := time.UnixMilli(e.Mtime)
	if err := root.Chtimes(tmp, t, t); err != nil {
		return diskError{err}
	}
	if _, err := root.Lstat(target); err == nil {
		if err := keepDeleted(root, e.Path, stamp); err != nil {
			return diskError{err}
		}
	}
	if err := holds.put(e.Path, e.Hash); err != nil { // first: said of a file that is not in place yet, it is only copied again
		return diskError{err}
	}
	if err := mirrorRename(root, tmp, target); err != nil {
		return diskError{err}
	}
	return nil
}

// freeStamp is the time of a run as a folder of .deleted that is not there yet: what an earlier one put aside in the same second is not
// written over. When the clock cannot be believed the name says so, and the 30 days begin once it can (pruneDeleted).
func freeStamp(root *os.Root, now time.Time, sure bool) string {
	for {
		stamp := now.UTC().Format(mirrorStamp)
		if !sure {
			stamp += mirrorUnsure
		}
		if _, err := root.Lstat(filepath.Join(mirrorDeleted, stamp)); err != nil {
			return stamp
		}
		now = now.Add(time.Second)
	}
}

func keepDeleted(root *os.Root, rel, stamp string) error {
	to := filepath.Join(mirrorDeleted, stamp, filepath.FromSlash(rel))
	if err := root.MkdirAll(filepath.Dir(to), 0o750); err != nil {
		return err
	}
	return root.Rename(path.Join(mirrorFiles, rel), to)
}

func pruneDeleted(root *os.Root, now time.Time) error {
	list, err := fs.ReadDir(root.FS(), mirrorDeleted)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	limit := now.AddDate(0, 0, -MirrorKeepDays)
	for _, de := range list {
		if strings.HasSuffix(de.Name(), mirrorUnsure) {
			if err := root.Rename(filepath.Join(mirrorDeleted, de.Name()), filepath.Join(mirrorDeleted, freeStamp(root, now, true))); err != nil {
				return err
			}
			continue
		}
		t, err := time.Parse(mirrorStamp, de.Name())
		if err != nil || !t.Before(limit) {
			continue // not one of ours, or still kept
		}
		if err := root.RemoveAll(filepath.Join(mirrorDeleted, de.Name())); err != nil {
			return err
		}
	}
	return nil
}

// readError is what went wrong with a file of the copy, as opposed to with where it goes.
type readError struct{ error }

func (r readError) Unwrap() error { return r.error }

type sayingWho struct{ r io.Reader }

func (s sayingWho) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = readError{err}
	}
	return n, err
}

// copyPlain brings a plain copy back: its files, not what was set aside in .deleted. What cannot be read, on a disk
// that wears out, is told with a *Missed, and the others come back.
func copyPlain(ctx context.Context, from, to string, room func(need int64) error, report func(Progress)) error {
	var p Progress
	p.Phase = "restoring"
	src, err := os.OpenRoot(from)
	if err != nil {
		return ErrTargetGone
	}
	defer src.Close()
	dst, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer dst.Close()
	// How much it is, first: it must fit, and the person sees how far it is.
	err = fs.WalkDir(src.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && rel == "." {
			return err
		}
		if err != nil || !d.Type().IsRegular() {
			return nil // what cannot be read is told below
		}
		if info, err := d.Info(); err == nil {
			p.FilesTotal++
			p.BytesTotal += info.Size()
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := room(p.BytesTotal); err != nil {
		return err
	}
	report(p)
	left := p.BytesTotal
	var missed Missed
	last := false // whether the last one could not be read
	err = fs.WalkDir(src.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if rel == "." {
			return err
		}
		if err == nil {
			if !d.IsDir() && !d.Type().IsRegular() {
				return nil
			}
			if d.IsDir() {
				err = dst.MkdirAll(rel, 0o750)
			} else {
				var n int64
				n, err = copyOne(src, dst, rel, &left)
				if err == nil {
					p.Files++
					p.Bytes += n
					report(p)
				}
			}
		} else {
			err = readError{err} // a folder that cannot be listed
		}
		var unread readError
		last = errors.As(err, &unread)
		if !last && !oddName(err) {
			return err
		}
		missed.add(rel, err)
		if d != nil && d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil || len(missed.Files) == 0 {
		return err
	}
	if last { // the file, or the disk?
		if _, err := os.ReadDir(from); err != nil {
			return ErrTargetGone
		}
	}
	return &missed
}

func copyOne(src, dst *os.Root, rel string, left *int64) (int64, error) {
	in, err := src.Open(rel)
	if err != nil {
		return 0, readError{err}
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return 0, readError{err}
	}
	out, err := dst.Create(rel)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(sayingWho{in}, *left+1))
	if *left -= n; err == nil && *left < 0 { // there was asked for room for what it held at the beginning
		err = fmt.Errorf("%s: %w", rel, errChanged)
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		dst.Remove(rel)
		return n, err
	}
	return n, dst.Chtimes(rel, info.ModTime(), info.ModTime())
}
