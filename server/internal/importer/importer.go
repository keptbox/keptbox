// Package importer brings a person's files in from another service (K1041, ADR 0036): a WebDAV server
// (Nextcloud, ownCloud, a NAS) folder by folder, or a Google Takeout zip already uploaded. One import per
// person at a time; it runs in the background and says how far it has come.
package importer

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

var (
	ErrRunning    = errors.New("an import is already running; wait for it or stop it")
	ErrBadAddress = errors.New("give the address of a folder, starting with http:// or https://")
	ErrRefused    = errors.New("the other service refused the name or password")
	ErrNotWebDAV  = errors.New("no WebDAV folder answers at that address")
	ErrForbidden  = errors.New("that address is this server itself, or one it may not reach")
	ErrTooMany    = fmt.Errorf("more than %d items; bring the folders over one by one", maxItems)
)

const (
	maxItems = 1_000_000
	maxDepth = 64
)

// Job is an import as people see it.
type Job struct {
	Kind    string `json:"kind"` // webdav, takeout, dropbox or immich
	From    string `json:"from"`
	State   string `json:"state"` // running, done, failed, stopped
	Files   int    `json:"files"`
	Bytes   int64  `json:"bytes"`
	Skipped int    `json:"skipped"`
	// Had: there already from a run before, not brought again (Immich, ADR 0055).
	Had int `json:"had,omitempty"`
	// Named: photos whose people's names came along (Immich, ADR 0057).
	Named int `json:"named,omitempty"`
	// What it is doing (K1310): listing (what there is), folders (making them), files (bringing them). With
	// the folders made so far, and the files and bytes in all where the other service says so (Dropbox).
	Phase      string `json:"phase,omitempty"`
	Folders    int    `json:"folders"`
	Total      int    `json:"total,omitempty"`
	TotalBytes int64  `json:"total_bytes,omitempty"`
	Error      string `json:"error,omitempty"`
	Folder     string `json:"folder_id,omitempty"`
	Started    int64  `json:"started_at"`
	Finished   int64  `json:"finished_at,omitempty"`

	was *Job // the one before, which is back if this one does not start
}

// Manager runs imports.
type Manager struct {
	Drive *drive.Drive
	Log   *slog.Logger
	// AllowLocal lets tests reach a server on this machine; never set otherwise.
	AllowLocal bool
	// DropboxKey is the Dropbox app's key (K1140); empty, Dropbox is not offered. Dropbox is where it is
	// reached: Dropbox's own hosts unless a test says otherwise.
	DropboxKey string
	Dropbox    DropboxHosts

	mu        sync.Mutex
	jobs      map[string]*Job
	cancel    map[string]context.CancelFunc
	verifiers map[string]pkce // a Dropbox sign-in begun, by person
}

// Status is the person's latest import, if any.
func (m *Manager) Status(userID string) *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.jobs[userID]; j != nil {
		c := *j
		c.was = nil
		return &c
	}
	return nil
}

// Stop ends what runs; what came stays.
func (m *Manager) Stop(userID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c := m.cancel[userID]; c != nil {
		c()
	}
}

// begin claims the person's one import. It comes before anything is asked of the other service: else a hundred
// at once all ask, each answer as big as the limits allow.
func (m *Manager) begin(userID, kind, from string) (context.Context, *Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs == nil {
		m.jobs, m.cancel = map[string]*Job{}, map[string]context.CancelFunc{}
	}
	was := m.jobs[userID]
	if was != nil && was.State == "running" {
		return nil, nil, ErrRunning
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{Kind: kind, From: from, State: "running", Started: time.Now().UnixMilli(), was: was}
	m.jobs[userID], m.cancel[userID] = j, cancel
	return ctx, j, nil
}

// checked does what is asked of the other service before the import starts, for as long as the one who asked for
// it waits and nobody stops it. Refused, the import never was: the one before is the person's latest again.
func (m *Manager) checked(asked, run context.Context, userID string, j *Job, ask func(context.Context) error) error {
	ctx, cancel := context.WithCancel(run)
	defer cancel()
	defer context.AfterFunc(asked, cancel)()
	err := ask(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.cancel[userID]()
		delete(m.cancel, userID)
		if m.jobs[userID] = j.was; j.was == nil {
			delete(m.jobs, userID)
		}
	}
	j.was = nil
	return err
}

func (m *Manager) end(userID string, j *Job, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j.Finished = time.Now().UnixMilli()
	switch {
	case err == nil:
		j.State = "done"
	case errors.Is(err, context.Canceled):
		j.State = "stopped"
	default:
		j.State, j.Error = "failed", err.Error()
	}
	if c := m.cancel[userID]; c != nil {
		c()
		delete(m.cancel, userID)
	}
	if m.Log != nil {
		m.Log.Info("import ended", "user", userID, "kind", j.Kind, "state", j.State, "files", j.Files, "bytes", j.Bytes)
	}
}

func (m *Manager) phase(j *Job, phase string) {
	m.mu.Lock()
	j.Phase = phase
	m.mu.Unlock()
}

func (m *Manager) folder(j *Job) {
	m.mu.Lock()
	j.Folders++
	m.mu.Unlock()
}

func (m *Manager) totals(j *Job, files int, bytes int64) {
	m.mu.Lock()
	j.Total, j.TotalBytes = files, bytes
	m.mu.Unlock()
}

// had counts one there already from a run before; its bytes, which do not come again, leave the total, so
// that how far and the time left go by what does come (the owner, 2026-12-09).
func (m *Manager) had(j *Job, size int64) {
	m.mu.Lock()
	j.Had++
	if size > 0 {
		j.TotalBytes = max(j.TotalBytes-size, 0)
	}
	m.mu.Unlock()
}

// lessToCome takes the bytes of one that will not come off the total, where they were known.
func (m *Manager) lessToCome(j *Job, size int64) {
	if size <= 0 {
		return
	}
	m.mu.Lock()
	j.TotalBytes = max(j.TotalBytes-size, 0)
	m.mu.Unlock()
}

// flowing counts a file's bytes into the job's as they come, so that a big one shows it is moving rather than
// standing still until its end (the owner, 2026-12-09: "it looked frozen"). Kept, the file's own size is what
// counts in the end; not kept, its bytes are taken back.
type flowing struct {
	r    io.Reader
	m    *Manager
	j    *Job
	n    int64
	held int64 // not yet told: the job is told every 256 KiB, not at every read
}

var tellEvery int64 = 256 << 10 // a test tells at every byte

func (m *Manager) flow(j *Job, r io.Reader) *flowing { return &flowing{r: r, m: m, j: j} }

func (f *flowing) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if n > 0 {
		f.n += int64(n)
		if f.held += int64(n); f.held >= tellEvery {
			f.tell()
		}
	}
	return n, err
}

func (f *flowing) tell() {
	f.m.mu.Lock()
	f.j.Bytes += f.held
	f.m.mu.Unlock()
	f.held = 0
}

// kept: one more file, of that size in the end.
func (f *flowing) kept(size int64) {
	if f == nil {
		return
	}
	f.m.progress(f.j, 1, size-(f.n-f.held), 0)
}

// dropped: one left out, its bytes taken back.
func (f *flowing) dropped() {
	if f == nil {
		return
	}
	f.m.progress(f.j, 0, -(f.n - f.held), 1)
}

func (m *Manager) named(j *Job) {
	m.mu.Lock()
	j.Named++
	m.mu.Unlock()
}

func (m *Manager) progress(j *Job, files int, bytes int64, skipped int) {
	m.mu.Lock()
	j.Files += files
	j.Bytes += bytes
	j.Skipped += skipped
	m.mu.Unlock()
}

// Takeout unpacks a Google Takeout zip the person uploaded (K1041): see drive.ExtractTakeout.
func (m *Manager) Takeout(userID, nodeID string) error {
	ctx, j, err := m.begin(userID, "takeout", "Google Takeout")
	if err != nil {
		return err
	}
	m.phase(j, "files")
	go func() {
		folder, err := m.Drive.ExtractTakeout(ctx, userID, nodeID, func(files int, bytes int64) { m.progress(j, files, bytes, 0) })
		if err == nil {
			m.mu.Lock()
			j.Folder = folder.ID
			m.mu.Unlock()
		}
		m.end(userID, j, err)
	}()
	return nil
}

// WebDAV brings a WebDAV folder over, into a new folder at the top of My files. It is checked first, so a
// wrong address or password is said at once.
func (m *Manager) WebDAV(ctx context.Context, userID, rootID, address, username, password string) error {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ErrBadAddress
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	run, j, err := m.begin(userID, "webdav", u.Host)
	if err != nil {
		return err
	}
	c := &dav{client: m.client(u.Host), user: username, password: password}
	if err := m.checked(ctx, run, userID, j, func(ctx context.Context) error { _, err := c.list(ctx, u); return err }); err != nil {
		c.client.CloseIdleConnections()
		return err
	}
	go func() {
		defer c.client.CloseIdleConnections()
		folder, err := m.Drive.NewFolder(run, userID, rootID, "From "+u.Hostname())
		if err == nil {
			m.mu.Lock()
			j.Folder = folder.ID
			m.mu.Unlock()
			err = m.walk(run, c, userID, u, folder.ID, j)
		}
		m.end(userID, j, err)
	}()
	return nil
}

// walk brings a folder and what is below it, breadth first.
func (m *Manager) walk(ctx context.Context, c *dav, userID string, top *url.URL, topID string, j *Job) error {
	type dir struct {
		at    *url.URL
		id    string
		depth int
	}
	m.phase(j, "files") // listed as it goes: folders and files come together
	queue, seen := []dir{{top, topID, 0}}, 0
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		entries, err := c.list(ctx, d.at)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if seen++; seen > maxItems {
				return ErrTooMany
			}
			if e.dir {
				if d.depth+1 > maxDepth {
					m.progress(j, 0, 0, 1)
					continue
				}
				made, err := m.Drive.Mkdir(ctx, userID, d.id, e.name, true)
				if err != nil {
					m.progress(j, 0, 0, 1)
					continue
				}
				m.folder(j)
				queue = append(queue, dir{e.at, made.ID, d.depth + 1})
				continue
			}
			got := m.flow(j, nil) // what came of it, as it comes
			n, err := c.fetch(ctx, e, func(r io.Reader) (int64, error) {
				got.r = r
				node, err := m.Drive.BringIn(ctx, userID, d.id, e.name, got, e.size, e.mtime)
				return node.Size, err
			})
			if errors.Is(err, context.Canceled) {
				got.dropped()
				return err
			}
			if err != nil {
				got.dropped()
				if errors.Is(err, drive.ErrQuotaExceeded) || errors.Is(err, drive.ErrDiskFull) {
					return err // no room: going on would fail every file
				}
				continue
			}
			got.kept(n)
		}
	}
	return nil
}

// client reaches the other service, never this server itself or what only it can reach.
func (m *Manager) client(host string) *http.Client {
	dialer := &net.Dialer{Timeout: 20 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		h, _, err := net.SplitHostPort(address)
		if err != nil {
			return ErrForbidden
		}
		ip := net.ParseIP(h)
		if ip == nil || (!m.AllowLocal && (ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast())) {
			return ErrForbidden
		}
		return nil
	}}
	return &http.Client{
		Transport: &http.Transport{DialContext: dialer.DialContext, Proxy: nil, TLSHandshakeTimeout: 20 * time.Second, ResponseHeaderTimeout: time.Minute,
			IdleConnTimeout: 30 * time.Second}, // each import has a client of its own, so nothing else would close them
		// Its own host only: a redirect elsewhere would take the password with it.
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			// Nor from https to http, where everyone on the way reads it.
			if len(via) >= 5 || r.URL.Host != host || (via[0].URL.Scheme == "https" && r.URL.Scheme != "https") {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

type dav struct {
	client         *http.Client
	user, password string
}

type entry struct {
	at    *url.URL
	name  string
	dir   bool
	size  int64
	mtime int64
}

type response struct {
	Href  string `xml:"href"`
	Props []struct {
		Status string `xml:"status"`
		Prop   struct {
			Type struct {
				Collection *struct{} `xml:"collection"`
			} `xml:"resourcetype"`
			Length   int64  `xml:"getcontentlength"`
			Modified string `xml:"getlastmodified"`
		} `xml:"prop"`
	} `xml:"propstat"`
}

const propfind = `<?xml version="1.0"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/><d:getcontentlength/><d:getlastmodified/></d:prop></d:propfind>`

// answerWithin is how long an answer that is not a file may take in all: one that comes a byte at a time would
// else hold the import for good. A test waits less.
var answerWithin = 5 * time.Minute

// list is what is directly in a folder. Only what lies below it, on its host, is taken.
func (c *dav) list(asked context.Context, at *url.URL) ([]entry, error) {
	ctx, cancel := context.WithTimeout(asked, answerWithin)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", at.String(), strings.NewReader(propfind))
	if err != nil {
		return nil, ErrBadAddress
	}
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml")
	req.SetBasicAuth(c.user, c.password)
	res, err := c.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrForbidden) || strings.Contains(err.Error(), ErrForbidden.Error()) {
			return nil, ErrForbidden
		}
		if asked.Err() != nil {
			return nil, asked.Err()
		}
		return nil, ErrNotWebDAV
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return nil, ErrRefused
	}
	if res.StatusCode != http.StatusMultiStatus {
		return nil, ErrNotWebDAV
	}
	// One at a time, and only what is of use is kept: as one, an answer of nothing but empty elements takes many
	// times its size.
	var out []entry
	dec, whole := xml.NewDecoder(io.LimitReader(res.Body, 64<<20)), false
	for !whole {
		t, err := dec.Token()
		if err != nil {
			if asked.Err() != nil {
				return nil, asked.Err()
			}
			return nil, ErrNotWebDAV
		}
		if end, ok := t.(xml.EndElement); ok && end.Name.Local == "multistatus" {
			whole = true
			continue
		}
		start, ok := t.(xml.StartElement)
		if !ok || start.Name.Local == "multistatus" {
			continue
		}
		if start.Name.Local != "response" {
			if dec.Skip() != nil {
				return nil, ErrNotWebDAV
			}
			continue
		}
		var r response
		if dec.DecodeElement(&r, &start) != nil {
			return nil, ErrNotWebDAV
		}
		ref, err := url.Parse(r.Href)
		if err != nil {
			continue
		}
		full := at.ResolveReference(ref)
		full.Scheme = at.Scheme // a server behind a proxy may say http of itself: asked as before all the same
		p := full.Path
		if full.Host != at.Host || !strings.HasPrefix(p, at.Path) || strings.TrimSuffix(p, "/") == strings.TrimSuffix(at.Path, "/") {
			continue // the folder itself, or anything not below it
		}
		rest := strings.Trim(strings.TrimPrefix(p, at.Path), "/")
		if rest == "" || strings.Contains(rest, "/") || rest == "." || rest == ".." {
			continue
		}
		if len(out) >= maxItems {
			return nil, ErrTooMany
		}
		e := entry{at: full, name: path.Base("/" + rest), size: -1}
		for _, ps := range r.Props {
			if !strings.Contains(ps.Status, " 200") {
				continue
			}
			e.dir = ps.Prop.Type.Collection != nil
			if ps.Prop.Length > 0 || (!e.dir && ps.Prop.Length == 0) {
				e.size = ps.Prop.Length
			}
			if t, err := http.ParseTime(ps.Prop.Modified); err == nil {
				e.mtime = t.UnixMilli()
			}
		}
		if e.dir && !strings.HasSuffix(e.at.Path, "/") {
			e.at.Path += "/"
		}
		out = append(out, e)
	}
	return out, nil
}

func (c *dav) fetch(ctx context.Context, e entry, store func(io.Reader) (int64, error)) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.at.String(), nil)
	if err != nil {
		return 0, err
	}
	req.SetBasicAuth(c.user, c.password)
	res, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("%s: %s", e.name, res.Status)
	}
	return store(res.Body)
}
