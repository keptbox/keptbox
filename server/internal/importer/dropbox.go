package importer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// Dropbox (K1140, ADR 0037). The person signs in on Dropbox's own page with PKCE and no redirect: Dropbox
// shows a code, which is pasted back here. So the server needs only the app's key (KEPT_DROPBOX_APP_KEY),
// no secret, and no address registered with Dropbox, which a server at home often lacks. The token is
// short-lived, used for this import only, and never stored or logged.

var (
	ErrNoDropbox      = errors.New("Dropbox is not set up on this server")
	ErrDropboxExpired = errors.New("that sign-in has expired; start again")
	ErrDropboxCode    = errors.New("Dropbox did not accept that code; start again and paste the new one")
)

const (
	dropboxAuth    = "https://www.dropbox.com/oauth2/authorize"
	dropboxAPI     = "https://api.dropboxapi.com"
	dropboxContent = "https://content.dropboxapi.com"
	dropboxWindow  = 15 * time.Minute // from the start to the pasted code
	dropboxScopes  = "files.metadata.read files.content.read"
)

// DropboxHosts are where Dropbox is reached; tests point them at a server of their own.
type DropboxHosts struct{ Auth, API, Content string }

func (m *Manager) dropboxHosts() DropboxHosts {
	if m.Dropbox.API != "" {
		return m.Dropbox
	}
	return DropboxHosts{dropboxAuth, dropboxAPI, dropboxContent}
}

type pkce struct {
	verifier string
	until    time.Time
}

// DropboxStart begins a sign-in: the address of Dropbox's page to open. The secret half of it stays here,
// for this person, until the code comes back or the window closes.
func (m *Manager) DropboxStart(userID string) (string, error) {
	if m.DropboxKey == "" {
		return "", ErrNoDropbox
	}
	raw := make([]byte, 48)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	verifier := base64.RawURLEncoding.EncodeToString(raw) // 64 characters, within PKCE's 43 to 128
	sum := sha256.Sum256([]byte(verifier))
	m.mu.Lock()
	if m.verifiers == nil {
		m.verifiers = map[string]pkce{}
	}
	m.verifiers[userID] = pkce{verifier, time.Now().Add(dropboxWindow)}
	m.mu.Unlock()
	q := url.Values{
		"client_id":             {m.DropboxKey},
		"response_type":         {"code"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"token_access_type":     {"online"},
		// Only what an import needs, a person's own files. An app with team scopes too asked for a work
		// account (the owner's test, K1204); asked for these alone, a personal account does.
		"scope": {dropboxScopes},
	}
	return m.dropboxHosts().Auth + "?" + q.Encode(), nil
}

// DropboxImport takes the code Dropbox showed, and brings the person's Dropbox over into a new folder at
// the top of My files. The code is checked first, so a wrong one is said at once. A started sign-in is
// used once, right or wrong.
func (m *Manager) DropboxImport(ctx context.Context, userID, rootID, code string) error {
	if m.DropboxKey == "" {
		return ErrNoDropbox
	}
	run, j, err := m.begin(userID, "dropbox", "Dropbox")
	if err != nil {
		return err // with the sign-in still to be used
	}
	hosts := m.dropboxHosts()
	c := &dropbox{client: m.client(hostOf(hosts.API)), content: m.client(hostOf(hosts.Content)), hosts: hosts}
	if err := m.checked(ctx, run, userID, j, func(ctx context.Context) (err error) {
		m.mu.Lock()
		p, ok := m.verifiers[userID]
		delete(m.verifiers, userID)
		m.mu.Unlock()
		if !ok || time.Now().After(p.until) {
			return ErrDropboxExpired
		}
		code := strings.TrimSpace(code)
		if code == "" || len(code) > 512 {
			return ErrDropboxCode
		}
		ctx, cancel := context.WithTimeout(ctx, answerWithin)
		defer cancel()
		c.token_, err = c.token(ctx, m.DropboxKey, code, p.verifier)
		return err
	}); err != nil {
		c.client.CloseIdleConnections()
		return err
	}
	go func() {
		defer c.client.CloseIdleConnections()
		defer c.content.CloseIdleConnections()
		folder, err := m.Drive.NewFolder(run, userID, rootID, "From Dropbox")
		if err == nil {
			m.mu.Lock()
			j.Folder = folder.ID
			m.mu.Unlock()
			err = m.dropboxWalk(run, c, userID, folder.ID, j)
		}
		m.end(userID, j, err)
	}()
	return nil
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return u.Host
}

// dropboxWalk lists everything, makes the folders, parents first, then brings the files into them.
func (m *Manager) dropboxWalk(ctx context.Context, c *dropbox, userID, topID string, j *Job) error {
	m.phase(j, "listing")
	entries, err := c.listAll(ctx)
	if err != nil {
		return err
	}
	// Dropbox says what there is: the files and bytes to come, for a percent and a time left (K1310).
	files, bytes := 0, int64(0)
	for _, e := range entries {
		if e.Tag == "file" && e.Downloadable() {
			files++
			bytes += e.Size
		}
	}
	m.totals(j, files, bytes)
	m.phase(j, "folders")
	phased := false
	// Folders by depth, so a parent is there before what is in it.
	sort.SliceStable(entries, func(a, b int) bool {
		da, db := strings.Count(entries[a].PathLower, "/"), strings.Count(entries[b].PathLower, "/")
		if entries[a].Tag != entries[b].Tag {
			return entries[a].Tag == "folder"
		}
		return da < db
	})
	folders := map[string]string{"": topID, "/": topID}
	parentOf := func(e dropboxEntry) (string, bool) {
		id, ok := folders[path.Dir(e.PathLower)]
		return id, ok
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		parent, ok := parentOf(e)
		if !ok || e.Name == "" || strings.ContainsAny(e.Name, "/\x00") || strings.Count(e.PathLower, "/") > maxDepth {
			m.progress(j, 0, 0, 1)
			continue
		}
		switch e.Tag {
		case "folder":
			made, err := m.Drive.Mkdir(ctx, userID, parent, e.Name, true)
			if err != nil {
				m.progress(j, 0, 0, 1)
				continue
			}
			folders[e.PathLower] = made.ID
			m.folder(j)
		case "file":
			if !phased {
				m.phase(j, "files")
				phased = true
			}
			if !e.Downloadable() {
				m.progress(j, 0, 0, 1) // a Paper doc or such: no file to take
				continue
			}
			got := m.flow(j, nil) // what came of it, as it comes
			n, err := c.fetch(ctx, e, func(r io.Reader) (int64, error) {
				got.r = r
				node, err := m.Drive.BringIn(ctx, userID, parent, e.Name, got, e.Size, e.mtime())
				return node.Size, err
			})
			if errors.Is(err, context.Canceled) {
				got.dropped()
				return err
			}
			if err != nil {
				got.dropped()
				if errors.Is(err, drive.ErrQuotaExceeded) || errors.Is(err, drive.ErrDiskFull) {
					return err
				}
				continue
			}
			got.kept(n)
		}
	}
	return nil
}

type dropbox struct {
	client, content *http.Client
	hosts           DropboxHosts
	token_          string
}

type dropboxEntry struct {
	Tag            string `json:".tag"`
	ID             string `json:"id"`
	Name           string `json:"name"`
	PathLower      string `json:"path_lower"`
	Size           int64  `json:"size"`
	ClientModified string `json:"client_modified"`
	ServerModified string `json:"server_modified"`
	IsDownloadable *bool  `json:"is_downloadable"`
}

func (e dropboxEntry) Downloadable() bool { return e.IsDownloadable == nil || *e.IsDownloadable }

// mtime is the file's own date, as the computer it came from had it.
func (e dropboxEntry) mtime() int64 {
	for _, s := range []string{e.ClientModified, e.ServerModified} {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func (c *dropbox) token(ctx context.Context, key, code, verifier string) (string, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {key}, "code_verifier": {verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.hosts.API+"/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("Dropbox cannot be reached: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&out) != nil || out.AccessToken == "" {
		return "", ErrDropboxCode
	}
	return out.AccessToken, nil
}

// call posts to Dropbox's API, waiting as long as it asks when it says too many (429), a few times.
func (c *dropbox) call(ctx context.Context, client *http.Client, address string, body []byte, arg string) (*http.Response, error) {
	for try := 0; ; try++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.token_)
		if arg != "" {
			req.Header.Set("Dropbox-API-Arg", arg)
		} else {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusTooManyRequests && try < 5 {
			res.Body.Close()
			wait, _ := strconv.Atoi(res.Header.Get("Retry-After"))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(min(max(wait, 1), 60)) * time.Second):
			}
			continue
		}
		if res.StatusCode == http.StatusUnauthorized {
			res.Body.Close()
			return nil, ErrRefused
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return nil, fmt.Errorf("Dropbox answered %d", res.StatusCode)
		}
		return res, nil
	}
}

// mostListed is how much of Dropbox's list is kept in all, in bytes: a million entries with ordinary names.
var mostListed = 256 << 20

func (c *dropbox) listAll(ctx context.Context) ([]dropboxEntry, error) {
	var all []dropboxEntry
	body, _ := json.Marshal(map[string]any{"path": "", "recursive": true, "include_non_downloadable_files": true, "limit": 2000})
	address := c.hosts.API + "/2/files/list_folder"
	kept := 0
	for {
		asked, cancel := context.WithCancel(ctx)
		res, err := c.call(asked, c.client, address, body, "") // may wait for its turn
		if err != nil {
			cancel()
			return nil, err
		}
		end := time.AfterFunc(answerWithin, cancel) // from here on it only has to be read
		var page struct {
			Entries []dropboxEntry `json:"entries"`
			Cursor  string         `json:"cursor"`
			HasMore bool           `json:"has_more"`
		}
		err = json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(&page)
		res.Body.Close()
		late := !end.Stop()
		cancel()
		if late && ctx.Err() == nil {
			return nil, errors.New("Dropbox's list did not come to its end")
		}
		if err != nil {
			return nil, fmt.Errorf("Dropbox's list could not be read: %w", err)
		}
		for _, e := range page.Entries {
			if e.Tag == "file" || e.Tag == "folder" {
				all = append(all, e)
				kept += len(e.ID) + len(e.Name) + len(e.PathLower) + 100
			}
		}
		if len(all) > maxItems || kept > mostListed {
			return nil, ErrTooMany
		}
		if !page.HasMore || page.Cursor == "" {
			return all, nil
		}
		body, _ = json.Marshal(map[string]string{"cursor": page.Cursor})
		address = c.hosts.API + "/2/files/list_folder/continue"
	}
}

// fetch downloads by the file's id, which is plain ASCII as the header Dropbox reads it in must be.
func (c *dropbox) fetch(ctx context.Context, e dropboxEntry, store func(io.Reader) (int64, error)) (int64, error) {
	arg, _ := json.Marshal(map[string]string{"path": e.ID})
	res, err := c.call(ctx, c.content, c.hosts.Content+"/2/files/download", nil, string(arg))
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	return store(res.Body)
}
