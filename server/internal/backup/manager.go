package backup

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
)

// jobReset: a job made again for a place starts afresh, as the REPLACE it took the place of did (ADR 0040).
const jobReset = `repo = excluded.repo, key = excluded.key, folders = NULL, last_run_at = NULL, last_ok_at = NULL,
	last_error = NULL, last_files = NULL, last_sent = NULL, last_skipped = NULL, last_snapshot = NULL`

// DefaultHour is when backups run each night unless the administrator chose another hour (K1040):
// the server's own time, when nobody is using it.
const DefaultHour = 3

// Slot is the latest start of the nightly run at hour, at or before now.
func Slot(now time.Time, hour int) time.Time {
	s := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	if s.After(now) {
		s = s.AddDate(0, 0, -1)
	}
	return s
}

// Hour is when the nightly run starts, 0 to 23: the administrator's choice in server_settings.
func (m *Manager) Hour(ctx context.Context) int {
	var v string
	if m.DB.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'backup_hour'`).Scan(&v) == nil {
		if h, err := strconv.Atoi(v); err == nil && h >= 0 && h < 24 {
			return h
		}
	}
	return DefaultHour
}

// SetHour chooses when the nightly run starts.
func (m *Manager) SetHour(ctx context.Context, hour int) error {
	if hour < 0 || hour > 23 {
		return ErrBadHour
	}
	_, err := m.DB.ExecContext(ctx, `INSERT INTO server_settings (key, value) VALUES ('backup_hour', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, strconv.Itoa(hour))
	return err
}

// ErrBadHour: an hour of the day is 0 to 23.
var ErrBadHour = errors.New("an hour from 0 to 23")

// ErrNoSuchTarget means the server has no target of that name.
var ErrNoSuchTarget = errors.New("no such backup target")

// ErrShortPassphrase means the passphrase is too short.
var ErrShortPassphrase = errors.New("the backup passphrase must be at least 10 characters")

// ErrLongPassphrase means the passphrase is longer than is worth working on.
var ErrLongPassphrase = errors.New("the backup passphrase is too long")

const mostPassphrase = 1024 // bytes, as for passwords

// ErrNotEnabled means the user has not turned backup on.
var ErrNotEnabled = errors.New("backup is not turned on")

// ErrRepoGone means the place answers, and the backup is no longer on it.
var ErrRepoGone = errors.New("this backup is no longer on the place: it may have been deleted there. Turn it off and on again to start a new one")

// ErrBusy means something already runs at that place.
var ErrBusy = errors.New("something is already running at this place; wait for it or stop it")

// Stopped is what a run someone stopped leaves as its last word.
const Stopped = "Stopped. The next run goes on from where it stopped."

// RetryAfter is how soon a run that failed comes back.
const RetryAfter = time.Hour

const plainPrefix = "plain:"

// folderOf returns the folder of a target that is one.
func folderOf(spec string) (string, bool) {
	if strings.HasPrefix(spec, "rclone:") {
		return "", false
	}
	return filepath.Clean(spec), filepath.IsAbs(spec)
}

// withoutItsDisk is a variable so tests can say that a disk is away.
var withoutItsDisk = config.WithoutItsDisk

func emptyOrMissing(dir string) bool {
	list, err := os.ReadDir(dir)
	return err != nil || len(list) == 0
}

// Place is somewhere a user can send a backup, with what they have going on there.
type Place struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"` // folder: a plain copy can be chosen; cloud: always encrypted
	FreeBytes  *int64 `json:"free_bytes"`
	TotalBytes *int64 `json:"total_bytes"`
	// Progress is set while something runs here.
	Progress *Progress `json:"progress,omitempty"`
	// Said is how the last restore ended, or what the last run found. Note is the same in English, as one text.
	Said   []Said `json:"said,omitempty"`
	Note   string `json:"note,omitempty"`
	Backup *Job   `json:"backup"` // nil: not turned on here
}

// Said is a sentence for the person: a text the apps translate, and what goes into its {places}.
type Said struct {
	Text string            `json:"text"`
	With map[string]string `json:"with,omitempty"`
}

func (s Said) String() string {
	var pairs []string
	for k, v := range s.With {
		pairs = append(pairs, "{"+k+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(s.Text)
}

// The sentences. web/src/lib/i18n/server.ts names them too, so that they get translated.
const (
	saidBack     = "Brought back into “{folder}”."
	saidStopped  = "Stopped. What came back so far is in “{folder}”."
	saidMissing  = "Damaged or missing at the backup place, and not brought back: {n}."
	saidList     = "“{file}” in that folder says which."
	saidDamaged  = "Damaged or missing at this place, and sent again: {n}. KeptBox reads some files back each time to see that they are whole."
	saidRefused  = "This place did not give out some files that KeptBox wanted to check: {n}."
	saidUntaken  = "Not backed up, because this place does not take them: {n}. The first is “{name}”."
	saidTooLarge = "It is too large for this disk."
	saidOddName  = "This disk does not take such a name."
)

// inEnglish puts sentences together.
func inEnglish(said []Said) string {
	all := make([]string, len(said))
	for i, s := range said {
		all[i] = s.String()
	}
	return strings.Join(all, " ")
}

// Job is one person's backup to one place.
type Job struct {
	Plain     bool     `json:"plain"`
	Folders   []string `json:"folders"` // empty means everything
	LastRunAt *int64   `json:"last_run_at"`
	LastOkAt  *int64   `json:"last_ok_at"`
	LastError *string  `json:"last_error"`
	Files     *int64   `json:"files"`
	Sent      *int64   `json:"sent"`
	Skipped   *int64   `json:"skipped"`
}

// Status is what a user sees of their backups.
type Status struct {
	Places []Place `json:"places"`
	Hour   int     `json:"hour"` // the nightly run's hour, server time (K1040)
	Next   int64   `json:"next"` // when the next nightly run starts
}

// SnapshotInfo is a moment that can be brought back.
type SnapshotInfo struct {
	Name string `json:"name"`
	Time int64  `json:"time"`
}

type task struct {
	cancel   context.CancelFunc
	progress Progress
}

type roomKnown struct {
	free, total int64
	ok          bool
	at          time.Time
}

// Manager runs the backups of all users, one at a time.
type Manager struct {
	DB      *sql.DB
	Specs   map[string]string // target name to spec, from the server's settings
	Names   []string
	Fixed   []string // the names from the server's settings, which the web app cannot remove
	Source  func(userID string, folders []string) Source
	NewHash func() hash.Hash
	Log     *slog.Logger
	Now     func() time.Time
	// Settled says whether the server's clock can be believed. While it cannot, nothing goes for its age. Nil: it can.
	Settled func() bool
	// Staging is a folder for sending to clouds in batches.
	Staging string
	// RestoreFolder makes the folder a restore goes into, and Restored says it is done.
	RestoreFolder func(ctx context.Context, userID, name string) (path, shown string, err error)
	Restored      func(userID string)
	// Room says whether a restore of that size fits into the person's files.
	Room func(ctx context.Context, userID string, need int64) error

	placesMu sync.RWMutex // Specs and Names change when a place is added in the web app

	mu    sync.Mutex
	tasks map[string]*task
	notes map[string][]Said
	room  map[string]roomKnown
	ask   map[string]*sync.Mutex // one asks a place for its room, the others wait for that answer
	slot  chan struct{}
	once  sync.Once

	claiming sync.Mutex // the folders of plain copies: whose is whose
	turning  sync.Map   // by person and place: one turning on or off at a time, else two leave a backup nobody has
}

func key(userID, target string) string { return userID + "\x00" + target }

func (m *Manager) spec(name string) (string, bool) {
	m.placesMu.RLock()
	defer m.placesMu.RUnlock()
	s, ok := m.Specs[name]
	return s, ok
}

// Spec returns where a target is.
func (m *Manager) Spec(name string) (string, bool) { return m.spec(name) }

// TargetNames lists the places users can choose.
func (m *Manager) TargetNames() []string {
	m.placesMu.RLock()
	defer m.placesMu.RUnlock()
	return append([]string{}, m.Names...)
}

// AddPlace offers a new target to users.
func (m *Manager) AddPlace(name, spec string) {
	m.placesMu.Lock()
	defer m.placesMu.Unlock()
	m.Specs[name] = spec
	m.Names = append(m.Names, name)
}

// RemovePlace stops offering a target.
func (m *Manager) RemovePlace(name string) {
	m.placesMu.Lock()
	defer m.placesMu.Unlock()
	delete(m.Specs, name)
	m.Names = slices.DeleteFunc(m.Names, func(n string) bool { return n == name })
}

func (m *Manager) init() {
	m.once.Do(func() {
		m.tasks = map[string]*task{}
		m.notes = map[string][]Said{}
		m.room = map[string]roomKnown{}
		m.ask = map[string]*sync.Mutex{}
		m.slot = make(chan struct{}, 1)
		if m.Now == nil {
			m.Now = time.Now
		}
	})
}

// open gives the target of a place, ready to send in batches.
func (m *Manager) open(spec string) (Target, error) {
	t, err := Open(spec)
	if err != nil {
		return nil, err
	}
	if r, ok := t.(*Rclone); ok {
		r.Staging = m.Staging
	}
	return t, nil
}

// roomOf asks a place how much room it has. A cloud takes a moment to answer, and the page asks
// often, so the answer is kept a while.
func (m *Manager) roomOf(ctx context.Context, name, spec string) roomKnown {
	recent := func() (roomKnown, bool) {
		m.mu.Lock()
		defer m.mu.Unlock()
		known, ok := m.room[name]
		return known, ok && m.Now().Sub(known.at) < 5*time.Minute
	}
	if known, ok := recent(); ok {
		return known
	}
	m.mu.Lock()
	asking := m.ask[name]
	if asking == nil {
		asking = &sync.Mutex{}
		m.ask[name] = asking
	}
	m.mu.Unlock()
	asking.Lock()
	defer asking.Unlock()
	if known, ok := recent(); ok {
		return known
	}
	known := roomKnown{at: m.Now()}
	if t, err := Open(spec); err == nil {
		if s, spaced := t.(Spaced); spaced {
			// The answer is for everyone who waits, so it does not end with the one who asked first.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
			defer cancel()
			known.free, known.total, known.ok = s.Space(ctx)
		}
	}
	m.mu.Lock()
	m.room[name] = known
	m.mu.Unlock()
	return known
}

func (m *Manager) Status(ctx context.Context, userID string) (Status, error) {
	m.init()
	// What runs first, then how the last runs went: one that ends in between is still going for whoever asks, and they ask again. The other way
	// round it was over, with the result of the one before it.
	names := m.TargetNames()
	places := make([]Place, len(names))
	m.mu.Lock()
	for i, name := range names {
		places[i] = Place{Name: name, Kind: "cloud", Said: m.notes[key(userID, name)], Note: inEnglish(m.notes[key(userID, name)])}
		if t := m.tasks[key(userID, name)]; t != nil {
			progress := t.progress
			places[i].Progress = &progress
		}
	}
	m.mu.Unlock()
	jobs := map[string]*Job{}
	rows, err := m.DB.QueryContext(ctx, `SELECT target, repo, folders, last_run_at, last_ok_at, last_error, last_files, last_sent, last_skipped
		FROM backup_jobs WHERE user_id = ?`, userID)
	if err != nil {
		return Status{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var target, repo string
		var folders sql.NullString
		j := Job{Folders: []string{}}
		if err := rows.Scan(&target, &repo, &folders, &j.LastRunAt, &j.LastOkAt, &j.LastError, &j.Files, &j.Sent, &j.Skipped); err != nil {
			return Status{}, err
		}
		j.Plain = strings.HasPrefix(repo, plainPrefix)
		if folders.Valid {
			json.Unmarshal([]byte(folders.String), &j.Folders)
		}
		jobs[target] = &j
	}
	if err := rows.Err(); err != nil {
		return Status{}, err
	}
	var asking sync.WaitGroup
	for i, name := range names {
		spec, _ := m.spec(name)
		places[i].Backup = jobs[name]
		if _, ok := folderOf(spec); ok {
			places[i].Kind = "folder"
		}
		asking.Add(1)
		go func() {
			defer asking.Done()
			if room := m.roomOf(ctx, name, spec); room.ok {
				places[i].FreeBytes = &room.free
				if room.total > 0 {
					places[i].TotalBytes = &room.total
				}
			}
		}()
	}
	asking.Wait()
	hour := m.Hour(ctx)
	return Status{Places: places, Hour: hour, Next: Slot(m.Now(), hour).AddDate(0, 0, 1).UnixMilli()}, nil
}

// turn waits until nobody else turns this person's backup to this place on or off.
func (m *Manager) turn(userID, target string) (done func()) {
	mu, _ := m.turning.LoadOrStore(key(userID, target), &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

// Enable starts a new repository on the target. A repository from before stays
// on the target, and can still be restored with its passphrase.
func (m *Manager) Enable(ctx context.Context, userID, target, passphrase string) error {
	m.init()
	spec, ok := m.spec(target)
	if !ok {
		return ErrNoSuchTarget
	}
	defer m.turn(userID, target)()
	// A marker and a repository are only made where the disk is: made in the empty folder it leaves, they would
	// say from then on that the system disk is the backup.
	if dir, folder := folderOf(spec); folder && emptyOrMissing(dir) && withoutItsDisk(dir) {
		return ErrTargetGone
	}
	if passphrase == "" {
		dir, ok := folderOf(spec)
		if !ok {
			return ErrShortPassphrase // a cloud always gets encrypted data
		}
		var username, has string
		var since int64
		if err := m.DB.QueryRowContext(ctx, `SELECT username, created_at FROM users WHERE id = ?`, userID).Scan(&username, &since); err != nil {
			return err
		}
		if err := m.DB.QueryRowContext(ctx, `SELECT repo FROM backup_jobs WHERE user_id = ? AND target = ?`, userID, target).Scan(&has); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		has, _ = strings.CutPrefix(has, plainPrefix)
		m.claiming.Lock() // one folder for one account, also when two ask at once
		name, err := claimMirror(dir, username, userID, has, time.UnixMilli(since))
		m.claiming.Unlock()
		if err != nil {
			return err
		}
		if t, err := Open(spec); err == nil {
			m.dropUnused(ctx, userID, target, t)
		}
		_, err = m.DB.ExecContext(ctx, `INSERT INTO backup_jobs (user_id, target, repo, key) VALUES (?, ?, ?, '') ON CONFLICT (user_id, target) DO UPDATE SET `+jobReset,
			userID, target, plainPrefix+name)
		return err
	}
	if len([]rune(passphrase)) < 10 {
		return ErrShortPassphrase
	}
	if len(passphrase) > mostPassphrase {
		return ErrLongPassphrase
	}
	t, err := Open(spec)
	if err != nil {
		return err
	}
	if err := takeTurn(ctx); err != nil {
		return err
	}
	c, keys, err := NewConfig(passphrase)
	<-trying
	if err != nil {
		return err
	}
	id := make([]byte, 16)
	rand.Read(id)
	repo := hex.EncodeToString(id)
	if err := CreateRepo(ctx, t, repo, c); err != nil {
		return fullError(err)
	}
	m.dropUnused(ctx, userID, target, t)
	_, err = m.DB.ExecContext(ctx, `INSERT INTO backup_jobs (user_id, target, repo, key) VALUES (?, ?, ?, ?) ON CONFLICT (user_id, target) DO UPDATE SET `+jobReset,
		userID, target, repo, keys.Master())
	return err
}

// dropUnused takes away the backup a person has at a place when nothing was ever sent to it: only its settings,
// and no run under way. Turned on and off again and again, or with one passphrase after another, they would
// pile up there, and past mostRepos nobody's could be found by its passphrase.
func (m *Manager) dropUnused(ctx context.Context, userID, target string, t Target) {
	var repo string
	err := m.DB.QueryRowContext(ctx, `SELECT repo FROM backup_jobs WHERE user_id = ? AND target = ? AND last_ok_at IS NULL`, userID, target).Scan(&repo)
	if err != nil || strings.HasPrefix(repo, plainPrefix) {
		return
	}
	_, work, ok := m.begin(userID, target)
	if !ok {
		return // a run is sending to it
	}
	defer m.end(userID, target, work)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second) // a place that does not answer holds nobody up
	defer cancel()
	there, err := t.List(ctx, repo)
	if err != nil || len(there) != 1 {
		return
	}
	if _, only := there[repo+"/config"]; !only {
		return
	}
	if err := t.Delete(ctx, repo+"/config"); err != nil {
		m.Log.Warn("an unused backup stayed at its place", "target", target, "err", err)
	}
}

// SetFolders chooses what goes in; none means everything.
func (m *Manager) SetFolders(ctx context.Context, userID, target string, folders []string) error {
	var value any
	if len(folders) > 0 {
		data, err := json.Marshal(folders)
		if err != nil {
			return err
		}
		value = string(data)
	}
	res, err := m.DB.ExecContext(ctx, `UPDATE backup_jobs SET folders = ? WHERE user_id = ? AND target = ?`, value, userID, target)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotEnabled
	}
	return nil
}

// Disable stops backups to a place. What is on it stays there.
func (m *Manager) Disable(ctx context.Context, userID, target string) error {
	m.init()
	m.Stop(userID, target)
	if spec, ok := m.spec(target); ok {
		defer m.turn(userID, target)()
		if t, err := Open(spec); err == nil {
			m.dropUnused(ctx, userID, target, t)
		}
	}
	_, err := m.DB.ExecContext(ctx, `DELETE FROM backup_jobs WHERE user_id = ? AND target = ?`, userID, target)
	return err
}

// Users lists who sends backups to a place.
func (m *Manager) Users(ctx context.Context, target string) ([]string, error) {
	rows, err := m.DB.QueryContext(ctx, `SELECT u.username FROM backup_jobs b JOIN users u ON u.id = b.user_id WHERE b.target = ? ORDER BY u.username`, target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

// DropPlace ends all backups to a place. What is on it stays there.
func (m *Manager) DropPlace(ctx context.Context, target string) error {
	m.init()
	m.mu.Lock()
	for k, t := range m.tasks {
		if strings.HasSuffix(k, "\x00"+target) {
			t.cancel()
		}
	}
	m.mu.Unlock()
	_, err := m.DB.ExecContext(ctx, `DELETE FROM backup_jobs WHERE target = ?`, target)
	return err
}

// begin claims a place for one piece of work; false means something runs there already.
func (m *Manager) begin(userID, target string) (context.Context, *task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key(userID, target)
	if m.tasks[k] != nil {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &task{cancel: cancel, progress: Progress{Phase: "queued"}}
	m.tasks[k] = t
	delete(m.notes, k)
	return ctx, t, true
}

func (m *Manager) end(userID, target string, t *task) {
	t.cancel()
	m.mu.Lock()
	delete(m.tasks, key(userID, target))
	delete(m.room, target) // it changed
	m.mu.Unlock()
}

func (m *Manager) report(t *task) func(Progress) {
	return func(p Progress) {
		m.mu.Lock()
		t.progress = p
		m.mu.Unlock()
	}
}

// wait takes the turn: one thing at a time, for the disks' sake and the providers'.
func (m *Manager) wait(ctx context.Context) bool {
	select {
	case m.slot <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// Stop ends what runs at a place. What was sent stays, and the next run goes on from there.
func (m *Manager) Stop(userID, target string) {
	m.init()
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.tasks[key(userID, target)]; t != nil {
		t.cancel()
	}
}

// StopAll ends all that runs for a person, as their account is turned off or goes.
func (m *Manager) StopAll(userID string) {
	m.init()
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, t := range m.tasks {
		if strings.HasPrefix(k, key(userID, "")) {
			t.cancel()
		}
	}
}

// whatWasFound says what a run saw when it read some files back (lookInto), and what the place did not take.
func whatWasFound(res Result) (said []Said) {
	n := func(n int) map[string]string { return map[string]string{"n": strconv.Itoa(n)} }
	if res.Damaged > 0 {
		said = append(said, Said{saidDamaged, n(res.Damaged)})
	}
	if res.Refused > 0 {
		said = append(said, Said{saidRefused, n(res.Refused)})
	}
	if res.Untaken > 0 {
		with := n(res.Untaken)
		with["name"] = res.First
		said = append(said, Said{saidUntaken, with})
		switch {
		case errors.Is(res.Why, syscall.EFBIG):
			said = append(said, Said{Text: saidTooLarge})
		case oddName(res.Why):
			said = append(said, Said{Text: saidOddName})
		}
	}
	return said
}

// Start runs a backup in the background, unless something runs there already.
func (m *Manager) Start(userID, target string) error {
	m.init()
	var n int
	if err := m.DB.QueryRow(`SELECT count(*) FROM backup_jobs WHERE user_id = ? AND target = ?`, userID, target).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotEnabled
	}
	ctx, t, ok := m.begin(userID, target)
	if !ok {
		return nil
	}
	go func() {
		defer m.end(userID, target, t)
		if !m.wait(ctx) {
			m.finish(userID, target, Result{}, ctx.Err())
			return
		}
		defer func() { <-m.slot }()
		res, err := m.run(ctx, userID, target, t)
		m.finish(userID, target, res, err)
		if said := whatWasFound(res); said != nil {
			m.Log.Warn("backup: not all is well at the place", "user", userID, "target", target, "damaged", res.Damaged, "refused", res.Refused, "untaken", res.Untaken, "first", res.First, "why", res.Why)
			m.mu.Lock()
			m.notes[key(userID, target)] = said
			m.mu.Unlock()
		}
	}()
	return nil
}

func (m *Manager) run(ctx context.Context, userID, target string, t *task) (Result, error) {
	var repo, secret string
	var chosen sql.NullString
	if err := m.DB.QueryRowContext(ctx, `SELECT repo, key, folders FROM backup_jobs WHERE user_id = ? AND target = ?`, userID, target).Scan(&repo, &secret, &chosen); err != nil {
		return Result{}, err
	}
	var folders []string
	if chosen.Valid {
		json.Unmarshal([]byte(chosen.String), &folders)
	}
	spec, ok := m.spec(target)
	if !ok {
		return Result{}, ErrNoSuchTarget
	}
	if name, plain := strings.CutPrefix(repo, plainPrefix); plain {
		dir, ok := folderOf(spec)
		if !ok {
			return Result{}, ErrNoSuchTarget
		}
		m.report(t)(Progress{Phase: "sending"})
		return m.mirror(ctx, dir, name, userID, folders)
	}
	target2, err := m.open(spec)
	if err != nil {
		return Result{}, err
	}
	// No config: on a disk that means no disk, on a cloud that someone removed the backup.
	if found, err := target2.List(ctx, repo+"/config"); err != nil {
		return Result{}, fullError(err)
	} else if len(found) == 0 {
		if _, isFolder := folderOf(spec); isFolder {
			return Result{}, ErrTargetGone
		}
		return Result{}, ErrRepoGone
	}
	keys, err := KeysFrom(secret)
	if err != nil {
		return Result{}, err
	}
	var last sql.NullString
	if err := m.DB.QueryRowContext(ctx, `SELECT last_snapshot FROM backup_jobs WHERE user_id = ? AND target = ? AND repo = ?`, userID, target, repo).Scan(&last); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Result{}, err
	}
	e := &Engine{Target: target2, Repo: repo, Keys: keys, NewHash: m.NewHash, Now: m.Now, Report: m.report(t), Last: last.String, Wrote: func(name string) error {
		_, err := m.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE backup_jobs SET last_snapshot = ? WHERE user_id = ? AND target = ? AND repo = ?`, name, userID, target, repo)
		if err == nil {
			err = db.Settle(m.DB)
		}
		if err != nil {
			m.Log.Warn("backup: the name of the snapshot was not noted", "err", err)
		}
		return err
	}}
	return e.Run(ctx, m.Source(userID, folders))
}

func (m *Manager) mirror(ctx context.Context, dir, name, userID string, folders []string) (Result, error) {
	if err := ownMirror(dir, name, userID); err != nil {
		return Result{}, err
	}
	return mirrorTo(ctx, dir, name, m.Source(userID, folders), m.NewHash, m.Now(), m.Settled == nil || m.Settled())
}

func (m *Manager) finish(userID, target string, res Result, err error) {
	ctx := context.Background()
	now := m.Now().UnixMilli()
	switch {
	case errors.Is(err, context.Canceled):
		text := Stopped
		m.DB.ExecContext(ctx, `UPDATE backup_jobs SET last_run_at = ?, last_error = ? WHERE user_id = ? AND target = ?`, now, text, userID, target)
	case err != nil:
		m.Log.Error("backup failed", "user", userID, "target", target, "err", err)
		m.DB.ExecContext(ctx, `UPDATE backup_jobs SET last_run_at = ?, last_error = ? WHERE user_id = ? AND target = ?`, now, err.Error(), userID, target)
	default:
		m.Log.Info("backup done", "user", userID, "target", target, "files", res.Files, "sent", res.Uploaded, "skipped", res.Skipped)
		m.DB.ExecContext(ctx, `UPDATE backup_jobs SET last_run_at = ?, last_ok_at = ?, last_error = NULL, last_files = ?, last_sent = ?, last_skipped = ? WHERE user_id = ? AND target = ?`,
			now, now, res.Files, res.Uploaded, res.Skipped, userID, target)
	}
}

// engineFor opens a repository: with the key the server holds, or with a passphrase for a backup
// made before, when the server knows nothing of it.
func (m *Manager) engineFor(ctx context.Context, userID, target, passphrase string) (*Engine, error) {
	spec, ok := m.spec(target)
	if !ok {
		return nil, ErrNoSuchTarget
	}
	t, err := m.open(spec)
	if err != nil {
		return nil, err
	}
	e := &Engine{Target: t, NewHash: m.NewHash, Now: m.Now}
	if passphrase != "" {
		repo, keys, err := FindRepo(ctx, t, passphrase)
		if err != nil {
			return nil, err
		}
		e.Repo, e.Keys = repo, keys
		return e, nil
	}
	var repo, secret string
	err = m.DB.QueryRowContext(ctx, `SELECT repo, key FROM backup_jobs WHERE user_id = ? AND target = ?`, userID, target).Scan(&repo, &secret)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotEnabled
	}
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(repo, plainPrefix) {
		return nil, errPlainCopy
	}
	keys, err := KeysFrom(secret)
	if err != nil {
		return nil, err
	}
	e.Repo, e.Keys = repo, keys
	return e, nil
}

// errPlainCopy says the place holds ordinary files, not snapshots.
var errPlainCopy = errors.New("this is a plain copy")

func snapshotTime(name string) int64 {
	t, err := time.Parse("20060102T150405.000Z", path.Base(name))
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

// Snapshots lists what can be brought back from a place, newest first.
func (m *Manager) Snapshots(ctx context.Context, userID, target, passphrase string) ([]SnapshotInfo, error) {
	m.init()
	e, err := m.engineFor(ctx, userID, target, passphrase)
	if errors.Is(err, errPlainCopy) {
		var at sql.NullInt64
		m.DB.QueryRowContext(ctx, `SELECT last_ok_at FROM backup_jobs WHERE user_id = ? AND target = ?`, userID, target).Scan(&at)
		return []SnapshotInfo{{Name: plainSnapshot, Time: at.Int64}}, nil
	}
	if err != nil {
		return nil, fullError(err)
	}
	names, err := e.Snapshots(ctx)
	if err != nil {
		return nil, fullError(err)
	}
	out := make([]SnapshotInfo, 0, len(names))
	for _, n := range slices.Backward(names) {
		out = append(out, SnapshotInfo{Name: n, Time: snapshotTime(n)})
	}
	return out, nil
}

const plainSnapshot = "current"

// Restore brings a snapshot back into a new folder of the user's, in the background. Nothing that
// is there is touched. A passphrase opens a backup the server has no key for.
func (m *Manager) Restore(userID, target, snapshot, passphrase string) error {
	m.init()
	if _, ok := m.spec(target); !ok {
		return ErrNoSuchTarget
	}
	ctx, t, ok := m.begin(userID, target)
	if !ok {
		return ErrBusy
	}
	go func() {
		defer m.end(userID, target, t)
		note := func(said ...Said) {
			m.mu.Lock()
			m.notes[key(userID, target)] = said
			m.mu.Unlock()
		}
		if !m.wait(ctx) {
			return
		}
		defer func() { <-m.slot }()
		var missed *Missed
		shown, missing, err := m.restore(ctx, userID, target, snapshot, passphrase, t)
		if m.Restored != nil && shown != "" {
			m.Restored(userID)
		}
		into := map[string]string{"folder": shown}
		switch {
		case errors.Is(err, context.Canceled):
			note(Said{saidStopped, into})
		case errors.As(err, &noRoom{}):
			note(Said{Text: err.Error()})
		case errors.As(err, &missed):
			m.Log.Error("restore: not everything came back", "user", userID, "target", target, "missing", len(missed.Files), "err", err)
			said := []Said{{saidBack, into}, {saidMissing, map[string]string{"n": strconv.Itoa(len(missed.Files))}}}
			if missing != "" {
				said = append(said, Said{saidList, map[string]string{"file": missing}})
			}
			note(said...)
		case err != nil:
			m.Log.Error("restore failed", "user", userID, "target", target, "err", err)
			note(Said{Text: fullError(err).Error()})
		default:
			note(Said{saidBack, into})
		}
	}()
	return nil
}

// noRoom is a restore that does not fit where it goes. Without it the words would be those for a full backup place.
type noRoom struct{ error }

// restore answers with the folder it brought things back into, and with the name of the list of what did not come, if there is one.
func (m *Manager) restore(ctx context.Context, userID, target, snapshot, passphrase string, t *task) (shown, missing string, err error) {
	m.report(t)(Progress{Phase: "restoring"})
	room := func(need int64) error {
		if m.Room == nil {
			return nil
		}
		if err := m.Room(ctx, userID, need); err != nil {
			return noRoom{err}
		}
		return nil
	}
	label := "Restored " + m.Now().Format("2006-01-02 15-04")
	e, err := m.engineFor(ctx, userID, target, passphrase)
	plain := errors.Is(err, errPlainCopy)
	var from string
	if plain {
		spec, _ := m.spec(target)
		dir, _ := folderOf(spec)
		var repo string
		if err := m.DB.QueryRowContext(ctx, `SELECT repo FROM backup_jobs WHERE user_id = ? AND target = ?`, userID, target).Scan(&repo); err != nil {
			return "", "", err
		}
		name := strings.TrimPrefix(repo, plainPrefix)
		if err := ownMirror(dir, name, userID); err != nil {
			return "", "", err
		}
		from = filepath.Join(dir, name, mirrorFiles)
	} else if err != nil {
		return "", "", err
	}
	dest, shown, err := m.RestoreFolder(ctx, userID, label)
	if err != nil {
		return "", "", err
	}
	if plain {
		err = copyPlain(ctx, from, dest, room, m.report(t))
	} else {
		e.Report = m.report(t)
		e.Room = room
		_, err = e.Restore(ctx, snapshot, dest)
	}
	var missed *Missed
	if errors.As(err, &missed) {
		var werr error
		if missing, werr = missed.WriteList(dest); werr != nil {
			m.Log.Warn("restore: the list of what is missing", "err", werr)
		}
	}
	return unlessNoRoom(dest, shown, err), missing, err
}

// unlessNoRoom takes the empty folder away again when nothing can come into it.
func unlessNoRoom(dest, shown string, err error) string {
	if errors.As(err, &noRoom{}) && os.Remove(dest) == nil {
		return ""
	}
	return shown
}

// Loop starts backups that are due, until ctx ends. A run that failed comes back within the hour:
// a limit passes, and a day is long to wait with half a backup. One that was stopped waits for its
// day, or the person would have to stop it every ten minutes.
func (m *Manager) Loop(ctx context.Context) {
	m.init()
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			m.StartDue(ctx)
		}
	}
}

// StartDue starts what is due now.
func (m *Manager) StartDue(ctx context.Context) {
	// Each night at the chosen hour (K1040): due when it has not run since that hour last came.
	// One that ran in the future ran by a clock that was wrong: it would not be due until then.
	day, hour := Slot(m.Now(), m.Hour(ctx)).UnixMilli(), m.Now().Add(-RetryAfter).UnixMilli()
	rows, err := m.DB.QueryContext(ctx, `SELECT user_id, target FROM backup_jobs WHERE last_run_at IS NULL OR last_run_at < ? OR last_run_at > ?
		OR (last_error IS NOT NULL AND last_error != ? AND last_run_at < ?)`, day, m.Now().Add(time.Hour).UnixMilli(), Stopped, hour)
	if err != nil {
		return
	}
	type due struct{ user, target string }
	var all []due
	for rows.Next() {
		var d due
		if rows.Scan(&d.user, &d.target) == nil {
			all = append(all, d)
		}
	}
	rows.Close()
	for _, d := range all {
		m.Start(d.user, d.target)
	}
}
