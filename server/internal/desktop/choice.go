package desktop

import (
	"errors"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Not every file of a kept folder has to be synced (ADR 0105): only some kinds, all but some, or none that is hidden. What is not is left
// aside: on this computer and on the server it is as if it were not there. It is not sent, not brought, not deleted, and it never makes a
// folder on the other side. What was synced before it was left aside stays on both sides, and neither follows the other any more.
//
// So a folder that is deleted on one side stays on the other as long as something left aside is in it, and nobody is asked about it.

// Choice is what of a kept folder is synced. The zero value is all of it.
type Choice struct {
	Mode     string   `json:"mode,omitempty"`      // Only, AllBut, or "" for every kind of file
	Kinds    []string `json:"kinds,omitempty"`     // Photos, Videos, Music, Documents
	Exts     []string `json:"exts,omitempty"`      // endings of names, as Endings makes them: mp3, tar.gz
	NoHidden bool     `json:"no_hidden,omitempty"` // hidden files and folders stay where they are
}

const (
	Only   = "only"
	AllBut = "all_but"

	Photos    = "photos"
	Videos    = "videos"
	Music     = "music"
	Documents = "documents"
)

// Kinds are the kinds of files there are to choose, in the order they are shown.
var Kinds = []string{Photos, Videos, Music, Documents}

// endings are the kinds' names. A file the server's own pages count to a kind is of that kind here too.
var endings = map[string]map[string]bool{
	Photos: set("jpg jpeg jpe jfif png gif webp avif heic heif heics hif jxl bmp tif tiff svg ico psd " +
		"raw dng cr2 cr3 crw nef nrw arw srf sr2 rw2 orf raf pef srw rwl x3f"),
	Videos:    set("mp4 m4v mkv mov webm avi wmv flv mpg mpeg 3gp 3g2 mts m2ts vob ogv"),
	Music:     set("mp3 flac wav ogg oga m4a m4b aac wma opus mid midi aif aiff alac ape wv"),
	Documents: set("pdf doc docx docm odt rtf txt md pages xls xlsx xlsm ods csv tsv numbers ppt pptx pptm odp epub mobi azw3 fb2 djvu"),
}

func set(list string) map[string]bool {
	m := map[string]bool{}
	for _, s := range strings.Fields(list) {
		m[s] = true
	}
	return m
}

// Endings reads endings as a person types them: "mp3, *.flac .m4a".
func Endings(typed string) []string {
	var out []string
	for _, s := range strings.FieldsFunc(typed, func(r rune) bool { return strings.ContainsRune(" \t\r\n,;", r) }) {
		s = strings.ToLower(norm.NFC.String(strings.TrimLeft(s, "*.")))
		if s != "" && !strings.ContainsAny(s, `/\*?"<>|:`) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// Clean is the choice with only what means something in it. With nothing chosen there is no choice.
func (c Choice) Clean() Choice {
	out := Choice{NoHidden: c.NoHidden}
	if c.Mode != Only && c.Mode != AllBut {
		return out
	}
	for _, k := range Kinds {
		if slices.Contains(c.Kinds, k) {
			out.Kinds = append(out.Kinds, k)
		}
	}
	if out.Exts = Endings(strings.Join(c.Exts, " ")); len(out.Kinds)+len(out.Exts) > 0 {
		out.Mode = c.Mode
	}
	return out
}

// All says whether everything is synced.
func (c Choice) All() bool { return c.Mode == "" && !c.NoHidden }

// aside says whether a file or folder of that name is left aside, wherever it is.
func (c Choice) aside(name string, dir bool) bool {
	if c.NoHidden && strings.HasPrefix(name, ".") {
		return true
	}
	if dir || c.Mode == "" {
		return false
	}
	return c.names(name) == (c.Mode == AllBut)
}

// names says whether the file is of one of the kinds or endings chosen. A name's first character is never the dot of an ending.
func (c Choice) names(name string) bool {
	name = strings.ToLower(norm.NFC.String(name))
	if name == "" {
		return false
	}
	rest := name[1:]
	if i := strings.LastIndexByte(rest, '.'); i >= 0 {
		for _, k := range c.Kinds {
			if endings[k][rest[i+1:]] {
				return true
			}
		}
	}
	return slices.ContainsFunc(c.Exts, func(ext string) bool { return strings.HasSuffix(rest, "."+ext) })
}

// ending is what a name ends in, from its dot: the longest of the chosen endings it has ("tar.gz"), so that a copy named after it
// is chosen too, or what follows its last dot. A hidden file's first dot begins no ending.
func (c Choice) ending(name string) string {
	if name == "" {
		return ""
	}
	n := len(path.Ext(name[1:]))
	low := strings.ToLower(name[1:])
	for _, ext := range c.Exts {
		if len(low) == len(name)-1 && strings.HasSuffix(low, "."+ext) {
			n = max(n, len(ext)+1)
		}
	}
	return name[len(name)-n:]
}

// leaves says whether the choice leaves p aside, by its own name or by a folder it is in.
func (c Choice) leaves(p string, dir bool) bool {
	if c.All() {
		return false
	}
	for above := path.Dir(p); above != "." && above != ""; above = path.Dir(above) {
		if c.aside(path.Base(above), true) {
			return true
		}
	}
	return c.aside(path.Base(p), dir)
}

// Choose sets what of the folder is synced, before a pass.
func (e *Engine) Choose(c Choice) {
	e.what = c.Clean()
	if e.F.OnDemand {
		e.what = Choice{} // every name is shown, nothing is downloaded
	}
	e.chosen = false
	e.remoteCache = nil
}

// putAside forgets what is known of the files left aside, once after each choice and before anything is looked at: one that is gone on
// one side is then no deletion on the other. Synced again later, both sides are put together as at the first pass, where nothing is ever
// removed.
func (e *Engine) putAside() error {
	if e.chosen || e.what.All() {
		return nil
	}
	changed := false
	for p, b := range e.base {
		if !e.what.leaves(p, b.Dir) {
			continue
		}
		delete(e.base, p)
		delete(e.pins, p)
		changed = true
		if e.review != nil {
			if _, asked := e.review.Missing[p]; asked {
				e.review = nil // asked about files that no longer go: the pass counts anew
			}
		}
	}
	if changed {
		if err := e.save(); err != nil {
			return err
		}
	}
	e.chosen = true
	return nil
}

// above notes that something in dir is left aside, for dir and all it is in.
func above(noted map[string]bool, dir string) {
	for ; dir != "." && dir != "" && !noted[dir]; dir = path.Dir(dir) {
		noted[dir] = true
	}
}

// asideHere says whether what the listing found here is left aside, and notes it. A link in the place of something known, and what the
// system hides without a dot, are not looked past: nothing happens to them on either side.
func (e *Engine) asideHere(d fs.DirEntry, rel func() string) bool {
	if e.what.All() {
		return false
	}
	odd := !d.IsDir() && !d.Type().IsRegular()
	switch {
	case e.what.NoHidden && strings.HasPrefix(d.Name(), "."):
	case e.what.NoHidden && hiddenHere(d):
		e.aside[rel()] = true
	case !e.what.aside(d.Name(), d.IsDir()):
		return false
	case odd && !strings.Contains(d.Name(), "."):
		return false // it may well be a link to a folder: said as before
	case odd:
		e.aside[rel()] = true
	}
	above(e.mixedHere, path.Dir(rel()))
	return true
}

// forgetAside forgets what the listing here found hidden by the system.
func (e *Engine) forgetAside() {
	if len(e.aside) == 0 {
		return
	}
	for p := range e.base {
		if in(p, e.aside) {
			delete(e.base, p)
		}
	}
}

// bare are the folders of one side in which something is left aside and nothing is synced.
func bare[T any](all map[string]T, dir func(T) bool, mixed map[string]bool) map[string]bool {
	if len(mixed) == 0 {
		return nil
	}
	out, seen := maps.Clone(mixed), map[string]bool{}
	for p, v := range all {
		if !dir(v) {
			full(out, seen, path.Dir(p))
		}
	}
	return out
}

// full takes p and what it is in out of the bare folders.
func full(bare, seen map[string]bool, p string) {
	for ; p != "." && p != "" && !seen[p]; p = path.Dir(p) {
		seen[p] = true
		delete(bare, p)
	}
}

func isDirHere(l *local) bool { return l.dir }

// prune takes out of both listings the folders that are on one side only, never synced, and hold nothing but what is left aside: they
// would come up empty on the other side. The server's are kept in e.pruned.
func (e *Engine) prune(loc map[string]*local, rem map[string]Node) {
	here, there := bare(loc, isDirHere, e.mixedHere), bare(rem, Node.IsDir, e.mixedThere)
	e.lone, e.pruned = here, map[string]Node{}
	if len(here)+len(there) == 0 {
		return
	}
	seenHere, seenThere := map[string]bool{}, map[string]bool{}
	for p := range e.base {
		full(here, seenHere, p)
		full(there, seenThere, p)
	}
	for p := range here {
		if r, both := rem[p]; both && (r.IsDir() || !e.F.UpOnly) { // a backup would make an empty folder beside a file of that name
			delete(here, p)
		}
	}
	for p := range there {
		if _, both := loc[p]; both {
			delete(there, p)
		}
	}
	for p := range loc {
		if in(p, here) {
			delete(loc, p)
			here[p] = true // also an empty folder in it, for the marks
		}
	}
	for p, n := range rem {
		if in(p, there) {
			delete(rem, p)
			e.pruned[p] = n
		}
	}
}

// onlyAside says whether all that is in the folder p here now is left aside, or what a system leaves by itself.
func (e *Engine) onlyAside(p string) bool {
	if e.what.All() {
		return false
	}
	found := false
	err := filepath.WalkDir(e.abs(p), func(full string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case full == e.abs(p) || !d.IsDir() && systems(d.Name()):
			return nil
		case e.what.aside(d.Name(), d.IsDir()) || e.what.NoHidden && hiddenHere(d):
			found = true
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.IsDir():
			return nil
		}
		return errNotAside
	})
	return err == nil && found
}

var errNotAside = errors.New("something else is in it")
