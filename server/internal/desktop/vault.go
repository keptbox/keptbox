package desktop

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/vaultdrop"
)

// A folder that is backed up into the vault (ADR 0122): each file is sealed here, for the vault alone to read, and goes there while the
// vault is locked.
//
//   - It only adds. This computer cannot read the vault, not even what it put in it.
//   - What changed here goes there as another file, and the one before goes to the trash, as long as the vault did not take that one in yet.
//     Once it did, the vault itself keeps the newer of the two when it is next opened.
//   - Deleted or renamed here, what is in the vault stays. Under its new name a file goes there anew.
//   - Deleted in the vault, a file does not go again until it changes here. When all of the folder's are gone there, all go again.
//   - Whenever it is not certain that this is the vault the files are for, nothing goes. Never does a file go unsealed.
//
// As with backUp, the pass has its own code because of what that code does not have.

// InVault is the way of a folder that goes into the vault.
const InVault = "vault"

// vaultID begins the RemoteID of such a pair. There is no folder of that ID on any server: a version that does not know this way, and would
// take the pair for a folder to keep in sync, finds nothing to send it to.
const vaultID = "vault-"

// Sealed says whether what is in the folder goes into the vault. Either of the two signs is enough: an older version writes the settings
// again without what it does not know.
func (p Pair) Sealed() bool { return p.Way == InVault || strings.HasPrefix(p.RemoteID, vaultID) }

// comes says whether what changes on the server matters to the folder here.
func (p Pair) comes() bool { return p.Way != Up && !p.Sealed() }

// Why nothing goes into the vault.
var (
	ErrNoVault       = errors.New("There is no vault yet. Set one up in the app or on the web first.")
	ErrVaultAppOnly  = errors.New("The vault opens only in the phone app. Nothing can go into it from a computer.")
	ErrVaultUnsafe   = errors.New("The vault on the server looks changed. Nothing is sent to it.")
	ErrVaultPassword = errors.New("Enter the vault password again to go on backing up into the vault.")
	ErrOtherVault    = errors.New("The vault was set up anew. Enter its password to back up into it.")
	ErrVaultRemoved  = errors.New("This computer was removed from the vault. Enter the vault password to add it again.")
)

// AsksVaultPassword says whether the vault's password, typed once more, mends it.
func AsksVaultPassword(said string) bool {
	return said == ErrVaultPassword.Error() || said == ErrOtherVault.Error() || said == ErrVaultRemoved.Error()
}

// vaultAt is the vault as the server keeps it.
type vaultAt struct {
	Header   *string `json:"header"`
	Revision int64   `json:"revision"`
	Began    int64   `json:"began"` // which vault it is; 0 from a server that does not say
	AppOnly  bool    `json:"app_only"`
}

func (r *Remote) vaultHeader(ctx context.Context) (*vaultdrop.Header, vaultAt, error) {
	var v vaultAt
	if err := r.json(ctx, http.MethodGet, "/api/v1/me/vault", nil, &v, nil); err != nil {
		return nil, v, err
	}
	switch {
	case v.AppOnly:
		return nil, v, ErrVaultAppOnly
	case v.Header == nil:
		return nil, v, ErrNoVault
	}
	h, err := vaultdrop.ParseHeader(*v.Header)
	if err != nil {
		return nil, v, ErrVaultUnsafe
	}
	return h, v, nil
}

// nameInVault says what a file sent there is. began is the vault it was sealed for: another one, begun meanwhile, could not open it, and the
// server refuses it.
func (r *Remote) nameInVault(ctx context.Context, id, name string, began int64) error {
	body := map[string]any{"meta": name}
	if began != 0 {
		body["began"] = began
	}
	return r.json(ctx, http.MethodPut, "/api/v1/me/vault/items/"+url.PathEscape(id), body, nil, nil)
}

// trashDropped takes away what was sent before, while it still has the name it was given here (SumOf). A server before this was asked for
// knows no such request: then it stays until the vault is opened.
func (r *Remote) trashDropped(ctx context.Context, id, sum string) error {
	return r.json(ctx, http.MethodDelete, "/api/v1/me/vault/items/"+url.PathEscape(id), nil, nil, map[string]string{"If-Match": `"` + sum + `"`})
}

// goneOf are those of these nodes that the server does not have any more, or has in the trash.
func (r *Remote) goneOf(ctx context.Context, ids []string) (map[string]bool, error) {
	gone := map[string]bool{}
	for len(ids) > 0 {
		n := min(len(ids), 500)
		var out struct {
			Gone []string `json:"gone"`
		}
		if err := r.json(ctx, http.MethodPost, "/api/v1/files/gone", map[string]any{"ids": ids[:n]}, &out, nil); err != nil {
			return nil, err
		}
		for _, id := range out.Gone {
			gone[id] = true
		}
		ids = ids[n:]
	}
	return gone, nil
}

// vaultState is what the state file keeps of such a folder. It is apart from the rest: a version that does not know it finds no base in the
// file, says that it is damaged, and does nothing.
type vaultState struct {
	Box  string           `json:"box"` // the vault it went to
	Sent map[string]Entry `json:"sent"`
}

// sameVault looks whether the vault there is the one this computer seals for, and still wants what it sends.
func (e *Engine) sameVault(ctx context.Context) error {
	d := e.F.Vault
	if !d.Whole() {
		return ErrVaultPassword
	}
	var h *vaultdrop.Header
	var at vaultAt
	err := e.unlocked(func() (err error) {
		h, at, err = e.R.vaultHeader(ctx)
		return err
	})
	if errors.Is(err, ErrNoVault) && len(e.base) > 0 {
		return errors.New("The vault is gone from the server. Set one up in the app or on the web, then enter its password here.")
	}
	if err != nil {
		return err
	}
	if !d.IsFor(h) {
		return ErrOtherVault
	}
	if on, known := h.Listed(d); known && !on {
		return ErrVaultRemoved
	}
	e.boxBegan = at.Began
	if !d.Noted(h) { // its password was changed: noted, or a recovery key changed later would make it look like another vault
		e.F.Vault = d.As(h)
		if e.renewed != nil {
			e.renewed(e.F.Vault)
		}
	}
	return nil
}

// intoVault runs one pass. The caller holds e.mu.
func (e *Engine) intoVault(ctx context.Context) error {
	e.review = nil // nothing is deleted, so there is nothing to ask
	if !e.F.Vault.Whole() {
		return ErrVaultPassword
	}
	if box := e.F.Vault.BoxName(); e.box != box { // the vault was started over since: what went to the one before, nobody has any more
		e.base, e.box = map[string]Entry{}, box
	}
	if err := e.sameFolder(); err != nil {
		return err
	}
	if err := e.putAside(); err != nil {
		return err
	}
	e.prepare()
	loc, err := e.scanLocal()
	if err != nil {
		return err
	}
	if err := e.sameVault(ctx); err != nil {
		return err
	}
	e.told = map[string]string{}
	head, at, _, back, err := e.journal(ctx)
	told := e.told
	if e.told = nil; err != nil {
		return err
	}
	if err := e.stillInVault(ctx, told, back); err != nil {
		return err
	}
	e.forgetMissing(loc)
	todo, work := map[string]int64{}, Work{}
	all := map[string]bool{}
	for p, l := range loc {
		b, known := e.base[p]
		switch {
		case e.blind(p):
		case l.dir:
			e.base[p] = Entry{Dir: true}
		case known && b.Unnamed == "" && e.asSent(p, b, l):
		default:
			all[p], todo[p] = true, l.size
			work.Files++
			work.Bytes += l.size
		}
	}
	if len(all) > 0 {
		if err := e.sealAll(ctx, loc, all, todo, work); err != nil {
			e.noteTail(ctx)
			e.save()
			return err
		}
	}
	e.noteInodes()
	e.noteCtimes(loc)
	e.cursor, e.atHead = head, at
	e.noteTail(ctx)
	return e.save()
}

// asSent says whether p is what went to the vault, and notes how it looks now. It is read for that when it cannot be told from the outside:
// a file saved a moment before it was sent, or one with only a new date.
func (e *Engine) asSent(p string, b Entry, l *local) bool {
	if asRead(b, l) {
		return true
	}
	if b.Dir || b.Size != l.size {
		return false
	}
	if hash, err := e.hashOf(p, l); err != nil || hash != b.Hash {
		return false
	}
	b.Mtime, b.Ctime, b.Ino = l.mtime, l.ctime, 0
	if l.read != 0 {
		b.Read = l.read
	}
	e.base[p] = b
	return true
}

func (e *Engine) sealAll(ctx context.Context, loc map[string]*local, all map[string]bool, todo map[string]int64, work Work) error {
	folder, err := e.vaultFolder(ctx)
	if err != nil {
		return err
	}
	// Once more, now that the folder is known: what is made anew between the two is another folder, and does not get what is for this vault.
	if err := e.sameVault(ctx); err != nil {
		return err
	}
	paths, _ := e.inOrder(all)
	moved, noWork := e.tellWork(todo, work)
	defer noWork()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	err = e.each(ctx, stop, paths, e.steps(ctx, len(paths)), func(p string) {
		if err := e.sealOne(ctx, p, loc[p], folder); err != nil {
			e.problem(p, words(err))
		}
		moved(p)
	}, func(string) bool { return true })
	if err == nil && e.Progress != nil {
		e.Progress(len(paths), len(paths))
	}
	return err
}

// stillInVault follows what became there of what went: by the journal, which says it of each file by its number. told is what the journal
// said since the last pass.
func (e *Engine) stillInVault(ctx context.Context, told map[string]string, back bool) error {
	var ids []string
	files, gone := 0, 0
	for p, b := range e.base {
		if b.Dir {
			continue
		}
		switch told[b.NodeID] {
		case "":
		case "trash", "purge":
			b.Gone = true
		default:
			b.Gone = false
		}
		if e.lost[b.NodeID] && !b.Gone { // the server never got to keep it
			delete(e.base, p)
			continue
		}
		e.base[p] = b
		if files++; b.Gone {
			gone++
		}
		ids = append(ids, b.NodeID)
	}
	all := files > 0 && gone == files
	if back {
		e.problem("", "The server is as it was some time ago. Missing files will be sent again.")
	}
	if back && len(ids) > 0 || all {
		var not map[string]bool
		if err := e.unlocked(func() (err error) {
			not, err = e.R.goneOf(ctx, ids)
			return err
		}); err != nil {
			return err
		}
		all = all && len(not) >= len(ids)
		for p, b := range e.base {
			if !b.Dir && not[b.NodeID] && (all || back && !b.Gone) {
				delete(e.base, p)
			}
		}
	}
	e.back = false
	e.forgetLost()
	return nil
}

// vaultFolder is where on the server the vault keeps its sealed files. Its name is the vault's own, and nobody else can take it.
func (e *Engine) vaultFolder(ctx context.Context) (string, error) {
	var n Node
	err := e.unlocked(func() error {
		root, err := e.R.Root(ctx)
		if err != nil {
			return err
		}
		if n, err = e.R.Mkdir(ctx, root, "KeptBox Vault"); err != nil {
			return err
		}
		if n.ID == "" || !n.IsDir() || n.ParentID == nil || *n.ParentID != root || fold(n.Name) != fold("KeptBox Vault") {
			return errors.New("the server made another folder than the one asked for")
		}
		return nil
	})
	return n.ID, err
}

// sealOne has the vault get p as it is here. The caller holds e.mu.
func (e *Engine) sealOne(ctx context.Context, p string, l *local, folder string) error {
	d := e.F.Vault
	b := e.base[p]
	if b.Dir {
		b = Entry{}
	}
	if b.Unnamed != "" { // it is there, but could not be told what it is
		switch err := e.nameOne(ctx, p, b); {
		case IsStatus(err, http.StatusNotFound):
			delete(e.base, p)
			b = Entry{}
		case err != nil:
			return err
		default:
			if b = e.base[p]; asRead(b, l) {
				return nil
			}
		}
	}
	if emptied(b, l) {
		return errEmptied
	}
	f, err := os.Open(e.abs(p))
	if err != nil {
		return err
	}
	defer f.Close()
	asListed := func() bool {
		fi, err := f.Stat()
		return err == nil && fi.Mode().IsRegular() && fi.Size() == l.size && fi.ModTime().UnixNano() == l.mtime
	}
	if !asListed() {
		return errors.New("it changed while it was looked at; the next pass sends it")
	}
	now := Entry{NodeID: b.NodeID, Rev: b.Rev, Size: l.size, Mtime: l.mtime, Ctime: l.ctime, Read: time.Now().UnixNano(), Said: b.Said, Name: b.Name, Gone: b.Gone}
	var s *vaultdrop.Sealed
	if err := e.transfer(p, func() (err error) {
		s, err = vaultdrop.Seal(ctx, f, l.size)
		return err
	}); err != nil {
		return err
	}
	if !asListed() {
		return errors.New("it changed while it was looked at; the next pass sends it")
	}
	if err := e.transfer(p, func() error { return writeOut(f) }); err != nil {
		return err
	}
	now.Hash = s.Plain
	if b.NodeID != "" && b.Hash == s.Plain { // only its date is new
		e.base[p] = now
		return nil
	}
	// The vault keeps the one with the later date of two under one name. A program may give a file an older one with other bytes in it.
	now.Said = time.Unix(0, l.mtime).UnixMilli()
	if b.NodeID != "" && b.Said >= now.Said {
		now.Said = b.Said + 1
	}
	dir := path.Dir(p)
	if dir == "." {
		dir = ""
	}
	meta := vaultdrop.Meta{Name: path.Base(p), Folder: path.Join(e.F.Place, dir), Mtime: now.Said}
	name, err := d.Name(s.Meta(meta)) // before anything goes: too long for the vault, it would be there without a name
	if err != nil {
		return err
	}
	want := place{Parent: folder, Hash: s.Plain, Size: l.size, Mtime: l.mtime, Name: randomName(), At: time.Now().UnixMilli()}
	if had, ok := e.places.get(p); ok {
		if old, err := d.Kept(had.Sealed); err == nil && old.Same(s) && had.Parent == folder && had.Name != "" {
			s, want = old, had
			if name, err = d.Name(s.Meta(meta)); err != nil {
				return err
			}
		} else {
			e.transfer(p, func() error { e.R.letGo(ctx, had.Location); return nil })
			e.places.put(p, nil)
		}
	}
	if l.size >= placeFrom && want.Sealed == "" {
		if want.Sealed, err = d.Keep(s); err != nil {
			return err
		}
	}
	n, err := e.sendSealed(ctx, p, l, f, s, want)
	if err != nil {
		return err
	}
	was := b
	now.NodeID, now.Rev, now.Gone, now.Unnamed = n.ID, n.Rev, false, name
	e.base[p] = now
	if err := e.nameOne(ctx, p, now); err != nil {
		return err // it is known, and named in the next pass
	}
	e.report.Uploaded++
	if was.NodeID != "" && was.Name != "" && !was.Gone {
		e.wrote = true
		e.transfer(p, func() error { return e.R.trashDropped(ctx, was.NodeID, was.Name) }) // else the vault does it when it is opened
	}
	return nil
}

// sendSealed uploads s, and looks whether the server has just that.
func (e *Engine) sendSealed(ctx context.Context, p string, l *local, f *os.File, s *vaultdrop.Sealed, want place) (n Node, err error) {
	tctx, ended := e.began(ctx, p, true, s.Size())
	defer ended()
	e.wrote = true
	from := s.Source(tctx, f)
	loc := want.Location
	var id string
	err = e.transfer(p, func() error {
		// Without the file's date: the server would learn it.
		id, err = e.R.upload(tctx, want.Parent, want.Name, sealedBody{from.At(0), from}, s.Size(), time.Time{}, nil, loc, func(at string) {
			if loc = at; at == "" {
				e.places.put(p, nil)
			} else if want.Sealed != "" {
				want.Location, want.At = at, time.Now().UnixMilli()
				e.places.put(p, &want)
			}
		})
		if broken := from.Broken(); broken != nil { // it is another file by now: what is there of it is of no use, and its key is not used again
			if loc != "" {
				e.R.letGo(ctx, loc)
			}
			e.places.put(p, nil)
			return broken
		}
		if err == nil {
			e.places.put(p, nil)
		}
		return err
	})
	if err != nil {
		return n, err
	}
	e.sent = append(e.sent, id)
	if n, err = e.getNode(ctx, p, id); err != nil {
		return n, err
	}
	if n.ID != id || n.IsDir() || n.Name != want.Name || n.ParentID == nil || *n.ParentID != want.Parent {
		return n, errors.New("the server has something else in its place. The next pass will check again")
	}
	if n.Hash() != s.Sum || n.Size != s.Size() {
		e.transfer(p, func() error { return e.R.Trash(ctx, n.ID, n.Rev) }) // it is the one just made: no other has this name
		return n, errors.New("the server has different bytes. The next pass will check again")
	}
	return n, nil
}

// sealedBody is a sealed file on its way (anywhere).
type sealedBody struct {
	io.Reader
	*vaultdrop.Source
}

// nameOne tells the vault what b is.
func (e *Engine) nameOne(ctx context.Context, p string, b Entry) error {
	if err := e.transfer(p, func() error { return e.R.nameInVault(ctx, b.NodeID, b.Unnamed, e.boxBegan) }); err != nil {
		return err
	}
	b.Name, b.Unnamed = vaultdrop.SumOf(b.Unnamed), ""
	e.base[p] = b
	return nil
}

// randomName is a sealed file's name on the server, as the apps give it: it says nothing.
func randomName() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b) + ".kbv"
}

// vaultName is what this computer is called on the vault's list: its own name there, or one that is nobody's, whose folder is nobody's. Two
// computers of one name would otherwise send to the same places, and the files of one would take the place of the other's.
func vaultName(v *vaultdrop.Vault, d *vaultdrop.Dropper, device string) (string, error) {
	devices, err := v.Devices()
	if err != nil {
		return "", err
	}
	if i := slices.IndexFunc(devices, func(o vaultdrop.Device) bool { return o.Key == d.Key() }); i >= 0 && PlainFolder(devices[i].Name) {
		return devices[i].Name, nil
	}
	device = plainName(device, "Computer")
	for i := 1; ; i++ {
		name := numbered(device, i)
		if !slices.ContainsFunc(devices, func(o vaultdrop.Device) bool {
			return fold(o.Name) == fold(name) || slices.ContainsFunc(o.Folders, func(f string) bool {
				return fold(f) != fold(vaultTop) && f != "" && overlap(f, path.Join(vaultTop, name))
			})
		}) {
			return name, nil
		}
	}
}

// vaultPlace is where in the vault a folder goes, beside the others of this computer.
func vaultPlace(name, folder string, others []string) string {
	folder = plainName(folder, "Folder")
	for i := 1; ; i++ {
		at := path.Join(vaultTop, name, numbered(folder, i))
		if !slices.ContainsFunc(others, func(o string) bool { return overlap(o, at) }) {
			return at
		}
	}
}

// vaultTop is the vault's folder that backups go to, as the phone app's.
const vaultTop = "Backups"

func numbered(name string, i int) string {
	if i == 1 {
		return name
	}
	return fmt.Sprintf("%s (%d)", name, i)
}

// overlap says whether one of two places in the vault is in the other.
func overlap(a, b string) bool {
	a, b = fold(a), fold(b)
	return a == b || a == "" || b == "" || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// PlainFolder says whether name can be one folder's in the vault.
func PlainFolder(name string) bool { return !strings.Contains(name, "/") && vaultdrop.PlainPath(name) }

func plainName(name, or string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name))
	if !PlainFolder(name) {
		return or
	}
	return cmp.Or(name, or)
}

// --- The client's part ----------------------------------------------------------

var (
	// ErrVaultWrong is what a wrong password says.
	ErrVaultWrong = errors.New("Wrong vault password.")
	errVaultOther = errors.New("A folder that goes into the vault cannot be changed to another way. Stop backing it up, and add it again.")
	errVaultSee   = errors.New("What is in the vault cannot be shared, and it has no older versions to show.")
	errVaultFull  = errors.New("The vault's list of devices is full. Remove one there first.")
)

// The key this computer drops into the vault with is in the system's keyring under its own public half: another KeptBox on this computer has
// another. Taken for each other, what one sends would be signed by the other, for folders that are not its own, and the vault would refuse it.
func vaultAccount(key string) string { return "vault " + key }

// readVaultKey gets it back at a start. Without it nothing goes into the vault, and the folders say so.
func (c *Client) readVaultKey() {
	if c.s.Vault != nil || c.s.VaultKey == "" {
		return
	}
	text, err := keyring.Get(vaultAccount(c.s.VaultKey))
	if err != nil {
		return
	}
	var d vaultdrop.Dropper
	if json.Unmarshal([]byte(text), &d) == nil && d.Whole() && d.Key() == c.s.VaultKey {
		c.s.Vault, c.vaultStored = &d, text
	}
}

// keepVaultKey puts it into the keyring, or leaves it in s, which goes into the person's own file. c.mu is held.
func (c *Client) keepVaultKey(s *Settings) {
	if s.Vault == nil {
		return // none, or one that could not be read: it may be there at the next start
	}
	b, err := json.Marshal(s.Vault)
	if err != nil {
		return
	}
	key := s.Vault.Key()
	if text := string(b); text != c.vaultStored {
		if keyring.Set(vaultAccount(key), text) != nil {
			c.s.VaultKey, s.VaultKey = key, key
			return
		}
		if c.s.VaultKey != "" && c.s.VaultKey != key {
			keyring.Delete(vaultAccount(c.s.VaultKey))
		}
		c.vaultStored = text
	}
	c.s.VaultKey, s.VaultKey = key, key
	s.Vault = nil
}

func (c *Client) vaultKey() *vaultdrop.Dropper {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.s.Vault
}

func (c *Client) renewVaultKey(d *vaultdrop.Dropper) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.s.Vault = d
	c.save()
}

// KeepInVault backs the folder local up into the vault from now on. The password opens the vault this once, to write this computer on its
// list, and is not kept.
func (c *Client) KeepInVault(ctx context.Context, local, password string, what Choice) error {
	if fi, err := os.Stat(local); err != nil || !fi.IsDir() {
		return ErrNoFolder
	}
	local, err := canonical(local)
	if err != nil {
		return err
	}
	c.lockWindow(false)
	defer c.work.Unlock()
	for _, p := range c.Settings().Folders {
		if l, err := canonical(p.Local); err == nil && (within(local, l) || within(l, local)) {
			return ErrOverlapHere
		}
	}
	id := make([]byte, 8)
	rand.Read(id)
	return c.joinVault(ctx, password, &Pair{Local: local, RemoteID: vaultID + hex.EncodeToString(id), Way: InVault}, what)
}

// VaultAgain lets the folders that go into the vault go on, once its password is typed again (AsksVaultPassword).
func (c *Client) VaultAgain(ctx context.Context, password string) error {
	c.lockWindow(false)
	defer c.work.Unlock()
	return c.joinVault(ctx, password, nil, Choice{})
}

// joinVault writes this computer on the vault's list, with the folders it may put things into, and then keeps what was made for it. The
// caller holds c.work.
func (c *Client) joinVault(ctx context.Context, password string, add *Pair, what Choice) error {
	r, now := c.Remote(), c.Settings()
	if r == nil {
		return errors.New("not signed in")
	}
	var places []string
	for _, p := range now.Folders {
		if p.Sealed() {
			places = append(places, p.RemotePath)
		}
	}
	var d *vaultdrop.Dropper
	for try := 0; ; try++ {
		h, at, err := r.vaultHeader(ctx)
		if err != nil {
			return err
		}
		// Opened each time: what is written on the list is only ever for the vault that was read just now.
		v, err := h.Open(password)
		if errors.Is(err, vaultdrop.ErrPassword) {
			return ErrVaultWrong
		}
		if err != nil {
			return ErrVaultUnsafe
		}
		if d = c.vaultKey(); v.Fits(d) {
			d = d.As(h)
		} else {
			d = v.NewDropper()
		}
		name, err := vaultName(v, d, now.Device)
		if err != nil {
			return ErrVaultUnsafe
		}
		mine := places
		if add != nil {
			add.RemotePath = vaultPlace(name, filepath.Base(add.Local), places)
			mine = append(slices.Clone(places), add.RemotePath)
		}
		text, err := v.With(d, name, mine)
		if errors.Is(err, vaultdrop.ErrFull) {
			return errVaultFull
		}
		if err != nil {
			return ErrVaultUnsafe
		}
		err = r.putVaultHeader(ctx, text, at.Revision)
		if err == nil {
			break
		}
		if !IsStatus(err, http.StatusPreconditionFailed) && !IsStatus(err, http.StatusConflict) || try >= 4 {
			return err
		}
	}
	c.mu.Lock()
	if c.remote != r {
		c.mu.Unlock()
		return errors.New("not signed in")
	}
	was := c.s
	c.s.Vault = d
	if add != nil {
		c.s.Folders = append(slices.Clone(c.s.Folders), *add)
		c.setFiles(add.RemoteID, what)
		c.s.Paused, c.s.PausedUntil = false, 0
	}
	err := c.save()
	if err != nil {
		c.goBack(was)
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	c.set(func(s *Status) { s.State = c.stateNow(); s.Err = "" })
	c.SyncNow()
	return nil
}

func (r *Remote) putVaultHeader(ctx context.Context, text string, rev int64) error {
	return r.json(ctx, http.MethodPut, "/api/v1/me/vault", map[string]any{"header": text, "revision": rev}, nil, nil)
}
