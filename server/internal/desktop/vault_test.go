package desktop_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/vaultdrop"
	"github.com/keptbox/keptbox/server/internal/vaultdrop/vaulttest"
)

const vaultPassword = "a şifre of the vault"

// safe is a person's vault on w's server, a computer that backs up into it, and all that was ever asked of the server.
type safe struct {
	*world
	v      *vaulttest.Vault
	c      *desktop.Client
	mu     sync.Mutex
	asked  []string // the requests, with what is in them
	before func(q *http.Request) (*http.Response, error)
	stop   func()
}

func newSafe(t *testing.T) *safe {
	s := &safe{world: newWorld(t)}
	var header string
	s.v, header = vaulttest.New(vaultPassword)
	s.put(header)
	s.c = s.client()
	s.listen()
	return s
}

// listen has every request of the client noted, and before may answer in the server's place.
func (s *safe) listen() {
	s.c.UseHTTP(&http.Client{Transport: roundTrip(func(q *http.Request) (*http.Response, error) {
		said := q.Method + " " + q.URL.String() + " " + fmt.Sprint(q.Header)
		if q.Body != nil {
			b, err := io.ReadAll(q.Body)
			q.Body.Close()
			if err != nil {
				return nil, err
			}
			said += "\n" + string(b)
			q.Body = io.NopCloser(bytes.NewReader(b))
		}
		s.mu.Lock()
		s.asked = append(s.asked, said)
		before := s.before
		s.mu.Unlock()
		if before != nil {
			if res, err := before(q); res != nil || err != nil {
				return res, err
			}
		}
		return http.DefaultTransport.RoundTrip(q)
	})})
}

// first has f see each request before the server does.
func (s *safe) first(f func(q *http.Request) (*http.Response, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before = f
}

func (s *safe) header() (string, int64) {
	s.t.Helper()
	h, err := s.d.VaultHeader(s.ctx, s.user.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	if h.Header == nil {
		return "", 0
	}
	return *h.Header, h.Revision
}

func (s *safe) put(header string) {
	s.t.Helper()
	_, rev := s.header()
	if _, err := s.d.SetVaultHeader(s.ctx, s.user.ID, header, rev); err != nil {
		s.t.Fatal(err)
	}
}

func (s *safe) keep() {
	s.t.Helper()
	if err := s.c.KeepInVault(s.ctx, s.local, vaultPassword, desktop.Choice{}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *safe) pair() desktop.Pair {
	s.t.Helper()
	fs := s.c.Settings().Folders
	if len(fs) != 1 {
		s.t.Fatalf("%+v", fs)
	}
	return fs[0]
}

// pass makes one, and says what it could not do.
func (s *safe) pass() string {
	s.c.Pass(s.ctx)
	st := s.c.Status()
	return strings.TrimSpace(st.Err + " " + strings.Join(st.Report.Problems, "; "))
}

func (s *safe) well() {
	s.t.Helper()
	if said := s.pass(); said != "" {
		s.t.Fatal(said)
	}
}

type inVault struct {
	vaulttest.Item
	id, content string
	taken       bool // by the vault: its name is the vault's own
}

// inside is all that the vault has when it is opened, as an app shows it. What it cannot read is a fault.
func (s *safe) inside() (out []inVault) {
	s.t.Helper()
	header, _ := s.header()
	items, err := s.d.VaultItems(s.ctx, s.user.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, it := range items {
		if !strings.HasPrefix(it.Meta, vaultdrop.Prefix) {
			i, err := s.v.Named(it.Meta)
			if err != nil {
				s.t.Fatal(err)
			}
			plain, err := vaulttest.Unseal(i, s.bytes(it.ID))
			if err != nil {
				s.t.Fatal(err)
			}
			out = append(out, inVault{Item: i, id: it.ID, content: string(plain), taken: true})
			continue
		}
		i, err := s.v.Dropped(header, it.Meta)
		if err != nil {
			s.t.Fatalf("the vault cannot read one: %v", err)
		}
		plain, err := vaulttest.Unseal(i, s.bytes(it.ID))
		if err != nil {
			s.t.Fatalf("%s does not open: %v", i.Path(), err)
		}
		out = append(out, inVault{Item: i, id: it.ID, content: string(plain)})
	}
	return out
}

func (s *safe) bytes(id string) []byte {
	s.t.Helper()
	f, _, err := s.d.Open(s.ctx, s.user.ID, id)
	if err != nil {
		s.t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		s.t.Fatal(err)
	}
	return b
}

// paths is what is in the vault below the folder's place, with what is in it. Two of one name are told apart by a star.
func (s *safe) paths() map[string]string {
	s.t.Helper()
	out := map[string]string{}
	for _, i := range s.inside() {
		p, below := strings.CutPrefix(i.Path(), s.pair().RemotePath+"/")
		if !below {
			s.t.Fatalf("%s is outside its place", i.Path())
		}
		for out[p] != "" {
			p += "*"
		}
		out[p] = i.content
	}
	return out
}

func (s *safe) holds(want map[string]string) {
	s.t.Helper()
	if got := s.paths(); !maps.Equal(got, want) {
		short := func(m map[string]string) (out []string) {
			for _, k := range slices.Sorted(maps.Keys(m)) {
				out = append(out, fmt.Sprintf("%s=%d:%.12q", k, len(m[k]), m[k]))
			}
			return out
		}
		s.t.Fatalf("in the vault: %v\nnot:          %v", short(got), short(want))
	}
}

// loose are the files in the vault's folder on the server that have no name there: nobody would ever see them, and they take room.
func (s *safe) loose() (n int) {
	s.t.Helper()
	s.db.QueryRow(`SELECT count(*) FROM nodes WHERE kind = 'file' AND trashed_at IS NULL AND name LIKE '%.kbv' AND id NOT IN (SELECT node_id FROM vault_items)`).Scan(&n)
	return n
}

// secret fails when any of these words went to the server, or lies on it.
func (s *safe) secret(words ...string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range words {
		for _, a := range s.asked {
			if strings.Contains(a, w) {
				s.t.Fatalf("%q went to the server: %.200q", w, a)
			}
		}
		filepath.WalkDir(s.data, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if b, _ := os.ReadFile(p); strings.Contains(p, w) || bytes.Contains(b, []byte(w)) {
					s.t.Errorf("%q lies on the server in %s", w, filepath.Base(p))
				}
			}
			return nil
		})
	}
}

// --- What it is for -------------------------------------------------------------

func TestAFolderGoesIntoTheLockedVault(t *testing.T) {
	s := newSafe(t)
	big := strings.Repeat("a long secret of the family. ", 90000) // three chunks
	s.write("letters/grandmother.txt", "a short secret of the family")
	s.write("empty.txt", "")
	s.write("ğüş/çok özel <1> & 2.txt", big)
	s.write("report.docx", "first draft")
	for _, name := range []string{"letters/grandmother.txt", "empty.txt", "ğüş/çok özel <1> & 2.txt", "report.docx"} {
		if err := os.Chtimes(filepath.Join(s.local, filepath.FromSlash(name)), time.Time{}, time.Now().Add(-30*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	s.keep()
	p := s.pair()
	if !p.Sealed() || p.Way != desktop.InVault || !strings.HasPrefix(p.RemotePath, "Backups/") || path.Base(p.RemotePath) != filepath.Base(s.local) {
		t.Fatalf("%+v", p)
	}
	s.well()
	want := map[string]string{"letters/grandmother.txt": "a short secret of the family", "empty.txt": "", "ğüş/çok özel <1> & 2.txt": big, "report.docx": "first draft"}
	s.holds(want)
	if files, _, _ := s.c.KeptIn(p.RemoteID); files != 4 || s.loose() != 0 {
		t.Fatalf("%d are said to be kept, %d are without a name", files, s.loose())
	}
	for _, i := range s.inside() {
		fi, err := os.Stat(filepath.Join(s.local, strings.TrimPrefix(i.Path(), p.RemotePath+"/")))
		if err != nil || i.Mtime != fi.ModTime().UnixMilli() || i.From != strings.Split(p.RemotePath, "/")[1] {
			t.Fatalf("%+v %v", i.Item, err)
		}
		n, err := s.d.Get(s.ctx, s.user.ID, i.id)
		if err != nil || n.Mtime < time.Now().Add(-time.Hour).UnixMilli() {
			t.Fatalf("the server knows the file's date: %v", err)
		}
	}
	s.secret("secret of the family", "grandmother", "report.docx", "first draft", "letters", "çok özel", vaultPassword, "KBV1 password")

	// Nothing new: nothing goes, also after a start.
	s.rested()
	c, err := desktop.Open(s.c.SettingsFile())
	if err != nil {
		t.Fatal(err)
	}
	s.c = c
	s.listen()
	s.well()
	s.rested()

	// Changed, it goes; the one before is in the trash. Deleted or renamed here, what is in the vault stays.
	s.write("report.docx", "second draft")
	s.write("letters/new.txt", "one more")
	s.rm("empty.txt")
	s.mv("letters/grandmother.txt", "letters/grandma.txt")
	s.well()
	want["report.docx"], want["letters/new.txt"], want["letters/grandma.txt"] = "second draft", "one more", want["letters/grandmother.txt"]
	s.holds(want)
	if items, err := s.d.ListTrash(s.ctx, s.user.ID); err != nil || len(items) != 1 {
		t.Fatalf("%d in the trash, not the one draft: %v", len(items), err)
	}
	s.rested()
}

// rested makes two passes that have nothing to send, and says when one sent something all the same.
func (s *safe) rested() {
	s.t.Helper()
	for range 2 {
		s.mu.Lock()
		s.asked = nil
		s.mu.Unlock()
		s.well()
		s.mu.Lock()
		for _, a := range s.asked {
			if !strings.HasPrefix(a, "GET ") {
				s.t.Errorf("sent with nothing new: %.150s", a)
			}
		}
		s.mu.Unlock()
	}
}

// The vault took them in when it was opened: they are its own by now. What changes here comes beside it, dated later whatever the date of
// the file, and the vault keeps the later one.
func TestWhatTheVaultTookInIsLeftToIt(t *testing.T) {
	s := newSafe(t)
	s.dated("a.txt", "one")
	s.keep()
	s.well()
	first := s.inside()[0]
	if err := s.d.SetVaultItem(s.ctx, s.user.ID, first.id, s.v.Own(first.Item), 0); err != nil {
		t.Fatal(err)
	}
	s.swap("a.txt", "two") // a program that puts the old date back
	s.well()
	var dropped []inVault
	for _, i := range s.inside() {
		if !i.taken {
			dropped = append(dropped, i)
		}
	}
	if len(dropped) != 1 || dropped[0].content != "two" || dropped[0].Mtime <= first.Mtime {
		t.Fatalf("%+v", dropped)
	}
	if _, err := s.d.Get(s.ctx, s.user.ID, first.id); err != nil {
		t.Fatalf("what is the vault's was taken away: %v", err)
	}
	// Back to what it was, under the same date again: that is the newest now.
	s.swap("a.txt", "one")
	s.well()
	for _, i := range s.inside() {
		if !i.taken && (i.content != "one" || i.Mtime <= dropped[0].Mtime) {
			t.Fatalf("%+v %q", i.Item, i.content)
		}
	}
}

func TestDeletedInTheVaultItStaysDeleted(t *testing.T) {
	s := newSafe(t)
	for _, n := range []string{"a", "b", "c"} {
		s.write(n+".txt", n)
	}
	s.keep()
	s.well()
	gone := func(names ...string) {
		for _, i := range s.inside() {
			if slices.Contains(names, i.Name) {
				n, err := s.d.Get(s.ctx, s.user.ID, i.id)
				if err == nil {
					err = errors.Join(s.d.Trash(s.ctx, s.user.ID, i.id, n.Rev), s.d.Purge(s.ctx, s.user.ID, i.id))
				}
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	gone("a.txt", "b.txt")
	s.well()
	s.holds(map[string]string{"c.txt": "c"})
	if files, _, _ := s.c.KeptIn(s.pair().RemoteID); files != 1 {
		t.Fatalf("%d are said to be kept", files)
	}
	s.write("a.txt", "a, changed")
	s.well()
	s.holds(map[string]string{"c.txt": "c", "a.txt": "a, changed"})
	// All of it gone, as by a mistake: all goes again, as from a phone.
	gone("a.txt", "c.txt")
	s.well()
	s.holds(map[string]string{"a.txt": "a, changed", "b.txt": "b", "c.txt": "c"})
}

func TestTwoFoldersAndTwoComputersOfOneName(t *testing.T) {
	s := newSafe(t)
	s.write("a.txt", "from the first")
	s.keep()
	other := filepath.Join(t.TempDir(), filepath.Base(s.local)) // a folder of the same name elsewhere
	os.Mkdir(other, 0o755)
	os.WriteFile(filepath.Join(other, "a.txt"), []byte("from the other folder"), 0o644)
	if err := s.c.KeepInVault(s.ctx, other, vaultPassword, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	second := s.client()
	third := t.TempDir()
	os.WriteFile(filepath.Join(third, "a.txt"), []byte("from the other computer"), 0o644)
	if err := second.KeepInVault(s.ctx, third, vaultPassword, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	s.well()
	second.Pass(s.ctx)
	at := map[string]string{}
	for _, i := range s.inside() {
		at[i.Path()] = i.content
	}
	if len(at) != 3 {
		t.Fatalf("they took each other's places: %v", at)
	}
	header, _ := s.header()
	if d := s.v.Devices(header); len(d) != 2 {
		t.Fatalf("%v", d)
	}
	// A folder in one that goes already does not.
	in := filepath.Join(s.local, "in")
	os.Mkdir(in, 0o755)
	if err := s.c.KeepInVault(s.ctx, in, vaultPassword, desktop.Choice{}); !errors.Is(err, desktop.ErrOverlapHere) {
		t.Fatal(err)
	}
	if err := s.c.Keep(desktop.Pair{Local: in, RemoteID: s.synced.ID, Way: desktop.Up}, nil, desktop.Choice{}); !errors.Is(err, desktop.ErrOverlapHere) {
		t.Fatal(err)
	}
	// Beside it, one that is kept in sync as ever.
	plain := t.TempDir()
	os.WriteFile(filepath.Join(plain, "p.txt"), []byte("plain"), 0o644)
	if err := s.c.Keep(desktop.Pair{Local: plain, RemoteID: s.synced.ID, RemotePath: "Laptop"}, nil, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	s.well()
	if s.there()["p.txt"] != "plain" || len(s.inside()) != 3 {
		t.Fatal(s.there())
	}
	// Stopped and added again: the same computer, the same place.
	was := s.c.Settings().Folders[0]
	if err := s.c.Forget(was.RemoteID); err != nil {
		t.Fatal(err)
	}
	if err := s.c.KeepInVault(s.ctx, s.local, vaultPassword, desktop.Choice{}); err != nil {
		t.Fatal(err)
	}
	if now := s.c.Settings().Folders[2]; now.RemotePath != was.RemotePath || now.RemoteID == was.RemoteID {
		t.Fatalf("%+v, not %+v", now, was)
	}
}

// A phone on the list has this computer's name, and its folders are elsewhere: they are two devices, or one could not be removed alone.
func TestAPhoneOfTheComputersName(t *testing.T) {
	s := newSafe(t)
	name := s.c.Settings().Device
	header, _ := s.header()
	key := make([]byte, 32)
	key[0] = 9
	s.put(s.v.With(header, base64.StdEncoding.EncodeToString(key), strings.ToUpper(name), []string{"Photos/Camera"}, true))
	s.keep()
	header, _ = s.header()
	d := s.v.Devices(header)
	if _, ok := d[name+" (2)"]; !ok || len(d) != 2 || s.pair().RemotePath != "Backups/"+name+" (2)/"+filepath.Base(s.local) {
		t.Fatalf("%v, at %s", d, s.pair().RemotePath)
	}
	s.write("a.txt", "a")
	s.well()
}

func TestAWrongPasswordAndNoVault(t *testing.T) {
	s := newSafe(t)
	header, _ := s.header()
	for _, password := range []string{"", "not it", vaultPassword + " "} {
		if err := s.c.KeepInVault(s.ctx, s.local, password, desktop.Choice{}); !errors.Is(err, desktop.ErrVaultWrong) {
			t.Fatal(password, err)
		}
	}
	if now, _ := s.header(); now != header || len(s.c.Settings().Folders) != 0 {
		t.Fatal("something was changed all the same")
	}
	if err := s.c.KeepInVault(s.ctx, filepath.Join(s.local, "none"), vaultPassword, desktop.Choice{}); !errors.Is(err, desktop.ErrNoFolder) {
		t.Fatal(err)
	}
	if err := s.d.SetVaultAppOnly(s.ctx, s.user.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.c.KeepInVault(s.ctx, s.local, vaultPassword, desktop.Choice{}); !errors.Is(err, desktop.ErrVaultAppOnly) {
		t.Fatal(err)
	}
	if err := s.d.DeleteVault(s.ctx, s.user.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.c.KeepInVault(s.ctx, s.local, vaultPassword, desktop.Choice{}); !errors.Is(err, desktop.ErrNoVault) {
		t.Fatal(err)
	}
}

// Somebody else writes on the list meanwhile (a phone is added): both are on it.
func TestTheListIsWrittenByTwoAtOnce(t *testing.T) {
	s := newSafe(t)
	added := 0
	s.first(func(q *http.Request) (*http.Response, error) {
		if q.Method == "PUT" && strings.HasSuffix(q.URL.Path, "/me/vault") && added < 2 {
			added++
			header, _ := s.header()
			key := make([]byte, 32)
			key[0] = byte(added)
			b, _ := json.Marshal(key)
			s.put(s.v.With(header, strings.Trim(string(b), `"`), fmt.Sprint("Phone ", added), []string{"Backups/Camera"}, true))
		}
		return nil, nil
	})
	s.keep()
	header, _ := s.header()
	if d := s.v.Devices(header); len(d) != 3 || added != 2 {
		t.Fatalf("%v", d)
	}
	s.write("a.txt", "a")
	s.well()
	s.holds(map[string]string{"a.txt": "a"})
}

// --- When it must not go --------------------------------------------------------

// Each of these is a vault the files are not for, or that does not want them. Nothing goes then, sealed or not, and it is said.
func TestNothingGoesToAnotherVault(t *testing.T) {
	for name, c := range map[string]struct {
		change func(s *safe)
		says   string
		mends  bool // the password, typed again
	}{
		"started over": {func(s *safe) {
			s.d.DeleteVault(s.ctx, s.user.ID)
			var header string
			s.v, header = vaulttest.New(vaultPassword)
			s.put(header)
		}, desktop.ErrOtherVault.Error(), true},
		"gone": {func(s *safe) { s.d.DeleteVault(s.ctx, s.user.ID) }, "The vault is gone from the server.", false},
		"removed from the list": {func(s *safe) {
			header, _ := s.header()
			s.put(s.v.Without(header, strings.Split(s.pair().RemotePath, "/")[1]))
		}, desktop.ErrVaultRemoved.Error(), true},
		"only in the app": {func(s *safe) { s.d.SetVaultAppOnly(s.ctx, s.user.ID, true) }, desktop.ErrVaultAppOnly.Error(), false},
		"made cheap to guess": {func(s *safe) {
			header, _ := s.header()
			s.put(strings.Replace(header, `"m":65536`, `"m":1024`, 1))
		}, desktop.ErrVaultUnsafe.Error(), false},
		"nonsense": {func(s *safe) { s.put("[]") }, desktop.ErrVaultUnsafe.Error(), false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSafe(t)
			s.write("a.txt", "a")
			s.keep()
			s.well()
			c.change(s)
			s.write("b.txt", "b")
			s.mu.Lock()
			s.asked = nil
			s.mu.Unlock()
			if said := s.pass(); !strings.Contains(said, c.says) {
				t.Fatalf("%q", said)
			}
			for _, a := range s.asked {
				if !strings.HasPrefix(a, "GET ") {
					t.Fatalf("sent all the same: %.200s", a)
				}
			}
			if desktop.AsksVaultPassword(s.c.Status().Folders[0].Err) != c.mends {
				t.Fatalf("%+v", s.c.Status().Folders)
			}
			if !c.mends {
				return
			}
			if err := s.c.VaultAgain(s.ctx, "not it"); !errors.Is(err, desktop.ErrVaultWrong) {
				t.Fatal(err)
			}
			if err := s.c.VaultAgain(s.ctx, vaultPassword); err != nil {
				t.Fatal(err)
			}
			s.well()
			s.holds(map[string]string{"a.txt": "a", "b.txt": "b"})
		})
	}
}

func TestANewVaultPasswordChangesNothing(t *testing.T) {
	s := newSafe(t)
	s.write("a.txt", "a")
	s.keep()
	s.well()
	for i, change := range []func(string) string{ // both in the end, one after the other: it is the same vault all the while
		func(h string) string { return s.v.WithPassword(h, "another one") },
		s.v.WithRecovery,
		func(h string) string { return s.v.WithPassword(h, "a third") },
	} {
		header, _ := s.header()
		s.put(change(header))
		s.well()
		s.write(fmt.Sprintf("%d.txt", i), "later")
		s.well()
	}
	s.holds(map[string]string{"a.txt": "a", "0.txt": "later", "1.txt": "later", "2.txt": "later"})
}

// --- Attacks --------------------------------------------------------------------

// A server that was taken over wants the files. It may answer anything.
func TestAHostileServerGetsNothingItCanRead(t *testing.T) {
	const word = "the secret of the family"
	theirs, header := vaulttest.New("the server's own password")
	_ = theirs
	for name, bad := range map[string]func(q *http.Request, m map[string]any) bool{
		"a vault of its own": func(q *http.Request, m map[string]any) bool {
			if _, vault := m["app_only"]; vault {
				m["header"] = header
				return true
			}
			return false
		},
		"a vault of its own, with the marks of the right one": func(q *http.Request, m map[string]any) bool {
			if have, vault := m["header"].(string); vault {
				var right, own map[string]any
				json.Unmarshal([]byte(have), &right)
				json.Unmarshal([]byte(header), &own)
				for _, k := range []string{"by_recovery", "by_password", "dropper_ids"} {
					own[k] = right[k]
				}
				b, _ := json.Marshal(own)
				m["header"] = string(b)
				return true
			}
			return false
		},
		"no list": func(q *http.Request, m map[string]any) bool {
			if have, vault := m["header"].(string); vault {
				var h map[string]any
				json.Unmarshal([]byte(have), &h)
				delete(h, "droppers")
				delete(h, "dropper_ids")
				b, _ := json.Marshal(h)
				m["header"] = string(b)
				return true
			}
			return false
		},
		"another folder for the vault's": func(q *http.Request, m map[string]any) bool {
			if q.Method == "POST" && strings.HasSuffix(q.URL.Path, "/children") {
				m["id"] = "../../etc"
				return true
			}
			return false
		},
		"another file than the one that went": func(q *http.Request, m map[string]any) bool {
			if q.Method == "GET" && strings.Contains(q.URL.Path, "/nodes/") && strings.HasSuffix(fmt.Sprint(m["name"]), ".kbv") {
				m["name"] = "another.kbv"
				return true
			}
			return false
		},
		"another file, with other bytes": func(q *http.Request, m map[string]any) bool { // the person's own, for the program to delete it
			if q.Method == "GET" && strings.Contains(q.URL.Path, "/nodes/") && strings.HasSuffix(fmt.Sprint(m["name"]), ".kbv") {
				m["name"], m["content_hash"], m["rev"] = "wedding.jpg", strings.Repeat("0", 64), 1
				return true
			}
			return false
		},
		"files that are no files": func(q *http.Request, m map[string]any) bool {
			if q.Method == "GET" && strings.Contains(q.URL.Path, "/nodes/") {
				m["kind"], m["content_hash"] = "dir", "00"
				return true
			}
			return false
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSafe(t)
			s.write("grandmother.txt", word)
			s.keep()
			hits, honest := 0, false
			r := s.between(func(res *http.Response) {
				if !honest && res.Request.Method == "DELETE" && strings.Contains(res.Request.URL.Path, "/nodes/") {
					t.Error("it had the program delete what is not its own")
				}
				if !honest && strings.Contains(res.Header.Get("Content-Type"), "json") {
					answer(res, func(m map[string]any) {
						if bad(res.Request, m) {
							hits++
						}
					})
				}
			})
			s.c.SetRemote(r)
			for i := range 3 {
				s.pass()
				s.write("more.txt", word+strings.Repeat("!", i))
			}
			if hits == 0 {
				t.Fatal("nothing was tried")
			}
			s.secret(word, "grandmother", "more.txt")
			// And honest again, all of it is there.
			honest = true
			s.pass()
			s.well()
			if got := s.paths(); got["grandmother.txt"] != word || got["more.txt"] != word+"!!" {
				t.Fatalf("%q", got)
			}
		})
	}
}

// The cut that a hostile server, or a bad line, makes in the middle of an upload, and the file is another by the time it goes on. One key
// must never seal two contents at one place: what is sent again is the same to the byte, or it is under a key of its own.
func TestCutOffAndChangedOneKeySealsOneContent(t *testing.T) {
	size := 12 << 20
	was := bytes.Repeat([]byte("0123456789abcdef"), size/16)
	for _, change := range []string{"nothing", "a byte", "the same date", "shorter"} {
		t.Run(change, func(t *testing.T) {
			s := newSafe(t)
			os.WriteFile(filepath.Join(s.local, "film.mp4"), was, 0o644)
			old := time.Now().Add(-48 * time.Hour)
			os.Chtimes(filepath.Join(s.local, "film.mp4"), old, old)
			s.keep()
			sent := map[string][]byte{} // what came at which place of which upload
			cuts := 0
			s.first(func(q *http.Request) (*http.Response, error) {
				if q.Method != "PATCH" {
					return nil, nil
				}
				b, _ := io.ReadAll(q.Body)
				var at int
				fmt.Sscan(q.Header.Get("Upload-Offset"), &at)
				had := sent[q.URL.Path]
				for i := range min(len(b), max(0, len(had)-at)) {
					if had[at+i] != b[i] {
						t.Errorf("byte %d was sent once as one thing and once as another, under one key", at+i)
						break
					}
				}
				if len(had) < at+len(b) {
					sent[q.URL.Path] = append(had[:min(len(had), at):min(len(had), at)], b...)
				}
				q.Body = io.NopCloser(bytes.NewReader(b))
				if cuts++; cuts > 1 {
					return nil, nil
				}
				// The server gets a part of it, and the program is closed.
				p := q.Clone(q.Context())
				part := b[:5<<20+77]
				p.Body, p.ContentLength = io.NopCloser(bytes.NewReader(part)), int64(len(part))
				if res, err := http.DefaultTransport.RoundTrip(p); err == nil {
					res.Body.Close()
				}
				s.stop()
				return nil, errors.New("the line is cut")
			})
			ctx, stop := context.WithCancel(s.ctx)
			s.stop = stop
			s.c.Pass(ctx)
			s.stop = func() {}
			if len(s.inside()) != 0 || cuts != 1 {
				t.Fatal("it was not cut", cuts)
			}
			now := slices.Clone(was)
			switch change {
			case "a byte":
				now[7<<20] ^= 1
				os.WriteFile(filepath.Join(s.local, "film.mp4"), now, 0o644)
			case "the same date":
				now[1<<20] ^= 1
				os.WriteFile(filepath.Join(s.local, "film.mp4"), now, 0o644)
				os.Chtimes(filepath.Join(s.local, "film.mp4"), old, old)
			case "shorter":
				now = now[:len(now)-1]
				os.WriteFile(filepath.Join(s.local, "film.mp4"), now, 0o644)
			}
			c, err := desktop.Open(s.c.SettingsFile())
			if err != nil {
				t.Fatal(err)
			}
			before := s.before
			s.c = c
			s.listen()
			s.before = before
			s.well()
			if got := s.paths(); len(got) != 1 || got["film.mp4"] != string(now) {
				t.Fatalf("%d, not as it is here", len(got))
			}
			if ups := len(sent); change == "nothing" && ups != 1 || change != "nothing" && ups != 2 {
				t.Fatalf("%d uploads", ups)
			}
		})
	}
}

// A file that is written to while it goes: what arrives is what it was when it was looked at, or nothing.
func TestAFileWrittenToWhileItGoes(t *testing.T) {
	s := newSafe(t)
	was := bytes.Repeat([]byte("0123456789abcdef"), 3<<20/16)
	file := filepath.Join(s.local, "mail.db")
	os.WriteFile(file, was, 0o644)
	s.keep()
	// After it was read for its key, before it is sent.
	s.first(func(q *http.Request) (*http.Response, error) {
		if q.Method == "POST" && strings.HasSuffix(q.URL.Path, "/uploads") {
			f, _ := os.OpenFile(file, os.O_RDWR, 0)
			f.WriteAt([]byte("changed"), 2<<20)
			f.Close()
		}
		return nil, nil
	})
	if said := s.pass(); !strings.Contains(said, "changed while it was sent") {
		t.Fatalf("%q", said)
	}
	if len(s.inside()) != 0 || s.loose() != 0 {
		t.Fatal("a mix of two is in the vault")
	}
	var left int
	if s.db.QueryRow(`SELECT count(*) FROM upload_sessions`).Scan(&left); left != 0 {
		t.Fatalf("%d uploads are left on the server", left)
	}
	s.first(nil)
	s.well()
	copy(was[2<<20:], "changed")
	s.holds(map[string]string{"mail.db": string(was)})
}

// Whoever has the computer has the settings, the keyring and the state. They can add files, and read none of the vault's.
func TestWhatLiesOnTheComputerOpensNothing(t *testing.T) {
	ring := &desktop.MemoryKeyring{Kept: map[string]string{}}
	desktop.UseKeyring(ring)
	defer desktop.UseKeyring(&desktop.MemoryKeyring{Kept: map[string]string{}})
	for _, broken := range []bool{false, true} {
		ring.Broken = broken
		s := newSafe(t)
		s.write("a.txt", "a")
		s.keep()
		s.well()
		b, err := os.ReadFile(s.c.SettingsFile())
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte(`"seed"`)) != broken {
			t.Fatalf("keyring broken=%v: %s", broken, b)
		}
		if fi, _ := os.Stat(s.c.SettingsFile()); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
			t.Fatal(fi.Mode())
		}
		all := fmt.Sprint(string(b), ring.Kept)
		filepath.WalkDir(filepath.Dir(s.c.SettingsFile()), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				all += string(b)
			}
			return nil
		})
		if strings.Contains(all, vaultPassword) {
			t.Fatal("the vault's password is kept")
		}
		// The keyring is not to be read at the next start: nothing goes, and least of all unsealed.
		if !broken {
			ring.Broken = true
			c, err := desktop.Open(s.c.SettingsFile())
			ring.Broken = false
			if err != nil {
				t.Fatal(err)
			}
			s.c = c
			if err := c.SignIn(s.ctx, s.url, "alice", "correct horse battery", ""); err != nil {
				t.Fatal(err)
			}
			s.listen()
			s.write("b.txt", "the secret b")
			if said := s.pass(); !strings.Contains(said, desktop.ErrVaultPassword.Error()) {
				t.Fatalf("%q", said)
			}
			s.secret("the secret b")
			if err := s.c.VaultAgain(s.ctx, vaultPassword); err != nil {
				t.Fatal(err)
			}
			s.well()
			if got := s.paths(); got["b.txt"] != "the secret b" || got["a.txt"] != "a" {
				t.Fatalf("%q", got)
			}
		}
		// Signed out, nothing of it stays.
		if err := s.c.SignOut(); err != nil {
			t.Fatal(err)
		}
		b, _ = os.ReadFile(s.c.SettingsFile())
		if len(ring.Kept) != 0 || strings.Contains(string(b), "vault") {
			t.Fatalf("left behind: %v %s", ring.Kept, b)
		}
	}
}

// The state of such a folder is not taken for one of a folder in sync, nor the other way round, whatever the settings say by then.
func TestTheStateIsNotTakenForAnother(t *testing.T) {
	s := newSafe(t)
	s.write("a.txt", "a")
	s.keep()
	s.well()
	p := s.pair()
	state := filepath.Join(filepath.Dir(s.c.SettingsFile()), "state-"+p.RemoteID+".json")
	if _, err := desktop.NewEngine(desktop.Folder{Local: s.local, RemoteID: s.synced.ID, State: state}, s.r); err == nil {
		t.Fatal("taken for a folder in sync: all that is not there would look deleted")
	}
	plain := filepath.Join(t.TempDir(), "state.json")
	e, err := desktop.NewEngine(desktop.Folder{Local: t.TempDir(), RemoteID: s.synced.ID, State: plain}, s.r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Sync(s.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := desktop.NewEngine(desktop.Folder{Local: s.local, RemoteID: p.RemoteID, State: plain, Sealed: true}, s.r); err == nil {
		t.Fatal("a plain folder's state was taken for the vault's")
	}
	// Whatever is written in the settings about the way: the ID alone says that it goes into the vault.
	for _, way := range []string{"", desktop.Both, desktop.Up, "something new"} {
		set := s.c.Settings()
		set.Folders[0].Way = way
		set.Folders[0].OnDemand = way == ""
		if err := desktop.WriteSettings(s.c.SettingsFile(), set); err != nil {
			t.Fatal(err)
		}
		c, err := desktop.Open(s.c.SettingsFile())
		if err != nil {
			t.Fatal(err)
		}
		s.c = c
		s.listen()
		s.write("b.txt", "the secret "+way)
		s.well()
		s.secret("the secret")
		if s.paths()["b.txt"] != "the secret "+way {
			t.Fatal(way)
		}
	}
	id := s.pair().RemoteID
	for name, err := range map[string]error{"both": s.c.SetWay(id, desktop.Both), "up": s.c.SetWay(id, desktop.Up), "on demand": s.c.SetOnDemand(id, true),
		"added so": s.c.Keep(desktop.Pair{Local: t.TempDir(), RemoteID: s.synced.ID, Way: desktop.InVault}, nil, desktop.Choice{})} {
		if err == nil && name != "on demand" {
			t.Errorf("%s: changed without a word", name)
		}
	}
	if !s.pair().Sealed() {
		t.Fatal("it is no vault folder any more")
	}
}

// What is in the folder but leads out of it does not go.
func TestALinkInTheFolderIsNotFollowed(t *testing.T) {
	s := newSafe(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	os.WriteFile(outside, []byte("outside"), 0o600)
	if err := os.Symlink(outside, filepath.Join(s.local, "link.txt")); err != nil {
		t.Skip(err)
	}
	s.write("a.txt", "a")
	s.keep()
	s.well()
	s.holds(map[string]string{"a.txt": "a"})
}

func TestANameTooLongForTheVaultIsSaidBeforeAnythingGoes(t *testing.T) {
	s := newSafe(t)
	deep := strings.Repeat(strings.Repeat("ş", 100)+"/", 17) // 3.4 kB, and sealed and in letters it stays below; the quotes do not
	name := strings.TrimSuffix(strings.Repeat(strings.Repeat(`"`, 200)+"/", 17), "/")
	s.write("a.txt", "a")
	if err := os.MkdirAll(filepath.Join(s.local, name), 0o755); err != nil {
		t.Skip(err) // a system that has no such names
	}
	s.write(name+"/deep.txt", "deep")
	if os.MkdirAll(filepath.Join(s.local, deep), 0o755) == nil {
		s.write(deep+"fits.txt", "fits")
	}
	s.keep()
	if said := s.pass(); !strings.Contains(said, "too long for the vault") {
		t.Fatalf("%.300q", said)
	}
	got := s.paths()
	if got["a.txt"] != "a" || got[deep+"fits.txt"] != "fits" || len(got) != 2 || s.loose() != 0 {
		t.Fatalf("%d in the vault, %d without a name", len(got), s.loose())
	}
}

// --- When things break ----------------------------------------------------------

// The server has the file, and could not be told what it is.
// The vault is started over while a file is on its way: the new one does not get a name that nobody could read there, and once its password is
// known here, the file goes again.
func TestTheVaultIsStartedOverWhileAFileGoes(t *testing.T) {
	s := newSafe(t)
	s.write("a.txt", "a")
	s.keep()
	over := false
	s.first(func(q *http.Request) (*http.Response, error) {
		if q.Method == "PUT" && strings.Contains(q.URL.Path, "/vault/items/") && !over {
			over = true
			s.d.DeleteVault(s.ctx, s.user.ID)
			var header string
			s.v, header = vaulttest.New(vaultPassword)
			s.put(header)
		}
		return nil, nil
	})
	if said := s.pass(); said == "" || !over {
		t.Fatalf("%q", said)
	}
	if items, err := s.d.VaultItems(s.ctx, s.user.ID); err != nil || len(items) != 0 {
		t.Fatalf("in the new vault: %+v %v", items, err)
	}
	if said := s.pass(); !strings.Contains(said, desktop.ErrOtherVault.Error()) {
		t.Fatalf("%q", said)
	}
	if err := s.c.VaultAgain(s.ctx, vaultPassword); err != nil {
		t.Fatal(err)
	}
	s.well()
	s.holds(map[string]string{"a.txt": "a"})
}

func TestAFileWithoutItsNameGetsItInTheNextPass(t *testing.T) {
	s := newSafe(t)
	s.write("a.txt", "a")
	s.write("b.txt", "b")
	s.keep()
	fail := true
	s.first(func(q *http.Request) (*http.Response, error) {
		if q.Method == "PUT" && strings.Contains(q.URL.Path, "/vault/items/") && fail {
			return nil, errors.New("the line is cut")
		}
		return nil, nil
	})
	if said := s.pass(); said == "" || s.loose() != 2 {
		t.Fatalf("%q %d", said, s.loose())
	}
	if files, _, _ := s.c.KeptIn(s.pair().RemoteID); files != 0 {
		t.Fatalf("%d are said to be kept", files)
	}
	s.write("b.txt", "b, changed meanwhile")
	fail = false
	s.mu.Lock()
	s.asked = nil
	s.mu.Unlock()
	s.well()
	s.holds(map[string]string{"a.txt": "a", "b.txt": "b, changed meanwhile"})
	if s.loose() != 0 {
		t.Fatal("one stays without a name")
	}
	for _, a := range s.asked {
		if strings.HasPrefix(a, "PATCH") && !strings.Contains(a, "Upload-Length") && strings.Count(strings.Join(s.asked, "\n"), "\nPATCH ") > 1 {
			t.Fatal("sent again, though it was there")
		}
	}
}

// Bytes that went bad on the way or on the disk there are not taken for the file.
func TestOtherBytesOnTheServerAreNotTaken(t *testing.T) {
	s := newSafe(t)
	s.write("a.txt", "a")
	s.keep()
	bad := true
	s.first(func(q *http.Request) (*http.Response, error) {
		if q.Method == "PATCH" && bad {
			b, _ := io.ReadAll(q.Body)
			b[100] ^= 1
			q.Body = io.NopCloser(bytes.NewReader(b))
		}
		return nil, nil
	})
	if said := s.pass(); !strings.Contains(said, "different bytes") || len(s.inside()) != 0 || s.loose() != 0 {
		t.Fatalf("%q %d", said, s.loose())
	}
	bad = false
	s.well()
	s.holds(map[string]string{"a.txt": "a"})
}

// The server is put back to an earlier day: what came after it goes there again, whether it was read back since (some passes ago) or not (just
// before). What was deleted in the vault stays so.
func TestAVaultOfAnEarlierDayGetsItAgain(t *testing.T) {
	for _, c := range []struct {
		passes int
		marks  bool // a server of before 0.10.5 does not say that it went back
		cut    bool // the line broke just as the pass wanted to read back what it sent
	}{{0, true, false}, {3, true, false}, {0, false, false}, {3, false, false}, {0, true, true}, {0, false, true}} {
		t.Run(fmt.Sprintf("%d passes later, marks %v, cut %v", c.passes, c.marks, c.cut), func(t *testing.T) {
			s := newSafe(t)
			unsaid, asked, cutting := 0, 0, false
			s.c.SetRemote(s.between(func(res *http.Response) {
				if cutting && strings.HasSuffix(res.Request.URL.Path, "/changes") {
					if asked++; asked > 1 {
						res.StatusCode, res.Status = 503, "503 Service Unavailable"
						return
					}
				}
				if !c.marks && strings.HasSuffix(res.Request.URL.Path, "/changes") {
					answer(res, func(m map[string]any) {
						delete(m, "mark")
						delete(m, "went_back")
						unsaid++
					})
				}
			}))
			s.write("old.txt", "old")
			s.write("unwanted.txt", "deleted in the vault")
			s.keep()
			s.well()
			for _, i := range s.inside() {
				if i.Name == "unwanted.txt" {
					n, err := s.d.Get(s.ctx, s.user.ID, i.id)
					if err != nil {
						t.Fatal(err)
					}
					if err := s.d.Trash(s.ctx, s.user.ID, n.ID, n.Rev); err != nil {
						t.Fatal(err)
					}
				}
			}
			s.well()
			s.well()
			mark := s.mark()
			s.write("new.txt", "new")
			cutting = c.cut
			s.pass()
			if cutting = false; c.cut && asked < 2 {
				t.Fatal("the journal was not asked for again")
			}
			for range c.passes {
				s.well()
			}
			var id string
			for _, i := range s.inside() {
				if i.Name == "new.txt" {
					id = i.id
				}
			}
			for _, q := range []string{`DELETE FROM vault_items WHERE node_id = ?`, `DELETE FROM nodes WHERE id = ?`} {
				if _, err := s.db.Exec(q, id); err != nil {
					t.Fatal(err)
				}
			}
			s.backTo(mark, "")
			if _, there := s.paths()["new.txt"]; there || id == "" {
				t.Fatal("the server was not put back")
			}
			s.pass()
			s.write("another.txt", "makes it look")
			s.pass()
			s.well()
			got := s.paths()
			for name, want := range map[string]string{"old.txt": "old", "new.txt": "new", "another.txt": "makes it look"} {
				if got[name] != want {
					t.Fatalf("%s is not in the vault: %q", name, got)
				}
			}
			if _, there := got["unwanted.txt"]; there || len(s.inside()) != 3 {
				t.Fatalf("%q, in %d files", got, len(s.inside()))
			}
			if c.marks == (unsaid > 0) {
				t.Fatal(unsaid)
			}
		})
	}
}

// Whatever happens here, there and between, in any order: in the end the vault has every file as it is here, and none it cannot read.
func TestTheVaultHasAllInTheEnd(t *testing.T) {
	seeds := 6
	if testing.Short() {
		seeds = 2
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			s := newSafe(t)
			rnd := rand.New(rand.NewPCG(7, uint64(seed)))
			s.write("0.txt", "0")
			s.keep()
			var trouble bool
			var one sync.Mutex // several files go at once, and each asks for its luck
			luck := func(n int) int { one.Lock(); defer one.Unlock(); return rnd.IntN(n) }
			s.first(func(q *http.Request) (*http.Response, error) {
				if !trouble || luck(6) != 0 {
					return nil, nil
				}
				if luck(2) == 0 && q.Body == nil { // it did, and the answer does not come
					if res, err := http.DefaultTransport.RoundTrip(q); err == nil {
						res.Body.Close()
					}
				}
				return nil, errors.New("the line is cut")
			})
			for step := range 40 {
				name := fmt.Sprintf("%d.txt", rnd.IntN(8))
				if rnd.IntN(3) == 0 {
					name = "dir/" + name
				}
				switch rnd.IntN(9) {
				case 0:
					s.rm(name)
				case 1:
					if _, err := os.Stat(filepath.Join(s.local, name)); err == nil {
						s.mv(name, fmt.Sprintf("moved%d.txt", step))
					}
				case 2: // the vault is opened, and takes in what is there
					for _, i := range s.inside() {
						if !i.taken {
							s.d.SetVaultItem(s.ctx, s.user.ID, i.id, s.v.Own(i.Item), 0)
						}
					}
				case 3:
					c, err := desktop.Open(s.c.SettingsFile())
					if err != nil {
						t.Fatal(err)
					}
					before := s.before
					s.c = c
					s.listen()
					s.before = before
				default:
					s.write(name, fmt.Sprintf("%d of %d", step, seed))
				}
				trouble = rnd.IntN(3) == 0
				s.pass()
				trouble = false
			}
			for range 3 {
				s.pass()
			}
			s.well()
			state, dated := map[string]string{}, map[string]int64{}
			for _, i := range s.inside() { // the vault keeps the later of two
				if at, two := dated[i.Path()]; two && at == i.Mtime {
					t.Errorf("two of one date at %s: %q and %q", i.Path(), state[i.Path()], i.content)
				} else if !two || i.Mtime > at {
					state[i.Path()], dated[i.Path()] = i.content, i.Mtime
				}
			}
			for p, content := range s.here() {
				if content != "/" && state[s.pair().RemotePath+"/"+p] != content {
					t.Errorf("%s is %q here and %q in the vault", p, content, state[s.pair().RemotePath+"/"+p])
				}
			}
		})
	}
}

// The web shows the vault as one, to who opens it there. No address of ours names a file in it.
func TestTheWebShowsTheVaultAsOne(t *testing.T) {
	s := newSafe(t)
	s.write("dir/a.txt", "a")
	s.keep()
	s.well()
	for _, rel := range []string{"", "dir", "dir/a.txt"} {
		p := filepath.Join(s.local, filepath.FromSlash(rel))
		if at, err := s.c.WebAddress(p, desktop.SeeFolder); err != nil || at != s.url+"/vault" {
			t.Errorf("%s: %s %v", rel, at, err)
		}
		for _, see := range []string{desktop.SeeShare, desktop.SeeVersions} {
			if at, err := s.c.WebAddress(p, see); err == nil {
				t.Errorf("%s, %s: %s", rel, see, at)
			}
		}
	}
	if err := s.c.SetLeftOut(s.pair().RemoteID, []desktop.Out{{ID: "x", Path: "dir"}}); err == nil || len(s.c.Settings().LeftOut) != 0 {
		t.Error("a folder in it can be left out")
	}
}
