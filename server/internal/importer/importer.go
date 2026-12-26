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
	"net/netip"
	"net/url"
	"path"
	"strconv"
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
	maxItems             = 1_000_000
	maxDepth             = 64
	maxXMLDepth          = 64
	maxXMLTokens         = 500_000
	maxXMLTagBytes       = 64 << 10
	maxXMLTextBytes      = 256 << 10
	maxXMLAttrsPerElem   = 64
	maxXMLTotalAttrBytes = 1 << 20
	maxWebDAVPropstats   = 64
)

var maxListBytes = 8 << 20 // bounds entries kept per WebDAV listing and pending folders in walk

var interfaceAddrs = net.InterfaceAddrs // overridden in tests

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
	// Listen is this server's own listen address (e.g. ":8080"), so imports cannot loop back into it
	// through its LAN address while still allowing other services on this host (Immich, Nextcloud).
	Listen string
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
		bytes int
	}
	m.phase(j, "files") // listed as it goes: folders and files come together
	queue, seen, queuedBytes := []dir{{top, topID, 0, 0}}, 0, 0
	for len(queue) > 0 {
		d := queue[0]
		queue[0] = dir{}
		queue = queue[1:]
		if len(queue) == 0 {
			queue = queue[:0]
		}
		queuedBytes -= d.bytes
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
				sz := 128 + len(e.at.String()) + len(made.ID)
				if queuedBytes+sz > maxListBytes {
					return ErrTooMany
				}
				queuedBytes += sz
				queue = append(queue, dir{e.at, made.ID, d.depth + 1, sz})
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

func (m *Manager) selfAddrs() []netip.AddrPort {
	if m.Listen == "" {
		return nil
	}
	host, portStr, err := net.SplitHostPort(m.Listen)
	if err != nil {
		return nil
	}
	port, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil || port == 0 {
		return nil
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		addrs, err := interfaceAddrs()
		if err != nil {
			return nil
		}
		var out []netip.AddrPort
		for _, a := range addrs {
			prefix, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(prefix.IP)
			if !ok {
				continue
			}
			out = append(out, netip.AddrPortFrom(ip.Unmap(), uint16(port)))
		}
		return out
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.AddrPort{netip.AddrPortFrom(ip.Unmap(), uint16(port))}
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil
	}
	var out []netip.AddrPort
	for _, raw := range ips {
		if ip, ok := netip.AddrFromSlice(raw); ok {
			out = append(out, netip.AddrPortFrom(ip.Unmap(), uint16(port)))
		}
	}
	return out
}

// client reaches the other service, never this server itself or what only it can reach.
func (m *Manager) client(host string) *http.Client {
	self := m.selfAddrs()
	dialer := &net.Dialer{Timeout: 20 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return ErrForbidden
		}
		ip := ap.Addr().Unmap()
		if !m.AllowLocal && onlyHere(net.IP(ip.AsSlice())) {
			return ErrForbidden
		}
		addr := netip.AddrPortFrom(ip, ap.Port())
		for _, own := range self {
			if own == addr {
				return ErrForbidden
			}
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

var errXMLLimit = errors.New("xml token limit exceeded")

type xmlReadState int

const (
	xmlStateText xmlReadState = iota
	xmlStateTagStart
	xmlStateBang
	xmlStateBangDash
	xmlStateComment
	xmlStateCommentDash1
	xmlStateCommentDash2
	xmlStateCDATA
	xmlStateCDATABracket1
	xmlStateCDATABracket2
	xmlStatePI
	xmlStatePIQuestion
	xmlStateTag
	xmlStateDirective
)

// xmlTagLimiter stops an oversized XML tag, attribute flood, comment, directive
// or text run before encoding/xml buffers it inside dec.Token().
type xmlTagLimiter struct {
	r         io.Reader
	maxTag    int
	maxText   int
	state     xmlReadState
	quote     byte
	dirDepth  int
	cdataIdx  int
	tagBytes  int
	textBytes int
	err       error
}

func (l *xmlTagLimiter) Read(p []byte) (int, error) {
	if l.err != nil {
		return 0, l.err
	}
	n, err := l.r.Read(p)
	for i := range n {
		if !l.step(p[i]) {
			l.err = errXMLLimit
			return 0, errXMLLimit
		}
	}
	return n, err
}

func (l *xmlTagLimiter) step(b byte) bool {
	if l.state == xmlStateText {
		if b == '<' {
			l.state = xmlStateTagStart
			l.tagBytes = 1
			l.textBytes = 0
			return true
		}
		l.textBytes++
		return l.maxText <= 0 || l.textBytes <= l.maxText
	}
	if l.state == xmlStateCDATA || l.state == xmlStateCDATABracket1 || l.state == xmlStateCDATABracket2 {
		l.textBytes++
		if l.maxText > 0 && l.textBytes > l.maxText {
			return false
		}
	} else {
		l.tagBytes++
		if l.tagBytes > l.maxTag {
			return false
		}
	}
	switch l.state {
	case xmlStateTagStart:
		switch b {
		case '?':
			l.state = xmlStatePI
		case '!':
			l.state = xmlStateBang
			l.cdataIdx = 0
		case '>':
			l.state = xmlStateText
		case '"', '\'':
			l.state = xmlStateTag
			l.quote = b
		default:
			l.state = xmlStateTag
			l.quote = 0
		}
	case xmlStateBang:
		const cdata = "[CDATA["
		if l.cdataIdx == 0 && b == '-' {
			l.state = xmlStateBangDash
		} else if b == cdata[l.cdataIdx] {
			l.cdataIdx++
			if l.cdataIdx == len(cdata) {
				l.state = xmlStateCDATA
				l.textBytes = 0
			}
		} else {
			l.state = xmlStateDirective
			l.dirDepth = 1
			l.quote = 0
			l.stepDirective(b)
		}
	case xmlStateBangDash:
		if b == '-' {
			l.state = xmlStateComment
		} else {
			l.state = xmlStateDirective
			l.dirDepth = 1
			l.quote = 0
			l.stepDirective(b)
		}
	case xmlStateComment:
		if b == '-' {
			l.state = xmlStateCommentDash1
		}
	case xmlStateCommentDash1:
		if b == '-' {
			l.state = xmlStateCommentDash2
		} else {
			l.state = xmlStateComment
		}
	case xmlStateCommentDash2:
		if b == '>' {
			l.state = xmlStateText
		} else if b != '-' {
			l.state = xmlStateComment
		}
	case xmlStateCDATA:
		if b == ']' {
			l.state = xmlStateCDATABracket1
		}
	case xmlStateCDATABracket1:
		if b == ']' {
			l.state = xmlStateCDATABracket2
		} else {
			l.state = xmlStateCDATA
		}
	case xmlStateCDATABracket2:
		if b == '>' {
			l.state = xmlStateText
			l.textBytes = 0
		} else if b != ']' {
			l.state = xmlStateCDATA
		}
	case xmlStatePI:
		if b == '?' {
			l.state = xmlStatePIQuestion
		}
	case xmlStatePIQuestion:
		if b == '>' {
			l.state = xmlStateText
		} else if b != '?' {
			l.state = xmlStatePI
		}
	case xmlStateTag:
		if l.quote != 0 {
			if b == l.quote {
				l.quote = 0
			}
		} else if b == '"' || b == '\'' {
			l.quote = b
		} else if b == '>' {
			l.state = xmlStateText
		}
	case xmlStateDirective:
		l.stepDirective(b)
	}
	return true
}

func (l *xmlTagLimiter) stepDirective(b byte) {
	if l.quote != 0 {
		if b == l.quote {
			l.quote = 0
		}
		return
	}
	switch b {
	case '"', '\'':
		l.quote = b
	case '<':
		l.dirDepth++
	case '>':
		l.dirDepth--
		if l.dirDepth == 0 {
			l.state = xmlStateText
		}
	}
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
	// Parse strictly one token at a time (no dec.Skip or dec.DecodeElement) so depth, token count,
	// attribute count/bytes and propstat count are all bounded before anything accumulates.
	type propstat struct {
		status     string
		collection bool
		length     int64
		modified   string
	}
	const (
		fieldNone = iota
		fieldHref
		fieldStatus
		fieldLength
		fieldModified
	)
	var out []entry
	xr := &xmlTagLimiter{r: io.LimitReader(res.Body, 64<<20), maxTag: maxXMLTagBytes, maxText: maxXMLTextBytes}
	dec, whole := xml.NewDecoder(xr), false
	depth, tokens, attrBytes, keptBytes := 0, 0, 0, 0
	var (
		inMultistatus  bool
		inResponse     bool
		inPropstat     bool
		inProp         bool
		inResourceType bool
		field          int
		fieldDepth     int
		fieldMax       int
		textBuf        strings.Builder
		href           string
		props          []propstat
		curProp        propstat
	)
	for !whole {
		if tokens++; tokens > maxXMLTokens {
			return nil, ErrNotWebDAV
		}
		t, err := dec.Token()
		if err != nil {
			if asked.Err() != nil {
				return nil, asked.Err()
			}
			return nil, ErrNotWebDAV
		}
		switch tok := t.(type) {
		case xml.StartElement:
			if depth++; depth > maxXMLDepth {
				return nil, ErrNotWebDAV
			}
			if len(tok.Attr) > maxXMLAttrsPerElem {
				return nil, ErrNotWebDAV
			}
			for _, a := range tok.Attr {
				attrBytes += len(a.Name.Space) + len(a.Name.Local) + len(a.Value) + 48
				if attrBytes > maxXMLTotalAttrBytes {
					return nil, ErrNotWebDAV
				}
			}
			switch {
			case depth == 1 && tok.Name.Local == "multistatus":
				inMultistatus = true
			case depth == 2 && inMultistatus && tok.Name.Local == "response":
				inResponse = true
				href = ""
				props = props[:0]
			case depth == 3 && inResponse && tok.Name.Local == "href":
				field, fieldDepth, fieldMax = fieldHref, 3, 4097
				textBuf.Reset()
			case depth == 3 && inResponse && tok.Name.Local == "propstat":
				if len(props) >= maxWebDAVPropstats {
					return nil, ErrNotWebDAV
				}
				inPropstat = true
				curProp = propstat{}
			case depth == 4 && inPropstat && tok.Name.Local == "status":
				field, fieldDepth, fieldMax = fieldStatus, 4, 256
				textBuf.Reset()
			case depth == 4 && inPropstat && tok.Name.Local == "prop":
				inProp = true
			case depth == 5 && inProp && tok.Name.Local == "resourcetype":
				inResourceType = true
			case depth == 5 && inProp && tok.Name.Local == "getcontentlength":
				field, fieldDepth, fieldMax = fieldLength, 5, 64
				textBuf.Reset()
			case depth == 5 && inProp && tok.Name.Local == "getlastmodified":
				field, fieldDepth, fieldMax = fieldModified, 5, 128
				textBuf.Reset()
			case depth == 6 && inResourceType && tok.Name.Local == "collection":
				curProp.collection = true
			}
		case xml.CharData:
			if field != fieldNone && depth == fieldDepth {
				if rem := fieldMax - textBuf.Len(); rem > 0 {
					if len(tok) > rem {
						tok = tok[:rem]
					}
					textBuf.Write(tok)
				}
			}
		case xml.EndElement:
			if field != fieldNone && depth == fieldDepth {
				switch field {
				case fieldHref:
					href = textBuf.String()
				case fieldStatus:
					curProp.status = textBuf.String()
				case fieldLength:
					if s := strings.TrimSpace(textBuf.String()); s != "" {
						v, err := strconv.ParseInt(s, 10, 64)
						if err != nil {
							return nil, ErrNotWebDAV
						}
						curProp.length = v
					}
				case fieldModified:
					curProp.modified = strings.TrimSpace(textBuf.String())
				}
				field = fieldNone
			}
			switch {
			case depth == 5 && inResourceType && tok.Name.Local == "resourcetype":
				inResourceType = false
			case depth == 4 && inProp && tok.Name.Local == "prop":
				inProp = false
			case depth == 3 && inPropstat && tok.Name.Local == "propstat":
				props = append(props, curProp)
				inPropstat = false
			case depth == 2 && inResponse && tok.Name.Local == "response":
				inResponse = false
				if len(href) <= 4096 {
					ref, err := url.Parse(href)
					if err == nil {
						full := at.ResolveReference(ref)
						full.Scheme = at.Scheme // a server behind a proxy may say http of itself: asked as before all the same
						p := full.Path
						if full.Host == at.Host && strings.HasPrefix(p, at.Path) && strings.TrimSuffix(p, "/") != strings.TrimSuffix(at.Path, "/") {
							rest := strings.Trim(strings.TrimPrefix(p, at.Path), "/")
							if rest != "" && !strings.Contains(rest, "/") && rest != "." && rest != ".." {
								if len(out) >= maxItems {
									return nil, ErrTooMany
								}
								e := entry{at: full, name: path.Base("/" + rest), size: -1}
								if len(e.name) <= 1024 {
									for _, ps := range props {
										if !strings.Contains(ps.status, " 200") {
											continue
										}
										e.dir = ps.collection
										if ps.length > 0 || (!e.dir && ps.length == 0) {
											e.size = ps.length
										}
										if mt, err := http.ParseTime(ps.modified); err == nil {
											e.mtime = mt.UnixMilli()
										}
									}
									if e.dir && !strings.HasSuffix(e.at.Path, "/") {
										e.at.Path += "/"
									}
									sz := 128 + len(e.at.String()) + len(e.name)
									if keptBytes+sz > maxListBytes {
										return nil, ErrTooMany
									}
									keptBytes += sz
									out = append(out, e)
								}
							}
						}
					}
				}
			case depth == 1 && inMultistatus && tok.Name.Local == "multistatus":
				inMultistatus = false
				whole = true
			}
			if depth > 0 {
				depth--
			}
		}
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

// cloudOwn6 is where Amazon's machines ask for their own secrets over IPv6; it looks like a private network's address.
var cloudOwn6 = net.ParseIP("fd00:ec2::254")

// onlyHere says whether ip reaches this server itself or what only it can reach (its loopback, the link it is
// on: a cloud's metadata address). An IPv4 address inside an IPv6 one (NAT64, 6to4, Teredo) is looked at too:
// a translator on the way would take the request there. Private LAN addresses are allowed: importing from a
// NAS at home is what this is for.
func onlyHere(ip net.IP) bool {
	near := func(ip net.IP) bool {
		v4 := ip.To4()
		return ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() ||
			v4 != nil && v4[0] == 0 || // "this network": Linux takes it for the computer itself
			ip.Equal(cloudOwn6)
	}
	if near(ip) {
		return true
	}
	if ip.To4() != nil {
		return false
	}
	ip16 := ip.To16()
	if ip16 == nil {
		return true
	}
	var inside []net.IP
	switch {
	case ip16[0] == 0x00 && ip16[1] == 0x64 && ip16[2] == 0xff && ip16[3] == 0x9b: // NAT64, 64:ff9b::/96 and 64:ff9b:1::/48
		inside = append(inside, net.IPv4(ip16[12], ip16[13], ip16[14], ip16[15]))
	case ip16[0] == 0x20 && ip16[1] == 0x02: // 6to4, 2002::/16
		inside = append(inside, net.IPv4(ip16[2], ip16[3], ip16[4], ip16[5]))
	case ip16[0] == 0x20 && ip16[1] == 0x01 && ip16[2] == 0 && ip16[3] == 0: // Teredo, 2001::/32
		inside = append(inside, net.IPv4(ip16[4], ip16[5], ip16[6], ip16[7]),
			net.IPv4(^ip16[12], ^ip16[13], ^ip16[14], ^ip16[15]))
	}
	if allZero(ip16[:12]) { // an IPv4-compatible address, ::a.b.c.d
		inside = append(inside, net.IPv4(ip16[12], ip16[13], ip16[14], ip16[15]))
	}
	for _, v4 := range inside {
		if near(v4) {
			return true
		}
	}
	return false
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}
