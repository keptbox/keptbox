package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/keptbox/keptbox/server/internal/ids"
)

// The fast folder (ADR 0139). The database and the small pictures may lie in a folder of their own, on an SSD, while the files stay in the
// data folder on a big disk, with the trash, the versions and the uploads: apart from those, a folder could not be deleted or put back in one
// step. The copies of the database stay there too, so that no one disk has both.
//
// Where the database is, a note in the data folder says, and a mark in the fast folder says whose it is, both with the same id. The setting
// only asks for it to be taken somewhere: forgotten, or read by a command that does not have it, nothing is begun anew.

// FastOff as the fast folder brings the database and the pictures back into the data folder.
const FastOff = "off"

// ErrTwoFolders: a folder and its copy, and it cannot be told which one is meant.
var ErrTwoFolders = errors.New("two folders with the same server's data")

const (
	fastNote   = "fast"          // in the data folder's state folder: where the database is
	fastComing = "fast-coming"   // beside it: where it is being taken
	fastWas    = "fast-was"      // beside it: the ids of those the database was in before
	fastMark   = "fast-of"       // in the fast folder's state folder: whose database that is
	fromNote   = "pictures-from" // in the data folder's state folder: where pictures still have to be fetched from
	stateName  = ".kept"
)

// FastState is the state folder with the database and the small pictures: the fast folder's, or the data folder's.
func (c Config) FastState() string {
	if c.FastDir == "" {
		return c.StateDir()
	}
	return filepath.Join(c.FastDir, stateName)
}

// ThumbsDir is where the small pictures are.
func (c Config) ThumbsDir() string { return filepath.Join(c.FastState(), "thumbs") }

// AsideDir is where a database that is not used any more goes, on the disk it is on: among the copies, or in the fast folder.
func (c Config) AsideDir() string {
	if c.FastDir == "" {
		return c.BackupDir()
	}
	return filepath.Join(c.FastState(), "old")
}

// FastMark is the file in the fast folder that says whose it is, "" without one.
func (c Config) FastMark() string {
	if c.FastDir == "" {
		return ""
	}
	return filepath.Join(c.FastState(), fastMark)
}

// IsFast says whether a folder is some data folder's fast folder.
func IsFast(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, stateName, fastMark))
	return err == nil && st.Mode().IsRegular()
}

// WithFast is c with the folder its database is in now. want is the one it should be in, which it may still have to be taken to: "" for where it
// is, FastOff for the data folder. The data are looked for there first, as a container may see the same folder under another path.
func (c Config) WithFast(want string) (Config, error) {
	c.FastWanted, c.FastDir = want, ""
	id, at, err := readNote(filepath.Join(c.StateDir(), fastNote))
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("read where the database is: %w", err)
	}
	var others error
	for _, dir := range []string{want, at} {
		if !filepath.IsAbs(dir) {
			continue
		}
		whose, owner, err := readNote(filepath.Join(dir, stateName, fastMark))
		if err != nil || whose != id {
			continue
		}
		if note := filepath.Join(owner, stateName, fastNote); !sameFolder(owner, c.DataDir) && !isFile(filepath.Join(owner, movedMark)) {
			// A copy of the whole data folder has the note as well. It would work on the database of the folder it was copied from.
			if theirs, in, err := readNote(note); err == nil && theirs == id && sameFolder(in, dir) {
				others = fmt.Errorf("%w: the database in %s is that of the data folder %s, and %s is a copy of it. Name the copy's own fast folder with KEPT_FAST_DIR; or, if the copy is the one to use from now on, delete the file %s and start again. Nothing was changed", ErrTwoFolders, dir, owner, c.DataDir, note)
				continue
			}
		}
		if named := c.FastDir; named != "" && !sameFolder(named, dir) { // both are there
			c.FastDir = ""
			return c, fmt.Errorf("%w: KEPT_FAST_DIR names %s, and the database in use is in %s. One of the two is a copy of the other, and may be older. To go on with %[3]s, take the setting out; to have the database taken to %[2]s, delete the hidden folder .kept in there; if %[2]s is the newer one, rename %[3]s. Nothing was changed", ErrTwoFolders, named, dir)
		}
		if c.FastDir == "" {
			c.FastDir = dir
		}
	}
	if c.FastDir != "" {
		return c, nil
	}
	if others != nil {
		return c, others
	}
	return c, fmt.Errorf("%w: KeptBox keeps the database of %s in %s, and it is not there. Is that disk connected and mounted? If the folder now has another path, name it with KEPT_FAST_DIR. If that disk is lost, a daily copy of the database is in %s: the documentation (Which disk) says how to go on with it. Nothing was changed", ErrDiskMissing, c.DataDir, at, c.BackupDir())
}

// sameFolder says whether two paths lead to one folder.
func sameFolder(a, b string) bool {
	if a == b || Real(a) == Real(b) {
		return true
	}
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// NoteFast writes down the paths the two folders have now, each in the other one, where they are others than before.
func (c Config) NoteFast() error {
	if c.FastDir == "" {
		return nil
	}
	path := filepath.Join(c.StateDir(), fastNote)
	id, at, err := readNote(path)
	if err != nil {
		return nil
	}
	if at != c.FastDir {
		if err := replaceWith(path, id+"\n"+c.FastDir+"\n", 0o640); err != nil {
			return err
		}
	}
	if whose, owner, err := readNote(c.FastMark()); err != nil || whose != id || owner == c.DataDir {
		return nil
	}
	return replaceWith(c.FastMark(), id+"\n"+c.DataDir+"\n", 0o640)
}

// Unfinished says whether dir is the fast folder that this data folder's database was being taken to when that was cut off.
func (c Config) Unfinished(dir string) bool {
	id, _, err := readNote(filepath.Join(c.StateDir(), fastComing))
	if err != nil {
		return false
	}
	if live, _, err := readNote(filepath.Join(c.StateDir(), fastNote)); err == nil && live == id {
		return false
	}
	whose, _, err := readNote(filepath.Join(dir, stateName, fastMark))
	return err == nil && whose == id
}

// Former says whether dir is a folder this data folder had its database in before, and has not now: what is in it are old ones, and pictures.
func (c Config) Former(dir string) bool {
	whose, _, err := readNote(filepath.Join(dir, stateName, fastMark))
	if err != nil {
		return false
	}
	if live, _, err := readNote(filepath.Join(c.StateDir(), fastNote)); err == nil && live == whose || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	return slices.Contains(c.formerly(), whose)
}

func (c Config) formerly() []string {
	b, _ := os.ReadFile(filepath.Join(c.StateDir(), fastWas))
	return strings.Fields(string(b))
}

// Vacant says whether nothing of a server is in dir: no state folder, or one that was made and nothing written in it yet.
func Vacant(dir string) bool {
	in, err := os.ReadDir(filepath.Join(dir, stateName))
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	return err == nil && !slices.ContainsFunc(in, func(e fs.DirEntry) bool { return e.Name() != fastMark+".tmp" })
}

// BeginFast makes the state folder in dir and marks it as this data folder's, before anything is copied there. The word for it is in the data
// folder first: an unfinished folder can always be told from another server's. It may be one that this data folder's database was in before.
func (c Config) BeginFast(dir string) error {
	id, again := ids.New(), c.Former(dir)
	if c.Unfinished(dir) {
		var err error
		if id, _, err = readNote(filepath.Join(c.StateDir(), fastComing)); err != nil {
			return err
		}
		again = true
	}
	if err := replaceWith(filepath.Join(c.StateDir(), fastComing), id+"\n"+dir+"\n", 0o640); err != nil {
		return err
	}
	state := filepath.Join(dir, stateName)
	if err := os.Mkdir(state, 0o750); err != nil && !(errors.Is(err, fs.ErrExist) && (again || Vacant(dir))) {
		return err
	}
	syncNames(dir)
	syncNames(filepath.Dir(dir))
	if err := replaceWith(filepath.Join(state, fastMark), id+"\n"+c.DataDir+"\n", 0o640); err != nil {
		return err
	}
	// As in a data folder: whoever looks at a disk with this folder on it leaves it alone (HasData), an older KeptBox too.
	return writeDown(filepath.Join(state, dataMark), "KeptBox keeps a database in this folder.\n", 0o640)
}

// SwitchFast has the database be the one in dir from now on, "" for the one in the data folder. It is one step: with the power cut, it is there or
// where it was.
func (c Config) SwitchFast(dir string) error {
	note, coming := filepath.Join(c.StateDir(), fastNote), filepath.Join(c.StateDir(), fastComing)
	if live, _, err := readNote(note); err == nil && !slices.Contains(c.formerly(), live) {
		if err := replaceWith(filepath.Join(c.StateDir(), fastWas), strings.Join(append(c.formerly(), live), "\n")+"\n", 0o640); err != nil {
			return err
		}
	}
	if dir == "" {
		if err := os.Remove(note); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		syncNames(c.StateDir())
		return nil
	}
	id, to, err := readNote(coming)
	if err != nil {
		return err
	}
	if to != dir {
		return fmt.Errorf("the database was being taken to %s, not to %s", to, dir)
	}
	if err := replaceWith(note, id+"\n"+dir+"\n", 0o640); err != nil {
		return err
	}
	os.Remove(coming)
	return nil
}

// HandFast is for the setup, where nobody has an account yet and the data folder becomes another one: the fast folder is that one's from then on.
// With a new data folder its database is, as it is; one that has data has its own, which is taken there at the next start in place of the
// empty one. It says why where that start would not go through.
func (c Config) HandFast(folder string, hasData bool) error {
	id, at, err := readNote(filepath.Join(c.StateDir(), fastNote))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	to := Config{DataDir: folder}
	if !hasData {
		// The mark first: the folder here has the note as well, and stays the database's own until the other one has it.
		if err := replaceWith(c.FastMark(), id+"\n"+folder+"\n", 0o640); err != nil {
			return err
		}
		return replaceWith(filepath.Join(to.StateDir(), fastNote), id+"\n"+at+"\n", 0o640)
	}
	if _, err := to.WithFast(c.FastWanted); err != nil {
		return err
	}
	return replaceWith(filepath.Join(to.StateDir(), fastComing), id+"\n"+at+"\n", 0o640)
}

// readNote reads an id and a path, each on a line of its own.
func readNote(path string) (id, dir string, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	id, dir, _ = strings.Cut(strings.TrimSpace(string(b)), "\n")
	if id == "" || !filepath.IsAbs(dir) {
		return "", "", fmt.Errorf("%s cannot be read", path)
	}
	return id, dir, nil
}

// PicturesFrom are the folders from which small pictures still have to be fetched after the database went elsewhere: there can be gigabytes of
// them, and the server does not wait for that.
func (c Config) PicturesFrom() []string {
	b, err := os.ReadFile(filepath.Join(c.StateDir(), fromNote))
	if err != nil {
		return nil
	}
	var out []string
	for _, dir := range strings.Split(string(b), "\n") {
		if dir == "." { // the data folder itself, which may be taken elsewhere
			dir = filepath.Join(c.StateDir(), "thumbs")
		}
		if filepath.IsAbs(dir) && dir != c.ThumbsDir() && !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}
	return out
}

// SetPicturesFrom notes those folders; none takes the note away.
func (c Config) SetPicturesFrom(dirs []string) error {
	path := filepath.Join(c.StateDir(), fromNote)
	if len(dirs) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	text := ""
	for _, dir := range dirs {
		if dir == filepath.Join(c.StateDir(), "thumbs") {
			dir = "."
		}
		text += dir + "\n"
	}
	return replaceWith(path, text, 0o640)
}

// fastSetting reads KEPT_FAST_DIR.
func fastSetting(v string) (string, error) {
	v = strings.TrimSpace(v)
	if on, ok := switched(v); v == "" || ok && !on {
		if v != "" {
			v = FastOff
		}
		return v, nil
	}
	if strings.ContainsAny(v, "\r\n") {
		return "", errors.New("the fast folder's name cannot have a line break in it")
	}
	abs, err := filepath.Abs(v)
	if err != nil {
		return "", fmt.Errorf("resolve the fast folder: %w", err)
	}
	return abs, nil
}

// inFast refuses a disk or a backup place inside the folder with the database.
func (c Config) inFast(path string) bool {
	for _, dir := range []string{c.FastDir, c.FastWanted} {
		if filepath.IsAbs(dir) {
			if state := filepath.Join(dir, stateName); below(path, state) || below(Real(path), Real(state)) {
				return true
			}
		}
	}
	return false
}
