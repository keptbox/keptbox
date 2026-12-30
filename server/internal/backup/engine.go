package backup

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Keep is how many snapshots stay on the target. Blobs no kept snapshot needs
// are removed.
const Keep = 14

// Entry is a file or folder to back up.
type Entry struct {
	Path  string `json:"path"` // relative, with forward slashes
	Dir   bool   `json:"dir,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Mtime int64  `json:"mtime,omitempty"` // Unix milliseconds
	Hash  string `json:"hash,omitempty"`
	Blob  string `json:"blob,omitempty"`
}

// Source is what is being backed up.
type Source interface {
	Entries(ctx context.Context) ([]Entry, error)
	Open(ctx context.Context, e Entry) (io.ReadCloser, error)
	// Extra is stored with each snapshot: what the files need to be of use.
	Extra(ctx context.Context) (json.RawMessage, error)
}

// Snapshot says what a user's files were at one moment.
type Snapshot struct {
	Time    int64           `json:"time"`
	Entries []Entry         `json:"entries"`
	Extra   json.RawMessage `json:"extra,omitempty"`
	// Before names the snapshots that were there when this one was made. A listing that leaves one of them out later
	// must not cost it its files (prune).
	Before []string `json:"before,omitempty"`
}

// Result says how a run went.
type Result struct {
	Files    int    // in the snapshot
	Uploaded int    // sent this time
	Bytes    int64  // sent this time, before encryption
	Skipped  int    // could not be read now; the next run tries again
	Damaged  int    // the target said it had them, and did not; sent again
	Refused  int    // the target said it has them, and did not give them out when asked
	Untaken  int    // the target does not take them: too large for it, or a name it does not know
	First    string // the first of those
	Why      error  // and what was said to it
	Snapshot string // the name of the one this run wrote; empty when it came to none
}

func (r *Result) untaken(path string, why error) {
	if r.Untaken++; r.Untaken == 1 {
		r.First, r.Why = path, why
	}
}

// Engine runs against one repository on one target.
type Engine struct {
	Target  Target
	Repo    string
	Keys    Keys
	NewHash func() hash.Hash // the content hash the source uses
	Now     func() time.Time
	// Report hears how a run goes; nil when nobody asks.
	Report func(Progress)
	// Waits is how long to wait after each "too fast", before giving up for now.
	Waits []time.Duration
	// Last is the snapshot the run before this one wrote, as far as anybody here knows: a listing may leave it out.
	Last string
	// Wrote is told of the snapshot a run wrote as soon as it is there, before anything older goes: the next run has it as its Last, also
	// when the server stops while this one is tidying up. When it could not be noted, nothing goes.
	Wrote func(name string) error
	// Room says whether a restore of that many bytes fits.
	Room func(need int64) error

	progress Progress
	sentBase int64 // bytes sent before the batch going now
	staged   int
	stagedSz int64
}

// Progress is how a run goes, as people want to see it.
type Progress struct {
	Phase      string `json:"phase"` // looking, sending, waiting, finishing, restoring
	Files      int    `json:"files"`
	FilesTotal int    `json:"files_total"`
	Bytes      int64  `json:"bytes"`
	BytesTotal int64  `json:"bytes_total"`
	Until      int64  `json:"until,omitempty"` // waiting: when it goes on, in milliseconds
}

// What goes in one batch, and what is too big to be worth a copy on the server first.
const (
	stageFiles = 300
	stageBytes = 256 << 20
	stageMax   = 256 << 20
)

var defaultWaits = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute}

func (e *Engine) tell() {
	if e.Report != nil {
		e.Report(e.progress)
	}
}

// patient repeats work while the target says "too fast", waiting longer each time. A limit like that
// passes, and everything sent so far stays sent, so giving up at once would only lose time.
func (e *Engine) patient(ctx context.Context, work func() error) error {
	waits := e.Waits
	if waits == nil {
		waits = defaultWaits
	}
	for i := 0; ; i++ {
		err := work()
		if !limited(err) || i == len(waits) {
			return err
		}
		phase := e.progress.Phase
		e.progress.Phase = "waiting"
		e.progress.Until = e.Now().Add(waits[i]).UnixMilli()
		e.tell()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waits[i]):
		}
		e.progress.Phase, e.progress.Until = phase, 0
		e.tell()
	}
}

// room says how much the target can take, where it knows.
func (e *Engine) room(ctx context.Context) (int64, bool) {
	if s, ok := e.Target.(Spaced); ok {
		free, _, known := s.Space(ctx)
		return free, known
	}
	return 0, false
}

func (e *Engine) stager() Stager {
	if s, ok := e.Target.(Stager); ok && s.CanStage() {
		return s
	}
	return nil
}

func (e *Engine) flush(ctx context.Context, batch Stager) error {
	if batch == nil || e.staged == 0 {
		return nil
	}
	e.sentBase = e.progress.Bytes
	err := e.patient(ctx, func() error {
		return batch.Flush(ctx, func(n int64) {
			e.progress.Bytes = min(e.sentBase+n, e.sentBase+e.stagedSz)
			e.tell()
		})
	})
	if err != nil {
		return err
	}
	e.progress.Bytes = e.sentBase + e.stagedSz
	e.staged, e.stagedSz = 0, 0
	e.tell()
	return nil
}

func (e *Engine) blobPath(name string) string { return e.Repo + "/blobs/" + name[:2] + "/" + name }

// isBlobName reports whether a name is one Keys.blobName makes: paths are built from it.
func isBlobName(name string) bool {
	return len(name) == 64 && strings.Trim(name, "0123456789abcdef") == ""
}

// CreateRepo writes the settings of a new repository.
func CreateRepo(ctx context.Context, t Target, repo string, c Config) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return t.Put(ctx, repo+"/config", strings.NewReader(string(data)))
}

// verified fails at the end of a file whose content is not what the database
// says: it changed while being read. The next run gets it.
type verified struct {
	r    io.Reader
	h    hash.Hash
	want string
	err  error // what went wrong with the file, as opposed to with the target
}

var errChanged = errors.New("the file changed while being read")

func (v *verified) Read(p []byte) (int, error) {
	n, err := v.r.Read(p)
	v.h.Write(p[:n])
	if errors.Is(err, io.EOF) {
		if hex.EncodeToString(v.h.Sum(nil)) != v.want {
			v.err = errChanged
			return n, errChanged
		}
	} else if err != nil {
		v.err = err
	}
	return n, err
}

// Run backs up what the source has now. Files already on the target are not sent
// again, so a run that was cut off goes on where it stopped.
func (e *Engine) Run(ctx context.Context, src Source) (Result, error) {
	var res Result
	e.progress = Progress{Phase: "looking"}
	e.tell()
	entries, err := src.Entries(ctx)
	if err != nil {
		return res, err
	}
	var stored map[string]int64
	if err := e.patient(ctx, func() (err error) {
		stored, err = e.Target.List(ctx, e.Repo+"/blobs")
		return err
	}); err != nil {
		return res, fullError(err)
	}
	batch := e.stager()
	if batch != nil {
		batch.Drop() // what a run that was cut off left; before looking into the target, or it would be taken for that
		defer batch.Drop()
	}
	if err := e.lookInto(ctx, entries, stored, &res); err != nil {
		return res, fullError(err)
	}
	var need int64
	for _, entry := range entries {
		if entry.Dir || entry.Hash == "" {
			continue
		}
		blob, err := e.Keys.blobName(entry.Hash)
		if err != nil {
			return res, err
		}
		if size, ok := stored[e.blobPath(blob)]; !ok || size != SealedSize(entry.Size) {
			need += SealedSize(entry.Size)
			e.progress.FilesTotal++
		}
	}
	e.progress.BytesTotal = need
	if free, ok := e.room(ctx); ok && need > free {
		return res, tooBig(need, free)
	}
	e.progress.Phase = "sending"
	e.tell()
	snap := Snapshot{Time: e.Now().UnixMilli()}
	if err := e.patient(ctx, func() (err error) {
		snap.Before, err = e.Snapshots(ctx)
		return err
	}); err != nil {
		return res, fullError(err)
	}
	if strings.HasPrefix(e.Last, e.Repo+"/snapshots/") && !slices.Contains(snap.Before, e.Last) {
		snap.Before = append(snap.Before, e.Last)
	}
	most := int64(math.MaxInt64)
	if f, ok := e.Target.(*Folder); ok {
		most = mostOn(f.Dir)
	}
	// What the target did not take, though it still answers: asked for once more at the end, and then left out and told.
	// One file that is too large for it must not keep all others from ever being backed up.
	var later []Entry
	inARow := 0
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if entry.Dir {
			snap.Entries = append(snap.Entries, entry)
			continue
		}
		if entry.Hash == "" {
			res.Skipped++ // not hashed yet
			continue
		}
		blob, err := e.Keys.blobName(entry.Hash)
		if err != nil {
			return res, err
		}
		entry.Blob = blob
		if size, ok := stored[e.blobPath(blob)]; !ok || size != SealedSize(entry.Size) {
			if SealedSize(entry.Size) > most {
				res.untaken(entry.Path, syscall.EFBIG)
				continue
			}
			if err := e.store(ctx, src, entry, blob, batch); err != nil {
				if ctx.Err() != nil {
					return res, ctx.Err()
				}
				if isTargetError(err) {
					if inARow++; inARow > mostUntaken || !e.onlyThis(ctx, err) {
						return res, fullError(err)
					}
					later = append(later, entry)
					continue
				}
				res.Skipped++
				continue
			}
			inARow = 0
			stored[e.blobPath(blob)] = SealedSize(entry.Size)
			res.Uploaded++
			res.Bytes += entry.Size
			e.progress.Files++
			e.tell()
		}
		res.Files++
		snap.Entries = append(snap.Entries, entry)
		if e.staged >= stageFiles || e.stagedSz >= stageBytes { // with this one in the snapshot: it may be the one that is not taken
			if err := e.flushed(ctx, batch, stored, &snap, &later, &res); err != nil {
				return res, fullError(err)
			}
		}
	}
	// Before the snapshot: it must never name what is not there yet.
	if err := e.flushed(ctx, batch, stored, &snap, &later, &res); err != nil {
		return res, fullError(err)
	}
	for _, entry := range later {
		if size, ok := stored[e.blobPath(entry.Blob)]; !ok || size != SealedSize(entry.Size) {
			err := e.patient(ctx, func() error { return e.put(ctx, src, entry, entry.Blob) })
			switch {
			case ctx.Err() != nil:
				return res, ctx.Err()
			case isTargetError(err) && !e.onlyThis(ctx, err):
				return res, fullError(err)
			case isTargetError(err):
				res.untaken(entry.Path, err)
				continue
			case err != nil:
				res.Skipped++
				continue
			}
			stored[e.blobPath(entry.Blob)] = SealedSize(entry.Size)
			res.Uploaded++
			res.Bytes += entry.Size
			e.progress.Files++
			e.tell()
		}
		res.Files++
		snap.Entries = append(snap.Entries, entry)
	}
	e.progress.Phase = "finishing"
	e.tell()
	if snap.Extra, err = src.Extra(ctx); err != nil {
		return res, err
	}
	name := ""
	for at, asked := e.Now().UTC(), 0; ; at = at.Add(time.Millisecond) { // a clock put back says a time twice
		name = e.Repo + "/snapshots/" + at.Format("20060102T150405.000Z")
		if slices.Contains(snap.Before, name) {
			continue
		}
		if !e.has(ctx, name) { // nor is the list taken at its word: what is put there takes the place of what was
			break
		}
		if asked++; asked == 100 {
			return res, errors.New("the backup place says that it holds every name it is asked for")
		}
	}
	data, err := e.Keys.sealJSON(snap, name)
	if err != nil {
		return res, err
	}
	if err := e.patient(ctx, func() error { return e.Target.Put(ctx, name, strings.NewReader(string(data))) }); err != nil {
		return res, fullError(err)
	}
	res.Snapshot, e.Last = name, name
	if e.Wrote != nil {
		if err := e.Wrote(name); err != nil {
			return res, nil // the backup is made, and the next run tidies up
		}
	}
	return res, fullError(e.patient(ctx, func() error { return e.prune(ctx, name) }))
}

// has says whether the place gives anything under that name. One that lets nothing be read just now says no; a backup goes on there, and in a folder
// none takes the place of another (Folder.Put).
func (e *Engine) has(ctx context.Context, name string) bool {
	r, err := e.Target.Get(ctx, name)
	if err != nil {
		return false
	}
	defer r.Close()
	n, _ := io.ReadFull(r, make([]byte, 1))
	return n > 0
}

// mostUntaken is how many files a target may refuse, one after the other or of one batch, before that is about the
// target and not about them.
const mostUntaken = 10

// onlyThis reports whether a failure of the target is about one file only: there is room, nothing is too fast, and
// the target still answers.
func (e *Engine) onlyThis(ctx context.Context, err error) bool {
	return !limited(err) && !errors.Is(fullError(err), ErrTargetFull) && e.there(ctx, e.Repo+"/config") == nil
}

// flushed sends the batch. When that fails for some files only, those are taken out of the snapshot again and put with
// the ones for later.
func (e *Engine) flushed(ctx context.Context, batch Stager, stored map[string]int64, snap *Snapshot, later *[]Entry, res *Result) error {
	err := e.flush(ctx, batch)
	if err == nil || ctx.Err() != nil || !e.onlyThis(ctx, err) {
		return err
	}
	have, lerr := e.Target.List(ctx, e.Repo+"/blobs")
	if lerr != nil {
		return err
	}
	lost := map[string]int64{} // with the size of the file
	for _, entry := range snap.Entries {
		if !entry.Dir && have[e.blobPath(entry.Blob)] != SealedSize(entry.Size) {
			lost[e.blobPath(entry.Blob)] = entry.Size
		}
	}
	if len(lost) > mostUntaken {
		return err
	}
	snap.Entries = slices.DeleteFunc(snap.Entries, func(entry Entry) bool {
		if entry.Dir {
			return false
		}
		if _, gone := lost[e.blobPath(entry.Blob)]; !gone {
			return false
		}
		*later = append(*later, entry)
		res.Files--
		return true
	})
	for name, size := range lost {
		delete(stored, name)
		res.Uploaded--
		res.Bytes -= size
		e.progress.Files--
	}
	batch.Drop()
	e.staged, e.stagedSz = 0, 0
	return nil
}

// How much of what the target says it has is read back in each run, to see that it really has it.
var lookFiles = 20

const (
	lookBytes    = 16 << 20 // of one file, from its beginning
	lookAllFiles = 1000     // when some are damaged: more are looked into then
	lookAllBytes = 1 << 30
	lookLargest  = 4 << 30 // of a plain copy, where only the whole file can be compared: more would hold up the night
)

// lookInto reads back some files, by chance, of those the target says it has (ADR 0125). A cloud or a disk that lost
// or spoilt things goes on saying that they are there, and nobody would hear of it before the day they are needed.
// What is damaged is taken out of stored, so that this run sends it again. Where some are damaged there may be more:
// it goes on with twice as many until all of them are whole.
func (e *Engine) lookInto(ctx context.Context, entries []Entry, stored map[string]int64, res *Result) error {
	there := map[string]Entry{}
	for _, entry := range entries {
		if entry.Dir || entry.Hash == "" {
			continue
		}
		blob, err := e.Keys.blobName(entry.Hash)
		if err != nil {
			return err
		}
		if size, ok := stored[e.blobPath(blob)]; ok && size == SealedSize(entry.Size) {
			there[e.blobPath(blob)] = entry
		}
	}
	names := slices.Collect(maps.Keys(there))
	rand.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	names = names[:min(len(names), lookAllFiles)]
	var read int64
	for round := lookFiles; len(names) > 0; round *= 2 {
		found := 0
		for _, name := range names[:min(round, len(names))] {
			if read >= lookAllBytes {
				return nil
			}
			entry := there[name]
			read += min(entry.Size, lookBytes)
			err := e.whole(ctx, name, entry)
			if err != nil && !limited(err) {
				err = e.whole(ctx, name, entry) // a line that broke once does not make it damaged
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err == nil {
				continue
			}
			if limited(err) {
				return nil // too much was asked for already: the files to send come first
			}
			// The file, or the target? A disk pulled out just now has lost nothing.
			if err := e.there(ctx, e.Repo+"/config"); err != nil {
				return err
			}
			found++
			if !errors.Is(err, ErrDamaged) && !errors.Is(err, os.ErrNotExist) {
				res.Refused++ // it may be whole
				continue
			}
			// Away with it first: some clouds know no dates, and one of the same size would not be sent over it.
			if err := e.Target.Delete(ctx, name); err != nil && !errors.Is(err, os.ErrNotExist) && !notThere(err) {
				return err
			}
			delete(stored, name)
			res.Damaged++
		}
		names = names[min(round, len(names)):]
		if found == 0 {
			break
		}
	}
	return nil
}

var errEnough = errors.New("enough of it was read")

// whole reads a file back, or the beginning of a large one, and fails if it is not what was sent.
func (e *Engine) whole(ctx context.Context, name string, entry Entry) error {
	r, err := e.Target.Get(ctx, name)
	if err != nil {
		return err
	}
	defer r.Close()
	h := e.NewHash()
	err = e.Keys.open(&upTo{h, lookBytes}, r, name)
	if errors.Is(err, errEnough) {
		return nil // each piece was checked before it came here
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != entry.Hash {
		err = ErrDamaged
	}
	return err
}

type upTo struct {
	w    io.Writer
	left int64
}

func (u *upTo) Write(p []byte) (int, error) {
	if u.left -= int64(len(p)); u.left < 0 {
		return 0, errEnough
	}
	return u.w.Write(p)
}

// store puts one file in the batch, or sends it by itself if it is big: a copy of that on the
// server would cost more than the requests it saves.
func (e *Engine) store(ctx context.Context, src Source, entry Entry, blob string, batch Stager) error {
	size := SealedSize(entry.Size)
	if batch != nil && size <= stageMax {
		if err := e.send(ctx, src, entry, blob, batch.Stage); err != nil {
			return err
		}
		e.staged++
		e.stagedSz += size
		return nil
	}
	err := e.patient(ctx, func() error { return e.put(ctx, src, entry, blob) })
	if err == nil {
		e.progress.Bytes += size
	}
	return err
}

// targetError marks failures of the target, which end a run: unlike a file
// that cannot be read, there is no point in going on with the next one.
type targetError struct{ error }

func (t targetError) Unwrap() error { return t.error }

func isTargetError(err error) bool {
	var t targetError
	return errors.As(err, &t)
}

// put sends one file by itself. Where the file could not be read to its end, a target may have kept the part it got: that goes
// away again, but not what is whole there by its size. It was there before then, and an older snapshot can need it.
func (e *Engine) put(ctx context.Context, src Source, entry Entry, blob string) error {
	err := e.send(ctx, src, entry, blob, e.Target.Put)
	if err == nil || isTargetError(err) {
		return err
	}
	ctx, name := context.WithoutCancel(ctx), e.blobPath(blob)
	if there, lerr := e.Target.List(ctx, path.Dir(name)); lerr == nil {
		if size, ok := there[name]; ok && size != SealedSize(entry.Size) {
			e.Target.Delete(ctx, name)
		}
	}
	return err
}

func (e *Engine) send(ctx context.Context, src Source, entry Entry, blob string, put func(context.Context, string, io.Reader) error) error {
	f, err := src.Open(ctx, entry)
	if err != nil {
		return err
	}
	defer f.Close()
	pr, pw := io.Pipe()
	source := &verified{r: f, h: e.NewHash(), want: entry.Hash}
	done := make(chan struct{})
	go func() {
		pw.CloseWithError(e.Keys.seal(pw, source, e.blobPath(blob)))
		close(done)
	}()
	err = put(ctx, e.blobPath(blob), pr)
	pr.CloseWithError(err)
	<-done
	switch {
	case source.err != nil:
		return source.err // the file, not the target
	case err != nil:
		return targetError{err}
	}
	return nil
}

// Snapshots lists a repository's snapshots, oldest first.
func (e *Engine) Snapshots(ctx context.Context) ([]string, error) {
	found, err := e.Target.List(ctx, e.Repo+"/snapshots")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(found))
	for n := range found {
		names = append(names, n)
	}
	slices.Sort(names)
	return names, nil
}

func (e *Engine) load(ctx context.Context, name string) (Snapshot, error) {
	if !strings.HasPrefix(name, e.Repo+"/snapshots/") { // a file that was backed up can look like one
		return Snapshot{}, fmt.Errorf("%q is not a snapshot of this backup", name)
	}
	r, err := e.Target.Get(ctx, name)
	if err != nil {
		return Snapshot{}, err
	}
	defer r.Close()
	var s Snapshot
	if err := e.Keys.openJSON(r, name, &s); err != nil {
		return s, err
	}
	// Whoever has the passphrase could have written this one: its names are checked before any is used.
	for _, entry := range s.Entries {
		if !entry.Dir && !isBlobName(entry.Blob) {
			return s, fmt.Errorf("%w: a file without a proper name on the backup place", ErrDamaged)
		}
		if entry.Size < 0 {
			return s, fmt.Errorf("%w: a file smaller than nothing", ErrDamaged)
		}
	}
	return s, nil
}

// prune removes old snapshots, and blobs only they needed. It deletes nothing if
// any kept snapshot cannot be read: an unknown list of what is needed must not
// decide what goes. The snapshot just written stays whatever the names of the others
// say: with a clock that was ahead for a while, it is the oldest of them.
func (e *Engine) prune(ctx context.Context, written string) error {
	names, err := e.Snapshots(ctx)
	if err != nil {
		return err
	}
	if len(names) <= Keep || !slices.Contains(names, written) { // a listing that does not know it yet knows too little
		return nil
	}
	old, kept := names[:len(names)-Keep], names[len(names)-Keep:]
	if i := slices.Index(old, written); i >= 0 {
		old, kept = slices.Delete(slices.Clone(old), i, i+1), append(slices.Clone(kept), written)
	}
	needed, asked := map[string]bool{}, map[string]bool{}
	for _, name := range names {
		asked[name] = true
	}
	oldest := slices.Min(kept)
	for i := 0; i < len(kept); i++ {
		s, err := e.load(ctx, kept[i])
		if errors.Is(err, os.ErrNotExist) && !slices.Contains(names, kept[i]) {
			continue // it is not listed because it is gone
		}
		if err != nil {
			return fmt.Errorf("keeping everything: snapshot %s: %w", path.Base(kept[i]), err)
		}
		for _, entry := range s.Entries {
			if entry.Blob != "" {
				needed[e.blobPath(entry.Blob)] = true
			}
		}
		for _, name := range s.Before { // known from then, and not listed now: asked for by its name
			if !asked[name] && name > oldest {
				asked[name] = true
				kept = append(kept, name)
			}
		}
	}
	for _, name := range old {
		if err := e.Target.Delete(ctx, name); err != nil {
			return err
		}
	}
	blobs, err := e.Target.List(ctx, e.Repo+"/blobs")
	if err != nil {
		return err
	}
	for name := range blobs {
		if !needed[name] {
			if err := e.Target.Delete(ctx, name); err != nil {
				return err
			}
		}
	}
	return nil
}

// Missed says which files a restore could not bring back. All others are there and whole.
type Missed struct {
	Files []string // as the snapshot names them
	why   error    // what was wrong with the first
}

func (m *Missed) Error() string {
	why := "missing"
	if !errors.Is(m.why, os.ErrNotExist) {
		why = m.why.Error()
	}
	return fmt.Sprintf("%s could not be brought back; the first: %s: %s", m.Count(), m.Files[0], why)
}

// Count is how many, in words.
func (m *Missed) Count() string {
	if len(m.Files) == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", len(m.Files))
}

func (m *Missed) Unwrap() error { return m.why }

func (m *Missed) add(path string, why error) {
	if len(m.Files) == 0 {
		m.why = why
	}
	m.Files = append(m.Files, path)
}

// WriteList puts the names of the files that did not come back into a text file beside those that did, and answers with
// its name. It takes no file's place.
func (m *Missed) WriteList(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	for i := 1; ; i++ {
		name := "Not brought back.txt"
		if i > 1 {
			name = fmt.Sprintf("Not brought back (%d).txt", i)
		}
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
		if errors.Is(err, os.ErrExist) && i < 1000 {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = fmt.Fprintf(f, "Damaged or missing at the backup place, so not brought back: %s\n\n%s\n", m.Count(), strings.Join(m.Files, "\n"))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return name, err
	}
}

// localError is what went wrong where a restore writes to. The next file would meet the same.
type localError struct{ error }

func (l localError) Unwrap() error { return l.error }

func isLocalError(err error) bool {
	var l localError
	return errors.As(err, &l)
}

// oddName reports whether only this name is wrong for the disk written to, such as "a:b" on one from Windows.
func oddName(err error) bool {
	return errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, syscall.EILSEQ)
}

// newest is the snapshot a restore takes when none is named: not one from the days a clock was ahead, if there is another.
func (e *Engine) newest(names []string) string {
	for _, name := range slices.Backward(names) {
		if snapshotTime(name) <= e.Now().Add(24*time.Hour).UnixMilli() {
			return name
		}
	}
	return names[len(names)-1]
}

// Restore writes a snapshot into an empty folder, the newest if name is
// empty. Every file is checked against its hash. It returns the snapshot, and with
// it a *Missed when some files were damaged or gone: one bad file must not cost
// the others.
func (e *Engine) Restore(ctx context.Context, name, dest string) (Snapshot, error) {
	if entries, err := os.ReadDir(dest); err != nil {
		return Snapshot{}, err
	} else if len(entries) > 0 {
		return Snapshot{}, fmt.Errorf("%s is not empty", dest)
	}
	if name == "" {
		names, err := e.Snapshots(ctx)
		if err != nil {
			return Snapshot{}, err
		}
		if len(names) == 0 {
			return Snapshot{}, errors.New("this backup has no snapshots")
		}
		name = e.newest(names)
	}
	s, err := e.load(ctx, name)
	if err != nil {
		return Snapshot{}, err
	}
	e.progress = Progress{Phase: "restoring"}
	for _, entry := range s.Entries {
		if !filepath.IsLocal(filepath.FromSlash(entry.Path)) {
			return s, fmt.Errorf("%w: path %q", ErrDamaged, entry.Path)
		}
		if !entry.Dir && entry.Blob != "" {
			e.progress.FilesTotal++
			e.progress.BytesTotal += entry.Size
		}
	}
	if e.Room != nil {
		if err := e.Room(e.progress.BytesTotal); err != nil {
			return s, err
		}
	}
	e.tell()
	root, err := os.OpenRoot(dest)
	if err != nil {
		return Snapshot{}, err
	}
	defer root.Close()
	fetch, _ := e.Target.(Fetcher)
	if fetch != nil && !fetch.CanStage() {
		fetch = nil
	}
	if fetch != nil {
		defer fetch.Drop()
	}
	fetched := map[string]bool{}
	var missed Missed
	inARow := 0 // files that did not come, one after the other
	for i, entry := range s.Entries {
		if err := ctx.Err(); err != nil {
			return s, err
		}
		rel := filepath.FromSlash(entry.Path)
		dir := rel
		if !entry.Dir {
			dir = filepath.Dir(rel)
		}
		if err := root.MkdirAll(dir, 0o750); oddName(err) {
			missed.add(entry.Path, err)
			continue
		} else if err != nil {
			return s, err
		}
		if entry.Dir {
			continue
		}
		if fetch != nil && !fetched[e.blobPath(entry.Blob)] {
			if err := e.fetchAhead(ctx, fetch, s.Entries[i:], fetched); limited(err) {
				return s, err
			} // what else went wrong shows with the files themselves: they are asked for one by one
		}
		get := func() error { return e.restoreFile(ctx, root, rel, entry) }
		err := e.patient(ctx, get)
		if err != nil && !oddName(err) && !isLocalError(err) && !limited(err) && ctx.Err() == nil {
			// The file, or the place? A disk that was pulled out is one problem and not thousands of lost files.
			if inARow++; inARow == 1 || inARow%25 == 0 {
				if gone := e.there(ctx, name); gone != nil {
					return s, fmt.Errorf("%s: %w", entry.Path, gone)
				}
			}
			if fetch != nil {
				fetch.Forget(e.blobPath(entry.Blob))
			}
			err = e.patient(ctx, get) // a line that broke once does not make a file lost
		}
		switch {
		case err == nil:
			inARow = 0
		case ctx.Err() != nil:
			return s, ctx.Err()
		case !oddName(err) && (isLocalError(err) || limited(err)):
			return s, fmt.Errorf("%s: %w", entry.Path, err)
		default:
			missed.add(entry.Path, err)
			continue
		}
		e.progress.Files++
		e.progress.Bytes += entry.Size
		e.tell()
	}
	if len(missed.Files) == 0 {
		return s, nil
	}
	if inARow > 0 {
		if gone := e.there(ctx, name); gone != nil {
			return s, gone
		}
	}
	return s, &missed
}

// there fails when the target does not give this object any more, which it must have.
func (e *Engine) there(ctx context.Context, name string) error {
	return e.patient(ctx, func() error {
		r, err := e.Target.Get(ctx, name)
		if err != nil {
			return err
		}
		defer r.Close()
		_, err = io.ReadFull(r, make([]byte, len(magic)))
		return err
	})
}

// fetchAhead brings the next files down together, for the same reason they go up together.
func (e *Engine) fetchAhead(ctx context.Context, fetch Fetcher, next []Entry, fetched map[string]bool) error {
	fetch.Drop()
	clear(fetched)
	var names []string
	var size int64
	for _, entry := range next {
		if entry.Dir || entry.Blob == "" {
			continue
		}
		sealed := SealedSize(entry.Size)
		if len(names) > 0 && (len(names) >= stageFiles || size+sealed > stageBytes) {
			break
		}
		name := e.blobPath(entry.Blob)
		if !fetched[name] {
			names = append(names, name)
			fetched[name] = true
			size += sealed
		}
	}
	return e.patient(ctx, func() error { return fetch.Fetch(ctx, names, size) })
}

func (e *Engine) restoreFile(ctx context.Context, root *os.Root, rel string, entry Entry) error {
	r, err := e.Target.Get(ctx, e.blobPath(entry.Blob))
	if err != nil {
		return err
	}
	defer r.Close()
	f, err := root.Create(rel)
	if err != nil {
		return localError{err}
	}
	h := e.NewHash()
	out := &measured{w: io.MultiWriter(f, h), left: entry.Size, more: e.beyond}
	err = e.Keys.open(out, r, e.blobPath(entry.Blob))
	if out.err != nil {
		err = localError{out.err}
	}
	if cerr := f.Close(); err == nil && cerr != nil {
		err = localError{cerr}
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != entry.Hash {
		err = ErrDamaged
	}
	if err != nil {
		root.Remove(rel) // never leave a part that looks like the file
		return err
	}
	t := time.UnixMilli(entry.Mtime)
	if err := root.Chtimes(rel, t, t); err != nil {
		return localError{err}
	}
	return nil
}

// measured lets a file be larger than its snapshot said only when there is room for that too.
type measured struct {
	w    io.Writer
	left int64
	more func(bytes int64) error
	err  error // what went wrong here, as opposed to with what is read
}

func (m *measured) Write(p []byte) (int, error) {
	if m.left -= int64(len(p)); m.left < 0 {
		if m.err = m.more(-m.left); m.err != nil {
			return 0, m.err
		}
		m.left = 0
	}
	n, err := m.w.Write(p)
	m.err = err
	return n, err
}

// beyond asks for room for what comes on top of what the snapshot said.
func (e *Engine) beyond(bytes int64) error {
	e.progress.BytesTotal += bytes
	if e.Room == nil {
		return nil
	}
	return e.Room(e.progress.BytesTotal)
}

// mostRepos is how many backups one place may hold to be searched with a passphrase: each costs a moment to
// try. One is made whenever somebody turns a backup on.
const mostRepos = 1000

// trying lets one passphrase be tried at a time: each takes 64 MB while it lasts.
var trying = make(chan struct{}, 1)

// takeTurn waits for it. The one who took it receives from trying when done.
func takeTurn(ctx context.Context) error {
	select {
	case trying <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// FindRepo finds the repository a passphrase opens, for restoring when
// nothing but the target and the passphrase is left.
func FindRepo(ctx context.Context, t Target, passphrase string) (string, Keys, error) {
	all, err := t.List(ctx, "")
	if err != nil {
		return "", Keys{}, err
	}
	var repos []string
	for name := range all {
		if repo, ok := strings.CutSuffix(strings.TrimPrefix(name, "/"), "/config"); ok && !strings.Contains(repo, "/") {
			repos = append(repos, repo)
		}
	}
	if len(repos) > mostRepos {
		return "", Keys{}, fmt.Errorf("this place holds %d backups; more than %d cannot be searched", len(repos), mostRepos)
	}
	for _, repo := range repos {
		if err := ctx.Err(); err != nil {
			return "", Keys{}, err
		}
		r, err := t.Get(ctx, repo+"/config")
		if err != nil {
			return "", Keys{}, err
		}
		var c Config
		err = json.NewDecoder(io.LimitReader(r, 4096)).Decode(&c)
		r.Close()
		if err != nil {
			continue
		}
		if err := takeTurn(ctx); err != nil {
			return "", Keys{}, err
		}
		keys, err := c.Open(passphrase)
		<-trying
		if err == nil {
			return repo, keys, nil
		}
	}
	return "", Keys{}, ErrWrongKey
}
