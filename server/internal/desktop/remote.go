// Package desktop is the desktop client's sync engine (ADR 0033): one folder on the computer kept the same
// as one folder on the server, both ways. It speaks to the server over its HTTP API only, as any client.
package desktop

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Node is a file or folder on the server, as the API gives it.
type Node struct {
	ID          string  `json:"id"`
	ParentID    *string `json:"parent_id"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	Size        int64   `json:"size"`
	ContentHash *string `json:"content_hash"`
	Rev         int64   `json:"rev"`
	Mtime       int64   `json:"mtime"`
}

// IsDir reports whether the node is a folder.
func (n Node) IsDir() bool { return n.Kind == "dir" }

// Hash is the node's content hash, or "" when the server has not hashed it yet.
func (n Node) Hash() string {
	if n.ContentHash == nil {
		return ""
	}
	return *n.ContentHash
}

// APIError is an answer the server refused with: its status, its code and its message.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// NeedsCode reports whether the server asks for the two-step code: the name and password were right,
// and the account has two-step sign-in on.
func NeedsCode(err error) bool { return isCode(err, "totp_required") }

// BadCode reports whether the two-step code was not right (or was used already).
func BadCode(err error) bool { return isCode(err, "bad_code") }

func isCode(err error, code string) bool {
	var a *APIError
	return errors.As(err, &a) && a.Code == code
}

// IsStatus reports whether err is the server answering with this status.
func IsStatus(err error, status int) bool {
	var a *APIError
	return errors.As(err, &a) && a.Status == status
}

// Remote is a signed-in session on a KeptBox server.
type Remote struct {
	base  atomic.Pointer[string] // see address
	key   atomic.Pointer[string] // see provenBy
	token string                 // the session, as the kept_session cookie carries it
	http  *http.Client
	up    limit // what is sent, all files together
	down  limit // what is brought
}

// Agent is how the program names itself to the server, for the person's list of devices: "KeptBox-Desktop
// (laptop; Linux)". Not "KeptBox " and a space, which is the phone app's, whose sessions may do more.
var Agent = func() string {
	host := hostname()
	system := map[string]string{"linux": "Linux", "darwin": "macOS", "windows": "Windows"}[runtime.GOOS]
	if system == "" {
		system = runtime.GOOS
	}
	host = strings.Map(func(r rune) rune {
		if r < ' ' || r == '(' || r == ')' || r == ';' || r > '~' {
			return -1
		}
		return r
	}, host)
	if host == "" {
		host = "computer"
	}
	return "KeptBox-Desktop (" + host + "; " + system + ")"
}()

// NewRemote is a session already signed in, its token kept from an earlier sign-in.
func NewRemote(base, token string, hc *http.Client) *Remote {
	if hc == nil {
		hc = &http.Client{Timeout: 0} // big files take long: each request has its context instead
	}
	own := *hc
	own.CheckRedirect = sameServer
	r := &Remote{token: token, http: &own}
	base = strings.TrimRight(base, "/")
	r.base.Store(&base)
	if own.Transport == nil {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.DialContext = r.dial
		t.MaxIdleConnsPerHost = 8 // kept for the next question: each new one has to prove itself
		own.Transport = t
	}
	return r
}

// sameServer follows a server to its own https address, as a proxy before it sends everybody on, and nowhere else, also to no name below
// its own: the session, and in signing in the password, would go along.
func sameServer(r *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("sent on too often")
	}
	was, to := via[len(via)-1].URL, r.URL
	if to.Scheme == was.Scheme && strings.EqualFold(to.Host, was.Host) {
		return nil
	}
	same := strings.EqualFold(was.Hostname(), to.Hostname())
	if same && to.Scheme == was.Scheme && port(to) == port(was) || same && to.Scheme == "https" && was.Scheme == "http" {
		return nil
	}
	return &SentOnError{Address: to.Scheme + "://" + to.Host}
}

// port is the port of an address, also of one that does not name it.
func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	return map[string]string{"https": "443", "http": "80"}[u.Scheme]
}

// SentOnError is of a server that sends on to another one.
type SentOnError struct{ Address string }

func (e *SentOnError) Error() string { return SentOnWords + " " + e.Address }

// SentOnWords is what is said then, before the address.
const SentOnWords = "The server sends on to another address. If it is yours, sign in with that one:"

// uploadAt is the place of an upload as the server gave it, on this server: nothing but an upload is written to, whatever it says.
func uploadAt(loc string) (string, error) {
	u, err := url.Parse(loc)
	if err != nil {
		return "", errNoPlace
	}
	if u.IsAbs() {
		loc = u.RequestURI()
	}
	if !strings.HasPrefix(loc, uploadsAt) || strings.Contains(u.Path, "..") || strings.ContainsAny(loc, "\\#") { // Path is without its escapes
		return "", errNoPlace
	}
	return loc, nil
}

const uploadsAt = "/api/v1/uploads/"

var errNoPlace = errors.New("the server gave no place for the upload")

// Token is the session, to be kept for the next start (in the system's keyring, by the program).
func (r *Remote) Token() string { return r.token }

// SignIn signs in with a username or email and the password, and a code when two-step sign-in is on.
func SignIn(ctx context.Context, base, login, password, code string, hc *http.Client) (*Remote, error) {
	r := NewRemote(base, "", hc)
	body, _ := json.Marshal(map[string]string{"login": login, "password": password, "code": code})
	res, err := r.do(ctx, http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body), map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	for _, c := range res.Cookies() {
		if c.Name == "kept_session" && c.Value != "" {
			r.token = c.Value
			return r, nil
		}
	}
	return nil, errors.New("the server answered without a session")
}

// How long the server may take to answer a question, and how long a file's bytes may stand still: one
// request left hanging would stop every pass after it. Tests make them short.
var (
	answerWithin = 2 * time.Minute
	stillFor     = 5 * time.Minute
)

// moving is a context for a file on its way: it ends when nothing has moved for stillFor. moved is to be
// called with each piece, done at the end.
func moving(ctx context.Context) (_ context.Context, moved, done func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	limit := stillFor
	t := time.AfterFunc(limit, func() { cancel(errStill) })
	return ctx, func() { t.Reset(limit) }, func() { t.Stop(); cancel(nil) }
}

var errStill = errors.New("the server stopped answering in the middle of a file; the next pass goes on")

func (r *Remote) do(ctx context.Context, method, path string, body io.Reader, headers map[string]string) (*http.Response, error) {
	if r == nil { // signed out while a window was still asking
		return nil, errors.New("not signed in")
	}
	req, err := http.NewRequestWithContext(ctx, method, r.address()+path, body)
	if err != nil {
		return nil, err
	}
	if r.token != "" {
		req.AddCookie(&http.Cookie{Name: "kept_session", Value: r.token})
	}
	req.Header.Set("User-Agent", Agent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := r.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 400 {
		defer res.Body.Close()
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		json.Unmarshal(b, &e)
		return nil, &APIError{Status: res.StatusCode, Code: e.Error.Code, Message: e.Error.Message}
	}
	return res, nil
}

// maxAnswer is far above the longest part of a list a server gives at once.
const maxAnswer = 64 << 20

func (r *Remote) json(ctx context.Context, method, path string, in, out any, headers map[string]string) error {
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	var body io.Reader
	h := map[string]string{}
	for k, v := range headers {
		h[k] = v
	}
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
		h["Content-Type"] = "application/json"
	}
	res, err := r.do(ctx, method, path, body, h)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out == nil {
		io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(out)
}

// Root is the top of the person's files.
func (r *Remote) Root(ctx context.Context) (string, error) {
	me, err := r.me(ctx)
	return me.RootID, err
}

// account is whose session it is.
type account struct {
	RootID string `json:"root_id"`
	User   struct {
		Username string `json:"username"`
		Email    string `json:"email"`
	} `json:"user"`
}

// is says whether login is one of the names the person signs in with.
func (a account) is(login string) bool {
	login = strings.TrimSpace(login)
	return login != "" && (strings.EqualFold(login, a.User.Username) || strings.EqualFold(login, a.User.Email))
}

func (r *Remote) me(ctx context.Context) (account, error) {
	var me account
	if err := r.json(ctx, http.MethodGet, "/api/v1/me", nil, &me, nil); err != nil {
		return account{}, err
	}
	return me, nil
}

// Get is one node, as it is now.
func (r *Remote) Get(ctx context.Context, id string) (Node, error) {
	var n Node
	err := r.json(ctx, http.MethodGet, "/api/v1/nodes/"+url.PathEscape(id), nil, &n, nil)
	return n, err
}

// Children lists a folder, in parts so that a folder of tens of thousands does not come in one answer.
//
// What is missing in it would look deleted, so it is whole or an error. A folder can change between two parts: each begins with the last
// one of the part before, and when that has moved, the listing starts again.
func (r *Remote) Children(ctx context.Context, id string) ([]Node, error) {
	for try := 0; ; try++ {
		all, whole, err := r.listOnce(ctx, id)
		if err != nil || whole {
			return all, err
		}
		if try == 2 {
			return nil, errors.New("the server did not give a whole list of a folder. The next pass looks again")
		}
	}
}

const maxListed = 5_000_000

func (r *Remote) listOnce(ctx context.Context, id string) (all []Node, whole bool, err error) {
	const part = 5000
	seen := map[string]bool{}
	for {
		var page struct {
			Items []Node `json:"items"`
			Total *int   `json:"total"`
		}
		path := fmt.Sprintf("/api/v1/nodes/%s/children?offset=%d&limit=%d", url.PathEscape(id), max(len(all)-1, 0), part)
		if err := r.json(ctx, http.MethodGet, path, nil, &page, nil); err != nil {
			return nil, false, err
		}
		got := page.Items
		if len(all) > 0 {
			if len(got) == 0 || got[0].ID != all[len(all)-1].ID {
				return nil, false, nil
			}
			got = got[1:]
		}
		for _, n := range got {
			if n.ID == "" || seen[n.ID] {
				return nil, false, nil
			}
			seen[n.ID] = true
		}
		all = append(all, got...)
		if len(all) > maxListed {
			return nil, false, errors.New("the server's list of a folder has no end")
		}
		switch {
		case page.Total != nil && len(all) >= *page.Total:
			return all, true, nil
		case len(page.Items) < part:
			return all, page.Total == nil, nil
		case len(got) == 0:
			return nil, false, nil
		}
	}
}

// Mkdir makes a folder, or answers the one of that name already there.
func (r *Remote) Mkdir(ctx context.Context, parent, name string) (Node, error) {
	var n Node
	err := r.json(ctx, http.MethodPost, "/api/v1/nodes/"+url.PathEscape(parent)+"/children",
		map[string]any{"name": name, "kind": "dir", "exist_ok": true}, &n, nil)
	return n, err
}

// Download writes a file's content to w.
func (r *Remote) Download(ctx context.Context, id string, w io.Writer) error {
	ctx, moved, done := moving(ctx)
	defer done()
	res, err := r.do(ctx, http.MethodGet, "/api/v1/nodes/"+url.PathEscape(id)+"/content", nil, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if _, err = io.Copy(w, r.metered(ctx, res.Body, &r.down, 0, moved)); err != nil && context.Cause(ctx) != nil {
		return context.Cause(ctx)
	}
	return err
}

// Upload sends a file into parent under name, as a resumable upload: replacing the file of that name
// when a base is supplied (the server keeps the one replaced as an older version), else numbered beside it.
// It answers the node it became.
func (r *Remote) Upload(ctx context.Context, parent, name string, content io.Reader, size int64, mtime time.Time, was *Entry) (string, error) {
	return r.upload(ctx, parent, name, content, size, mtime, was, "", func(string) {})
}

// anywhere is content that can be read from any place on, each time anew: a request that was given up may still read from what it had.
type anywhere interface {
	At(offset int64) io.Reader
	Broken() error // why there is no more to be had
}

// upload is Upload going on at a place on the server where it was cut off (loc, "" for none). began hears
// the place of one begun anew; "" that the place it had is of no use any more.
func (r *Remote) upload(ctx context.Context, parent, name string, content io.Reader, size int64, mtime time.Time, was *Entry, loc string, began func(string)) (string, error) {
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	onConflict := "rename"
	if was != nil {
		onConflict = "replace_if_match"
	}
	meta := fmt.Sprintf("filename %s,parent_id %s,on_conflict %s", b64(name), b64(parent), b64(onConflict))
	ctx, moved, done := moving(ctx)
	defer done()
	headers := map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Length": strconv.FormatInt(size, 10)}
	if was == nil { // this very file may be there by the time it ends: sent before, and cut off
		meta += ",once " + b64("1")
	} else {
		headers["If-Match"] = fmt.Sprintf(`"%d"`, was.Rev)
		meta += ",replaces " + b64(was.NodeID)
	}
	seeker, canSeek := content.(io.Seeker)
	source, isSource := content.(anywhere)
	canSeek = canSeek || isSource
	goTo := func(at int64) (err error) { // what is sent next begins there
		if isSource {
			content = source.At(at)
		} else if canSeek {
			_, err = seeker.Seek(at, io.SeekStart)
		}
		return err
	}
	if isSource {
		goTo(0)
	}
	var offset int64
	if loc != "" {
		at, err := r.arrived(ctx, loc, size)
		switch {
		case err == nil && canSeek:
			if err := goTo(at); err != nil {
				return "", err
			}
			offset = at
		case err != nil && !isGone(err):
			return "", err // not known: the place is asked for again in the next pass
		default:
			began("")
			loc = ""
		}
	}
	var res *http.Response
	var err error
	if loc == "" {
		headers["Upload-Metadata"] = meta
		if !mtime.IsZero() {
			headers["Upload-Metadata"] += ",mtime " + b64(strconv.FormatInt(mtime.UnixMilli(), 10))
		}
		res, err = r.do(ctx, http.MethodPost, "/api/v1/uploads", nil, headers)
		if IsStatus(err, http.StatusBadRequest) { // before 1970, or ahead of the server's clock: better there without its date than not at all
			headers["Upload-Metadata"] = meta
			res, err = r.do(ctx, http.MethodPost, "/api/v1/uploads", nil, headers)
		}
		if err != nil {
			return "", err
		}
		res.Body.Close()
		if loc, err = uploadAt(res.Header.Get("Location")); err != nil {
			return "", err
		}
		if id := res.Header.Get("Kept-Node-Id"); id != "" && size == 0 {
			return id, nil // an empty file is there at once
		}
		began(loc)
	}
	// The whole file in one request, the server taking it in as it comes. Cut off (the network, the laptop
	// closed), it goes on from where the server got to, a few times (K1806). The server may still be taking
	// in what came before the cut (busy then, or further on than it said): a moment later, it asks again.
	for try := 0; ; try++ {
		moved()
		res, err = r.do(ctx, http.MethodPatch, loc, r.metered(ctx, content, &r.up, offset, moved), map[string]string{
			"Tus-Resumable": "1.0.0", "Upload-Offset": strconv.FormatInt(offset, 10), "Content-Type": "application/offset+octet-stream"})
		if err == nil {
			res.Body.Close()
			id := res.Header.Get("Kept-Node-Id")
			if id == "" {
				return "", errors.New("the upload did not end in a file")
			}
			return id, nil
		}
		if isSource && source.Broken() != nil {
			return "", source.Broken() // asked again, it would say the same
		}
		var refused *APIError
		again := !errors.As(err, &refused) || refused.Status == http.StatusConflict || refused.Status == http.StatusLocked
		if !again {
			if refused.Status != http.StatusUnauthorized && refused.Status != http.StatusTooManyRequests && refused.Status < 500 {
				began("") // refused for good: the same again would be refused too
			}
			return "", err
		}
		if !canSeek || try >= 6 || ctx.Err() != nil {
			return "", err // nothing to go back to, or enough tries: the next pass goes on
		}
		select {
		case <-time.After(time.Duration(100<<try) * time.Millisecond): // 0.1 s, then twice as long each time
		case <-ctx.Done():
			return "", ctx.Err()
		}
		got, herr := r.arrived(ctx, loc, size)
		if herr != nil {
			if isGone(herr) {
				began("")
			}
			return "", err
		}
		if goTo(got) != nil {
			return "", err
		}
		offset = got
	}
}

// Events listens to the server saying that the person's files changed (anywhere: the web, the phone,
// another computer, the disk), calling changed each time, until the stream ends or ctx does. It calls it
// once as it connects too: what changed while nobody listened is not said again.
func (r *Remote) Events(ctx context.Context, changed func()) error {
	res, err := r.do(ctx, http.MethodGet, "/api/v1/events", nil, map[string]string{"Accept": "text/event-stream"})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	changed()
	lines := bufio.NewScanner(res.Body)
	for lines.Scan() {
		if strings.TrimSpace(lines.Text()) == "event: change" {
			changed()
		}
	}
	if err := lines.Err(); err != nil {
		return err
	}
	return errors.New("the server ended the stream")
}

// Change is one entry of the server's change journal.
type Change struct {
	Seq    int64  `json:"seq"`
	NodeID string `json:"node_id"`
	Op     string `json:"op"`
}

// Changes is one part of the journal.
type Changes struct {
	Entries []Change `json:"changes"`
	Cursor  int64    `json:"cursor"` // after them
	More    bool     `json:"has_more"`
	// Mark stands for all the server had when it answered, of everybody. WentBack says that it does not have any more what the mark that
	// was asked with stood for. A server before 0.10.5 says neither.
	Mark     string `json:"mark"`
	WentBack bool   `json:"went_back"`
}

// Changes are the journal's entries after cursor, a part at a time. mark, if any, is one the server gave before.
func (r *Remote) Changes(ctx context.Context, cursor int64, mark string) (page Changes, err error) {
	q := fmt.Sprintf("/api/v1/changes?cursor=%d&limit=10000", cursor)
	if mark != "" {
		q += "&mark=" + url.QueryEscape(mark)
	}
	err = r.json(ctx, http.MethodGet, q, nil, &page, nil)
	return page, err
}

// Move gives a node a new name and folder, at the revision last seen (412 when it changed since).
func (r *Remote) Move(ctx context.Context, id, parent, name string, rev int64) (Node, error) {
	var n Node
	err := r.json(ctx, http.MethodPatch, "/api/v1/nodes/"+url.PathEscape(id), map[string]string{"name": name, "parent_id": parent}, &n,
		map[string]string{"If-Match": fmt.Sprintf(`"%d"`, rev)})
	return n, err
}

// Trash moves a node to the server's trash, at the revision last seen: a change made since is not
// thrown away unseen (412 then).
func (r *Remote) Trash(ctx context.Context, id string, rev int64) error {
	return r.json(ctx, http.MethodDelete, "/api/v1/nodes/"+url.PathEscape(id), nil, nil, map[string]string{"If-Match": fmt.Sprintf(`"%d"`, rev)})
}

// Storage is the account's use in bytes. A nil limit means no quota.
type Storage struct {
	Used  int64
	Limit *int64
}

func (r *Remote) storage(ctx context.Context) (*Storage, error) {
	var me struct {
		Used int64 `json:"used_bytes"`
		User struct {
			Limit *int64 `json:"quota_bytes"`
		} `json:"user"`
	}
	if err := r.json(ctx, http.MethodGet, "/api/v1/me", nil, &me, nil); err != nil {
		return nil, err
	}
	return &Storage{Used: me.Used, Limit: me.User.Limit}, nil
}

func (r *Remote) restore(ctx context.Context, id string) error {
	return r.json(ctx, http.MethodPost, "/api/v1/trash/"+url.PathEscape(id)+"/restore", nil, nil, nil)
}

// Do not trash a folder if a new child has arrived since the listing.
func (r *Remote) trashEmpty(ctx context.Context, id string, rev int64) error {
	return r.json(ctx, http.MethodDelete, "/api/v1/nodes/"+url.PathEscape(id)+"?empty_only=true", nil, nil, map[string]string{"If-Match": fmt.Sprintf(`"%d"`, rev)})
}

// verifyCopy asks for a fresh disk read. An earlier sum cannot rule out damage.
func (r *Remote) verifyCopy(ctx context.Context, n Node, sum string) error {
	id, err := r.verifiedID(ctx, n.Size, sum, false)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("Kept here. The server could not finish checking the file in 2 minutes. Large files can take longer. %w", err)
		}
		return err
	}
	if id != n.ID {
		// Another eligible copy is safe, but the view will reopen this node.
		// Check that it too can still serve the exact bytes.
		err := r.readsAs(ctx, n, sum)
		if err != nil && !errors.Is(err, errReadsOther) {
			return fmt.Errorf("Kept here. The server found a duplicate, but the download of this file failed. %w", err)
		}
		return err
	}
	return nil
}

var errUnverified = errors.New("Kept here. The server could not verify the contents. It checks at most 16 files of the same size.")

var errReadsOther = errors.New("Kept here. The server found a duplicate, but this file downloaded with different contents.")

// readsAs downloads n, keeping nothing, and says whether its bytes are those with this SHA-256.
func (r *Remote) readsAs(ctx context.Context, n Node, sum string) error {
	h := sha256.New()
	w := &downloadWriter{h, n.Size}
	if err := r.Download(ctx, n.ID, w); err != nil {
		return err
	}
	if w.left != 0 || hex.EncodeToString(h.Sum(nil)) != sum {
		return errReadsOther
	}
	return nil
}

// verifyExact asks whether the server's trash copy n is whole on its disk now. A server older than this
// question refuses it or answers about live files only: never with n's ID, so nothing is removed on its word.
func (r *Remote) verifyExact(ctx context.Context, n Node, sum string) error {
	id, err := r.verifiedID(ctx, n.Size, sum, true)
	if err == nil && id != n.ID {
		return errUnverified
	}
	return err
}

func (r *Remote) verifiedID(ctx context.Context, size int64, sum string, trashed bool) (string, error) {
	type content struct {
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
		ID     string `json:"id,omitempty"`
	}
	var reply struct {
		Items []content `json:"items"`
	}
	request := map[string]any{"items": []content{{SHA256: sum, Size: size}}}
	if trashed {
		request["trashed"] = true
	}
	if err := r.json(ctx, http.MethodPost, "/api/v1/files/verify", request, &reply, nil); err != nil {
		return "", err
	}

	if len(reply.Items) != 1 {
		return "", errUnverified
	}
	got := reply.Items[0]
	if got.SHA256 != sum || got.Size != size || got.ID == "" {
		return "", errUnverified
	}
	return got.ID, nil
}
