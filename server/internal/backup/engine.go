package backup

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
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
}

// Result says how a run went.
type Result struct {
	Files    int   // in the snapshot
	Uploaded int   // sent this time
	Bytes    int64 // sent this time, before encryption
	Skipped  int   // could not be read now; the next run tries again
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
	batch := e.stager()
	if batch != nil {
		batch.Drop() // what a run that was cut off left
		defer batch.Drop()
	}
	e.progress.Phase = "sending"
	e.tell()
	snap := Snapshot{Time: e.Now().UnixMilli()}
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
			if err := e.store(ctx, src, entry, blob, batch); err != nil {
				if ctx.Err() != nil {
					return res, ctx.Err()
				}
				if isTargetError(err) {
					return res, fullError(err)
				}
				res.Skipped++
				continue
			}
			stored[e.blobPath(blob)] = SealedSize(entry.Size)
			res.Uploaded++
			res.Bytes += entry.Size
			e.progress.Files++
			e.tell()
			if e.staged >= stageFiles || e.stagedSz >= stageBytes {
				if err := e.flush(ctx, batch); err != nil {
					return res, fullError(err)
				}
			}
		}
		res.Files++
		snap.Entries = append(snap.Entries, entry)
	}
	// Before the snapshot: it must never name what is not there yet.
	if err := e.flush(ctx, batch); err != nil {
		return res, fullError(err)
	}
	e.progress.Phase = "finishing"
	e.tell()
	if snap.Extra, err = src.Extra(ctx); err != nil {
		return res, err
	}
	name := e.Repo + "/snapshots/" + e.Now().UTC().Format("20060102T150405.000Z")
	data, err := e.Keys.sealJSON(snap, name)
	if err != nil {
		return res, err
	}
	if err := e.patient(ctx, func() error { return e.Target.Put(ctx, name, strings.NewReader(string(data))) }); err != nil {
		return res, fullError(err)
	}
	return res, fullError(e.patient(ctx, func() error { return e.prune(ctx) }))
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
	err := e.patient(ctx, func() error { return e.send(ctx, src, entry, blob, e.Target.Put) })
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
// decide what goes.
func (e *Engine) prune(ctx context.Context) error {
	names, err := e.Snapshots(ctx)
	if err != nil {
		return err
	}
	if len(names) <= Keep {
		return nil
	}
	old, kept := names[:len(names)-Keep], names[len(names)-Keep:]
	needed := map[string]bool{}
	for _, name := range kept {
		s, err := e.load(ctx, name)
		if err != nil {
			return fmt.Errorf("keeping everything: snapshot %s: %w", path.Base(name), err)
		}
		for _, entry := range s.Entries {
			if entry.Blob != "" {
				needed[e.blobPath(entry.Blob)] = true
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

// Restore writes a snapshot into an empty folder, the newest if name is
// empty. Every file is checked against its hash. It returns the snapshot.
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
		name = names[len(names)-1]
	}
	s, err := e.load(ctx, name)
	if err != nil {
		return Snapshot{}, err
	}
	e.progress = Progress{Phase: "restoring"}
	for _, entry := range s.Entries {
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
	for i, entry := range s.Entries {
		if err := ctx.Err(); err != nil {
			return s, err
		}
		rel := filepath.FromSlash(entry.Path)
		if !filepath.IsLocal(rel) {
			return s, fmt.Errorf("%w: path %q", ErrDamaged, entry.Path)
		}
		if entry.Dir {
			if err := root.MkdirAll(rel, 0o750); err != nil {
				return s, err
			}
			continue
		}
		if err := root.MkdirAll(filepath.Dir(rel), 0o750); err != nil {
			return s, err
		}
		if fetch != nil && !fetched[e.blobPath(entry.Blob)] {
			if err := e.fetchAhead(ctx, fetch, s.Entries[i:], fetched); err != nil {
				return s, err
			}
		}
		err := e.patient(ctx, func() error { return e.restoreFile(ctx, root, rel, entry) })
		if err != nil {
			return s, fmt.Errorf("%s: %w", entry.Path, err)
		}
		e.progress.Files++
		e.progress.Bytes += entry.Size
		e.tell()
	}
	return s, nil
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
	return e.patient(ctx, func() error { return fetch.Fetch(ctx, names) })
}

func (e *Engine) restoreFile(ctx context.Context, root *os.Root, rel string, entry Entry) error {
	r, err := e.Target.Get(ctx, e.blobPath(entry.Blob))
	if err != nil {
		return err
	}
	defer r.Close()
	f, err := root.Create(rel)
	if err != nil {
		return err
	}
	h := e.NewHash()
	err = e.Keys.open(&measured{w: io.MultiWriter(f, h), left: entry.Size, more: e.beyond}, r, e.blobPath(entry.Blob))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != entry.Hash {
		err = ErrDamaged
	}
	if err != nil {
		root.Remove(rel) // never leave a part that looks like the file
		return err
	}
	t := time.UnixMilli(entry.Mtime)
	return root.Chtimes(rel, t, t)
}

// measured lets a file be larger than its snapshot said only when there is room for that too.
type measured struct {
	w    io.Writer
	left int64
	more func(bytes int64) error
}

func (m *measured) Write(p []byte) (int, error) {
	if m.left -= int64(len(p)); m.left < 0 {
		if err := m.more(-m.left); err != nil {
			return 0, err
		}
		m.left = 0
	}
	return m.w.Write(p)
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
