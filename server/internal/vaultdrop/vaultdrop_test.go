package vaultdrop

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/vaultdrop/vaulttest"
	"github.com/zeebo/blake3"
	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"
)

// The vault the phone app's and the web app's tests open too, and what the phone app dropped into it.
var fixtures = filepath.Join("..", "..", "..", "mobile", "test", "fixtures", "vault")

func fixture(t *testing.T, name string, to any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixtures, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, to); err != nil {
		t.Fatal(err)
	}
}

type shared struct {
	Password string
	Header   json.RawMessage
}

func fixtureVault(t *testing.T) (shared, *Header, *Vault) {
	t.Helper()
	var f shared
	fixture(t, "vault.json", &f)
	h, err := ParseHeader(string(f.Header))
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.Open(f.Password)
	if err != nil {
		t.Fatal(err)
	}
	return f, h, v
}

// quick is a vault of its own, without the wait for its password.
func quick(t *testing.T) (*Header, *Vault) {
	t.Helper()
	text := `{"version":1,"kdf":{"m":65536,"t":3,"p":1},"salt":"` + b64(random(16)) + `","by_password":"` + b64(random(60)) + `","by_recovery":"` + b64(random(60)) + `","by_passkeys":[{"id":"x","new":1}],"later":{"a":[1,2]}}`
	h, err := ParseHeader(text)
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.with(random(32))
	if err != nil {
		t.Fatal(err)
	}
	return h, v
}

// opened reads a dropped name as the apps do.
func opened(v *Vault, value string) (vaulttest.Item, Device, error) {
	devices, err := v.Devices()
	if err != nil {
		return vaulttest.Item{}, Device{}, err
	}
	on := map[string][]string{}
	for _, d := range devices {
		on[d.Key] = d.Folders
	}
	i, key, err := vaulttest.OpenName(v.box, on, value)
	at := slices.IndexFunc(devices, func(d Device) bool { return d.Key == key })
	if err != nil {
		return i, Device{}, err
	}
	return i, devices[at], nil
}

func unsealed(m Meta, file []byte) ([]byte, error) {
	return vaulttest.Unseal(vaulttest.Item{FileID: m.FileID, FileKey: m.FileKey, Size: m.Size}, file)
}

func TestThePhonesDroppedFileOpensHere(t *testing.T) {
	f, h, v := fixtureVault(t)
	if _, err := h.Open(f.Password + "x"); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	var phone struct{ Meta, Phone, Box, Name, Text string }
	fixture(t, "dropped.json", &phone)
	if b64(v.box.PublicKey().Bytes()) != phone.Box {
		t.Fatal("another drop box than the phone's")
	}
	// The phone on the list, as the phone writes it.
	list, _ := toJSON([]map[string]any{{"key": phone.Phone, "name": "Phone", "folders": []string{"Backups"}}})
	h.all["droppers"], _ = toJSON(b64(seal(v.meta, list, "KBV1 droppers")))
	m, _, err := opened(v, phone.Meta)
	if err != nil || m.Name != phone.Name {
		t.Fatal(m, err)
	}
	sealed, err := os.ReadFile(filepath.Join(fixtures, "dropped.kbv"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := vaulttest.Unseal(m, sealed); err != nil || string(got) != phone.Text {
		t.Fatalf("%q %v", got, err)
	}
}

// A file of the web app's, longer than one chunk: what opens files in these tests reads them as the apps do.
func TestAFileTheWebMadeOpensAsThoseMadeHere(t *testing.T) {
	var f struct {
		shared
		Files map[string]struct {
			Size int64
			Meta string
		}
	}
	fixture(t, "vault.json", &f)
	h, err := ParseHeader(string(f.Header))
	if err != nil {
		t.Fatal(err)
	}
	vaultKey, err := open(argon2.IDKey([]byte(norm.NFKC.String(f.Password)), h.salt, 3, 65536, 1, 32), h.byPassword, "KBV1 password")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "chunk", "more"} {
		sealed, err := os.ReadFile(filepath.Join(fixtures, name+".kbv"))
		if err != nil {
			t.Fatal(err)
		}
		key, err := open(derive(vaultKey, make([]byte, 32), "KBV1 files"), sealed[4+idBytes:headerBytes], "KBV1 file key")
		if err != nil {
			t.Fatal(err)
		}
		m := Meta{FileID: b64(sealed[4 : 4+idBytes]), FileKey: b64(key), Size: f.Files[name].Size}
		was, err := unsealed(m, sealed)
		if err != nil {
			t.Fatal(name, err)
		}
		// With the same key this package makes the same chunks. (These are from before files were padded.)
		s := &Sealed{size: m.Size, key: key, id: sealed[4 : 4+idBytes]}
		if int64(len(sealed)) == sealedSize(m.Size) {
			for i := range chunksOf(m.Size) {
				_, whole, err := s.read(bytes.NewReader(was), i, make([]byte, chunk))
				if err != nil {
					t.Fatal(err)
				}
				at := headerBytes + i*(chunk+tag)
				if !bytes.Equal(s.sealChunk(gcm(key), i, whole, nil), sealed[at:min(int64(len(sealed)), at+chunk+tag)]) {
					t.Fatal(name, "chunk", i, "is another than the web's")
				}
			}
		} else if name == "chunk" {
			t.Fatal("nothing was compared")
		}
	}
}

// Writes what the web's and the phone app's tests open: KEPT_FIXTURE=1 go test ./internal/vaultdrop -run Fixture
func TestFixtureOfTheComputer(t *testing.T) {
	name := filepath.Join(fixtures, "dropped-computer.json")
	if os.Getenv("KEPT_FIXTURE") == "" {
		_, _, v := fixtureVault(t)
		var c struct{ Header, Meta, Name, Text, Folder string }
		fixture(t, "dropped-computer.json", &c)
		h, err := ParseHeader(c.Header)
		if err != nil {
			t.Fatal(err)
		}
		v.h = h
		m, from, err := opened(v, c.Meta)
		if err != nil || m.Name != c.Name || m.Folder != c.Folder || from.Name != "Bilgisayarım" {
			t.Fatalf("%+v %+v %v", m, from, err)
		}
		return
	}
	_, _, v := fixtureVault(t)
	d := v.NewDropper()
	header, err := v.With(d, "Bilgisayarım", []string{"Backups/Bilgisayarım/Belgeler"})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("Sealed by the computer, özel harflerle <&>.\n", 60)
	s, err := Seal(t.Context(), strings.NewReader(text), int64(len(text)))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := io.ReadAll(s.Source(t.Context(), strings.NewReader(text)).At(0))
	if err != nil {
		t.Fatal(err)
	}
	folder := "Backups/Bilgisayarım/Belgeler/2026 <a>"
	meta, err := d.Name(s.Meta(Meta{Name: "sözleşme & ek.txt", Mtime: 1700000000000, Folder: folder}))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := toJSON(map[string]string{"header": header, "meta": meta, "name": "sözleşme & ek.txt", "text": text, "folder": folder, "computer": d.Key()})
	if err := errors.Join(os.WriteFile(name, b, 0o644), os.WriteFile(filepath.Join(fixtures, "dropped-computer.kbv"), sealed, 0o644)); err != nil {
		t.Fatal(err)
	}
}

func content(n int) []byte {
	r, b := rand.New(rand.NewPCG(1, uint64(n))), make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func TestEveryLengthComesBackAsItWas(t *testing.T) {
	_, v := quick(t)
	d := v.NewDropper()
	for _, n := range []int{0, 1, 255, 256, 257, 5000, chunk - 1, chunk, chunk + 1, 2*chunk + 77} {
		was := content(n)
		s, err := Seal(t.Context(), bytes.NewReader(was), int64(n))
		if err != nil {
			t.Fatal(err)
		}
		file, err := io.ReadAll(s.Source(t.Context(), bytes.NewReader(was)).At(0))
		if err != nil || int64(len(file)) != s.Size() {
			t.Fatal(n, len(file), s.Size(), err)
		}
		sum, plain := blake3.Sum256(file), blake3.Sum256(was)
		if s.Sum != hex.EncodeToString(sum[:]) || s.Plain != hex.EncodeToString(plain[:]) {
			t.Fatal(n, "another sum than what was made")
		}
		if n > 16 && bytes.Contains(file, was[:16]) {
			t.Fatal(n, "the file can be read")
		}
		if got, err := unsealed(s.Meta(Meta{}), file); err != nil || !bytes.Equal(got, was) {
			t.Fatal(n, err)
		}
		// From any place on it is the same, also after it was kept and read again.
		kept, err := d.Keep(s)
		if err != nil {
			t.Fatal(err)
		}
		again, err := d.Kept(kept)
		if err != nil || !again.Same(s) {
			t.Fatal(n, err)
		}
		for _, at := range []int64{0, 3, headerBytes - 1, headerBytes, headerBytes + 100, headerBytes + chunk + tag, headerBytes + chunk + tag + 5, s.Size() - 1, s.Size()} {
			if at > s.Size() {
				continue
			}
			if rest, err := io.ReadAll(again.Source(t.Context(), bytes.NewReader(was)).At(at)); err != nil || !bytes.Equal(rest, file[at:]) {
				t.Fatal(n, at, "is not the same", err)
			}
		}
	}
}

func TestSizesArePaddedAsTheAppsPadThem(t *testing.T) {
	// From web/e2e/vault-crypto.spec.ts.
	for real, want := range map[int64]int64{0: 256, 1: 256, 256: 256, 257: 272, 1000: 1024, 1 << 20: 1 << 20, 1<<20 + 1: 1<<20 + 1<<15} {
		if got := padded(real); got != want {
			t.Errorf("%d: %d, not %d", real, got, want)
		}
	}
	for _, n := range []int64{300, 12345, 7 << 20, 5 << 30, 3 << 40} {
		if p := padded(n); p < n || float64(p) > float64(n)*1.0626 {
			t.Errorf("%d: %d", n, p)
		}
	}
}

// --- What a server that was taken over could try -------------------------------

func TestAHeaderMadeCheapToGuessIsRefused(t *testing.T) {
	f, _, _ := fixtureVault(t)
	for _, kdf := range []string{`{"m":8,"t":1,"p":1}`, `{"m":65535,"t":3,"p":1}`, `{"m":65536,"t":2,"p":1}`, `{"m":65536,"t":3,"p":0}`, `{"m":65536,"t":3,"p":99}`, `{"m":4294967296,"t":3,"p":1}`,
		`{"m":"65536","t":3,"p":1}`, `{"m":65536.5,"t":3,"p":1}`, `{"m":65536,"t":3}`, `{}`, `null`, `[]`} {
		var all map[string]json.RawMessage
		json.Unmarshal(f.Header, &all)
		all["kdf"] = json.RawMessage(kdf)
		b, _ := json.Marshal(all)
		if _, err := ParseHeader(string(b)); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%s: %v", kdf, err)
		}
	}
	for _, text := range []string{"", "null", "[]", "{}", "7", `{"version":2}`, strings.Replace(string(f.Header), `"version": 1`, `"version": 2`, 1), strings.Replace(string(f.Header), `iXba8fTuQr3zJrOkJJa2hg==`, `aXg=`, 1)} {
		if _, err := ParseHeader(text); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%.40s: %v", text, err)
		}
	}
}

// A server that has the header can put another vault's key in it, but none that the person's password opens.
func TestAVaultOfTheServersOwnDoesNotOpen(t *testing.T) {
	f, _, _ := fixtureVault(t)
	var all map[string]json.RawMessage
	json.Unmarshal(f.Header, &all)
	all["by_password"], _ = json.Marshal(b64(seal(random(32), random(32), "KBV1 password")))
	b, _ := json.Marshal(all)
	h, err := ParseHeader(string(b))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Open(f.Password); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
}

// The worst the server can do to a sealed file is to ask for a piece again after the file became another one: with one key and one place
// for two contents, what they differ in could be read, and more could be forged.
func TestOneKeyNeverSealsTwoContents(t *testing.T) {
	was := content(3*chunk + 500)
	file := filepath.Join(t.TempDir(), "f")
	os.WriteFile(file, was, 0o600)
	f, err := os.OpenFile(file, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s, err := Seal(t.Context(), f, int64(len(was)))
	if err != nil {
		t.Fatal(err)
	}
	first, err := io.ReadAll(s.Source(t.Context(), f).At(0))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64][32]byte{}
	for i := range int64(4) {
		at := headerBytes + i*(chunk+tag)
		seen[i] = sha256.Sum256(first[at:min(int64(len(first)), at+chunk+tag)])
	}
	for name, change := range map[string]func(){
		"a byte":        func() { f.WriteAt([]byte{was[chunk+9] ^ 1}, chunk+9) },
		"the last byte": func() { f.WriteAt([]byte{was[len(was)-1] ^ 1}, int64(len(was)-1)) },
		"shorter":       func() { f.Truncate(int64(len(was) - 1)) },
		"empty":         func() { f.Truncate(0) },
	} {
		f.WriteAt(was, 0)
		change()
		for i := range int64(4) {
			r := s.Source(t.Context(), f)
			b := make([]byte, chunk+tag)
			n, err := io.ReadFull(r.At(headerBytes+i*(chunk+tag)), b)
			if err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
				if sha256.Sum256(b[:n]) != seen[i] {
					t.Fatalf("%s: chunk %d was sealed again as something else", name, i)
				}
			} else if !errors.Is(err, ErrChanged) || r.Broken() == nil {
				t.Fatalf("%s: chunk %d: %v", name, i, err)
			}
		}
		if _, err := io.ReadAll(s.Source(t.Context(), f).At(0)); !errors.Is(err, ErrChanged) {
			t.Fatalf("%s: all of it went: %v", name, err)
		}
	}
	// And the same file sealed anew has a key of its own.
	f.WriteAt(was, 0)
	f.Truncate(int64(len(was)))
	o, err := Seal(t.Context(), f, int64(len(was)))
	if err != nil || !o.Same(s) || bytes.Equal(o.key, s.key) || bytes.Equal(o.id, s.id) || o.Sum == s.Sum {
		t.Fatal("two files with one key", err)
	}
}

func TestAStoppedPassReadsNoFurther(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := Seal(ctx, bytes.NewReader(content(9)), 9); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// --- What somebody with the computer, or with the server, could try ------------

func TestWhatTheComputerKeepsOpensNothing(t *testing.T) {
	_, v := quick(t)
	d := v.NewDropper()
	name, err := d.Name(Meta{FileID: b64(random(16)), Name: "a", FileKey: b64(random(32))})
	if err != nil {
		t.Fatal(err)
	}
	all, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(name, Prefix))
	eph, sealed := all[:32], all[40:len(all)-64]
	pub, _ := ecdh.X25519().NewPublicKey(eph)
	for what, secret := range map[string][]byte{"its seed": d.Seed, "the box": d.Box} {
		k, err := ecdh.X25519().NewPrivateKey(secret)
		if err != nil {
			t.Fatal(err)
		}
		got, err := k.ECDH(pub)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := open(derive(got, slices.Concat(eph, d.Box), "KBD1 meta"), sealed, "KBD1 meta"); err == nil {
			t.Errorf("%s opens a name that it sealed", what)
		}
	}
	b, _ := json.Marshal(d)
	if bytes.Contains(b, []byte(b64(v.box.Bytes()))) || bytes.Contains(b, []byte(b64(v.meta))) {
		t.Fatal("a key of the vault is kept")
	}
}

func TestAChangedBitAnywhereIsRefused(t *testing.T) {
	h, v := quick(t)
	d := v.NewDropper()
	text, err := v.With(d, "PC", []string{"Backups/PC"})
	if err != nil {
		t.Fatal(err)
	}
	if v.h, err = ParseHeader(text); err != nil {
		t.Fatal(err)
	}
	name, err := d.Name(Meta{FileID: b64(random(16)), Name: "a.txt", Folder: "Backups/PC", FileKey: b64(random(32))})
	if err != nil {
		t.Fatal(err)
	}
	if m, from, err := opened(v, name); err != nil || m.Name != "a.txt" || from.Name != "PC" {
		t.Fatal(m, from, err)
	}
	all, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(name, Prefix))
	for i := range all {
		all[i] ^= 1
		if _, _, err := opened(v, Prefix+b64(all)); err == nil {
			t.Fatalf("byte %d was changed, and it opened", i)
		}
		all[i] ^= 1
	}
	// Not from one that is not on the list, though it knows the box: the server does, once it has seen a computer's memory.
	thief := &Dropper{Seed: random(32), Box: d.Box, Of: d.Of}
	forged, err := thief.Name(Meta{FileID: b64(random(16)), Name: "a.txt", Folder: "Backups/PC", FileKey: b64(random(32))})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := opened(v, forged); err == nil {
		t.Fatal("a stranger's name was taken")
	}
	// Nor for another vault.
	_, other := quick(t)
	other.h.all["droppers"] = h.all["droppers"]
	if _, _, err := opened(other, name); err == nil {
		t.Fatal("another vault took it")
	}
}

func TestABoxThatGivesAKnownSecretIsRefused(t *testing.T) {
	_, v := quick(t)
	d := v.NewDropper()
	for _, low := range []string{strings.Repeat("00", 32), "01" + strings.Repeat("00", 31), "e0eb7a7c3b41b8ae1656e3faf19fc46ada098deb9c32b1fd866205165f49b800", "5f9c95bca3508c24b1d0b1559c83ef5b04445cc4581c8e86d8224eddd09f1157", "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f"} {
		d.Box, _ = hex.DecodeString(low)
		if name, err := d.Name(Meta{Name: "a", FileKey: "x"}); err == nil {
			t.Errorf("sealed for %s: %s", low, name)
		}
	}
}

func TestTheListKeepsWhatOthersWrote(t *testing.T) {
	h, v := quick(t)
	list, _ := toJSON([]map[string]any{{"key": b64(random(32)), "name": "Phone <1>", "folders": []string{"Backups/Camera"}, "later": 5}, {"key": b64(random(32)), "name": "Old phone"}})
	h.all["droppers"], _ = toJSON(b64(seal(v.meta, list, "KBV1 droppers")))
	d := v.NewDropper()
	for _, folders := range [][]string{{"Backups/PC/Docs"}, {"Backups/PC/Docs", "Backups/PC/Work"}} { // twice: it is on the list once
		text, err := v.With(d, "Study computer", folders)
		if err != nil {
			t.Fatal(err)
		}
		if v.h, err = ParseHeader(text); err != nil {
			t.Fatal(err)
		}
		got, err := v.Devices()
		if err != nil || len(got) != 3 || got[0].Name != "Phone <1>" || got[1].Folders != nil || got[2].Key != d.Key() || !slices.Equal(got[2].Folders, folders) {
			t.Fatalf("%+v %v", got, err)
		}
		raw, _ := v.list()
		if string(raw[0]["later"]) != "5" || string(v.h.all["by_passkeys"]) != `[{"id":"x","new":1}]` || string(v.h.all["later"]) != `{"a":[1,2]}` || string(v.h.all["by_recovery"]) != string(h.all["by_recovery"]) {
			t.Fatalf("something that is not known here is gone: %s", text)
		}
		if strings.Contains(text, "Study computer") || strings.Contains(text, d.Key()) {
			t.Fatal("the server can read who is on the list")
		}
		if on, known := v.h.Listed(d); !on || !known {
			t.Fatal("not said to be on the list")
		}
	}
	if on, known := v.h.Listed(v.NewDropper()); on || !known {
		t.Fatal("a stranger is on the list")
	}
	if on, known := h.Listed(d); on || known {
		t.Fatal("a header that does not say it, says it")
	}
	// A list the vault cannot open is not written over.
	v.h.all["droppers"], _ = toJSON(b64(random(80)))
	if text, err := v.With(d, "PC", nil); !errors.Is(err, ErrUnsafe) {
		t.Fatal(text, err)
	}
	// Nor is more sent than the server keeps.
	v.h = h
	if _, err := v.With(d, strings.Repeat("x", 9000), nil); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
}

func TestAnotherVaultIsNotTheOneItIsFor(t *testing.T) {
	h, v := quick(t)
	d := v.NewDropper()
	if !d.IsFor(h) || !v.Fits(d) {
		t.Fatal("not for its own vault")
	}
	other, ov := quick(t)
	if d.IsFor(other) || ov.Fits(d) {
		t.Fatal("for another vault too")
	}
	// A new password alone does not make it another one.
	h.all["by_password"], _ = toJSON(b64(random(60)))
	if !d.IsFor(h) {
		t.Fatal("a new password made it another vault")
	}
	h.all["by_recovery"], _ = toJSON(b64(random(60)))
	if d.IsFor(h) {
		t.Fatal("both are new, and it is still taken for the same")
	}
	if d = d.As(h); !d.IsFor(h) || !d.Noted(h) {
		t.Fatal("not renewed")
	}
	empty := *h
	empty.all = map[string]json.RawMessage{}
	if d.IsFor(&empty) || (&Dropper{}).IsFor(&empty) {
		t.Fatal("for a vault that says nothing of itself")
	}
}

func TestNamesThatLeadSomewhereAreNotSealed(t *testing.T) {
	_, v := quick(t)
	d := v.NewDropper()
	for _, m := range []Meta{{Name: ""}, {Name: "a/b"}, {Name: ".."}, {Name: "."}, {Name: "a\x00b"}, {Name: "a\nb"}, {Name: "a", Folder: "/x"}, {Name: "a", Folder: "x/"}, {Name: "a", Folder: "x//y"}, {Name: "a", Folder: "x/../y"}, {Name: "a", Folder: ".."}, {Name: "a", Size: -1}} {
		if got, err := d.Name(m); err == nil {
			t.Errorf("%+v: %s", m, got)
		}
	}
	if _, err := d.Name(Meta{Name: "a", Folder: strings.Repeat("ğ/", 3000) + "x"}); !errors.Is(err, ErrLongName) {
		t.Error(err)
	}
	if _, err := d.Name(Meta{Name: "a", Folder: strings.Repeat("<", 4000)}); err != nil { // not six letters for each
		t.Error(err)
	}
}

func TestWhatIsKeptOfAnUploadOpensOnlyHere(t *testing.T) {
	_, v := quick(t)
	d, thief := v.NewDropper(), v.NewDropper()
	s, err := Seal(t.Context(), bytes.NewReader(content(100)), 100)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := d.Keep(s)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := base64.StdEncoding.DecodeString(kept); bytes.Contains(raw, []byte(b64(s.key))) || bytes.Contains(raw, s.key) || strings.Contains(string(raw), s.Plain) {
		t.Fatal("the file's key can be read in it")
	}
	if _, err := thief.Kept(kept); err == nil {
		t.Fatal("another computer opened it")
	}
	raw, _ := base64.StdEncoding.DecodeString(kept)
	raw[40] ^= 1
	if _, err := d.Kept(b64(raw)); err == nil {
		t.Fatal("changed, and opened")
	}
	for _, r := range []record{{Size: 100, Key: s.key, ID: s.id}, {Size: -1, Key: s.key, ID: s.id, Chunks: make([]byte, 32)}, {Size: 100, Key: s.key[:5], ID: s.id, Chunks: make([]byte, 32)}, {Size: 5 << 20, Key: s.key, ID: s.id, Chunks: make([]byte, 32)}} {
		b, _ := json.Marshal(r)
		if _, err := d.Kept(b64(seal(d.resumeKey(), b, resumeLabel))); err == nil {
			t.Errorf("%+v was taken for whole", r)
		}
	}
}
