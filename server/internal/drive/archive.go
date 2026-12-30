package drive

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// ZipEntry is one file or folder of a zip being made.
type ZipEntry struct {
	in    *zipFolder
	id    string
	base  string // its own name; folders end in "/"
	Size  int64
	mtime int64
}

// zipFolder is what the entries of one folder share. With whole paths in each of them, 60,000 files at the end of a long one took 800 MB.
type zipFolder struct {
	name string // inside the zip, "" or ending in "/"
	of   *zipChosen
}

// zipChosen is an item that was chosen, and where it was then.
type zipChosen struct {
	owner string
	above []Node // from itself up to the root
}

// Name is the path inside the zip, with forward slashes; folders end in "/".
func (e ZipEntry) Name() string { return e.in.name + e.base }

func (e ZipEntry) IsDir() bool { return strings.HasSuffix(e.base, "/") }

// ZipEntries lists what a zip of the given items holds: the items themselves
// and, for folders, everything inside them that is not in the trash. The
// root stands for its contents. The user must own every item. Each comes once: named again, or inside a folder
// that is chosen too, it is in there already, and a thousand names of one big folder would be a thousand of it.
func (d *Drive) ZipEntries(ctx context.Context, userID string, nodeIDs []string) ([]ZipEntry, error) {
	var out []ZipEntry
	var walk func(dirID, prefix string, of *zipChosen) error
	walk = func(dirID, prefix string, of *zipChosen) error {
		children, err := scanNodes(d.db.QueryContext(ctx,
			`SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND trashed_at IS NULL ORDER BY kind, name_key`, dirID))
		if err != nil {
			return err
		}
		in := &zipFolder{prefix, of}
		for _, c := range children {
			if c.IsDir() {
				out = append(out, ZipEntry{in: in, id: c.ID, base: c.Name + "/", mtime: c.Mtime})
				if err := walk(c.ID, prefix+c.Name+"/", of); err != nil {
					return err
				}
			} else {
				out = append(out, ZipEntry{in: in, id: c.ID, base: c.Name, Size: c.Size, mtime: c.Mtime})
			}
		}
		return nil
	}
	chosen, done := map[string]bool{}, map[string]bool{}
	for _, id := range nodeIDs {
		chosen[id] = true
	}
	for _, id := range nodeIDs {
		if done[id] {
			continue
		}
		done[id] = true
		n, anc, err := d.live(ctx, d.db, userID, id)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(anc[1:], func(a Node) bool { return chosen[a.ID] }) {
			continue
		}
		of := &zipChosen{userID, anc}
		switch {
		case n.ParentID == nil:
			err = walk(n.ID, "", of)
		case n.IsDir():
			out = append(out, ZipEntry{in: &zipFolder{of: of}, id: n.ID, base: n.Name + "/", mtime: n.Mtime})
			err = walk(n.ID, n.Name+"/", of)
		default:
			out = append(out, ZipEntry{in: &zipFolder{of: of}, id: n.ID, base: n.Name, Size: n.Size, mtime: n.Mtime})
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// worthCompressing is false for what is compressed already: deflating
// photos, films or archives costs time and gains nothing.
func worthCompressing(name string) bool {
	switch Category("", name) {
	case CategoryImages, CategoryVideos, CategoryAudio, CategoryArchives:
		return false
	}
	return true
}

// unreadableList names the files that could not be added, inside the zip.
const unreadableList = "_files that could not be read.txt"

// longestInZip is how long a name can be in a zip: its length is written in two bytes.
const longestInZip = 1<<16 - 1

// openEntry opens a file for a zip that may have begun hours ago. It is the file that was listed, by its number, not whatever has its name by now:
// another folder could have got the name of a shared one. It has to be inside what was chosen still, and that where it was: what is taken out
// of a shared folder meanwhile is not followed.
func (d *Drive) openEntry(ctx context.Context, e ZipEntry) (*os.File, error) {
	f, _, err := d.open(ctx, func() (Node, []Node, error) {
		n, anc, err := d.live(ctx, d.db, e.in.of.owner, e.id)
		was := e.in.of.above
		if err == nil && (len(anc) < len(was) || !slices.EqualFunc(anc[len(anc)-len(was):], was, func(a, b Node) bool { return a.ID == b.ID })) {
			err = ErrNotFound
		}
		return n, anc, err
	})
	return f, err
}

// WriteZip writes the entries to w as a zip, encrypted with AES-256 if a
// password is given. A file that cannot be read (changed on disk, reached
// through a link: see safefs.go) is left out and named in a list in the zip;
// only a failure of w itself is an error.
func (d *Drive) WriteZip(ctx context.Context, entries []ZipEntry, w io.Writer, password string) error {
	return d.writeZip(ctx, entries, w, password, false)
}

// SendZip is WriteZip for a download. People download everything when a disk begins to die, and one file with a bad place in it is no reason
// to have nothing: what can be read of it is in the zip, and the list says so.
func (d *Drive) SendZip(ctx context.Context, entries []ZipEntry, w io.Writer) error {
	return d.writeZip(ctx, entries, w, "", true)
}

func (d *Drive) writeZip(ctx context.Context, entries []ZipEntry, w io.Writer, password string, torn bool) error {
	zw := zip.NewWriter(w)
	var unreadable []string
	tooLong := "" // the folder left out last: what is in it is not named one by one
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := e.Name()
		if len(name) > longestInZip {
			if tooLong == "" || !strings.HasPrefix(name, tooLong) {
				tooLong = name
				unreadable = append(unreadable, strings.ToValidUTF8(name[:500], "")+"… (lies too deep)")
			}
			continue
		}
		h := &zip.FileHeader{Name: name, Modified: time.UnixMilli(e.mtime)}
		if e.IsDir() {
			if _, err := zw.CreateHeader(h); err != nil {
				return err
			}
			continue
		}
		if worthCompressing(e.base) {
			h.Method = zip.Deflate
		}
		f, err := d.openEntry(ctx, e)
		if errors.Is(err, ErrNotFound) {
			unreadable = append(unreadable, name)
			continue
		}
		if err != nil {
			return err
		}
		var from io.Reader = f
		if d.zipReads != nil {
			from = d.zipReads(name, f)
		}
		if password != "" {
			err = d.addEncrypted(ctx, zw, h, from, password)
		} else {
			var dst io.Writer
			if dst, err = zw.CreateHeader(h); err == nil {
				read := &faulty{r: from}
				if _, err = io.Copy(dst, read); err != nil && read.err != nil && torn && ctx.Err() == nil {
					d.log.Warn("zip: a file could not be read to its end", "node", e.id, "read", read.n, "err", err)
					unreadable = append(unreadable, fmt.Sprintf("%s (only the first %d of %d bytes)", name, read.n, e.Size))
					err = nil
				}
			}
		}
		f.Close()
		if err != nil {
			return err
		}
	}
	if len(unreadable) > 0 {
		dst, err := zw.Create(unreadableList)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(dst, strings.Join(unreadable, "\n")+"\n"); err != nil {
			return err
		}
	}
	return zw.Close()
}

// faulty is r, and remembers whether it was r that failed, and where.
type faulty struct {
	r   io.Reader
	n   int64
	err error
}

func (f *faulty) Read(b []byte) (int, error) {
	n, err := f.r.Read(b)
	f.n += int64(n)
	if err != nil && err != io.EOF {
		f.err = err
	}
	return n, err
}

// WinZip AES encryption, version AE-2 (https://www.winzip.com/en/support/aes-encryption/),
// which 7-Zip, WinRAR, WinZip and macOS tools read. archive/zip does not
// encrypt, but it can take an entry that is already encoded.
const (
	aesMethod     = 99
	aesSaltLen    = 16 // AES-256
	aesKeyLen     = 32
	aesAuthLen    = 10
	aesIterations = 1000 // fixed by the format
)

// addEncrypted compresses and encrypts r into a temporary file first, since
// the sizes go in front of the data.
func (d *Drive) addEncrypted(ctx context.Context, zw *zip.Writer, h *zip.FileHeader, r io.Reader, password string) error {
	file, err := d.TempFile()
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	// On KeptBox's own disk, wherever the zip goes: that room is kept as well, as it fills.
	held, err := d.holdScratch(ctx, "", d.uploadsDir, 0)
	if err != nil {
		return err
	}
	defer held.Release()
	spool := held.Writer(ctx, file)

	salt := make([]byte, aesSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	keys, err := pbkdf2.Key(sha1.New, password, salt, aesIterations, 2*aesKeyLen+2)
	if err != nil {
		return err
	}
	encKey, authKey, verifier := keys[:aesKeyLen], keys[aesKeyLen:2*aesKeyLen], keys[2*aesKeyLen:]
	if _, err := spool.Write(append(salt, verifier...)); err != nil {
		return err
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return err
	}
	mac := hmac.New(sha1.New, authKey)
	enc := &aesWriter{w: io.MultiWriter(spool, mac), block: block}

	size := int64(0)
	counted := &countingReader{r: r, n: &size}
	actualMethod := h.Method
	if actualMethod == zip.Deflate {
		fw, err := flate.NewWriter(enc, flate.DefaultCompression)
		if err != nil {
			return err
		}
		if _, err := io.Copy(fw, counted); err != nil {
			return err
		}
		if err := fw.Close(); err != nil {
			return err
		}
	} else if _, err := io.Copy(enc, counted); err != nil {
		return err
	}
	if _, err := spool.Write(mac.Sum(nil)[:aesAuthLen]); err != nil {
		return err
	}
	total, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}

	var extra bytes.Buffer
	for _, v := range []any{uint16(0x9901), uint16(7), uint16(2)} { // id, size, AE-2
		binary.Write(&extra, binary.LittleEndian, v)
	}
	extra.WriteString("AE")
	extra.WriteByte(3) // AES-256
	binary.Write(&extra, binary.LittleEndian, actualMethod)

	h.Method = aesMethod
	h.Flags |= 0x1 // encrypted
	h.Extra = append(h.Extra, extra.Bytes()...)
	h.CompressedSize64 = uint64(total)
	h.UncompressedSize64 = uint64(size)
	h.CRC32 = 0 // AE-2 leaves it out: the authentication code covers the data
	dst, err := zw.CreateRaw(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, file)
	return err
}

type countingReader struct {
	r io.Reader
	n *int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.n += int64(n)
	return n, err
}

// aesWriter is AES in counter mode as WinZip does it: the counter starts at
// 1 and is little-endian, unlike the standard library's.
type aesWriter struct {
	w       io.Writer
	block   cipher.Block
	counter uint64
	stream  [aes.BlockSize]byte
	used    int
}

func (a *aesWriter) Write(p []byte) (int, error) {
	out := make([]byte, len(p))
	for i, b := range p {
		if a.counter == 0 || a.used == aes.BlockSize {
			a.counter++
			var c [aes.BlockSize]byte
			binary.LittleEndian.PutUint64(c[:], a.counter)
			a.block.Encrypt(a.stream[:], c[:])
			a.used = 0
		}
		out[i] = b ^ a.stream[a.used]
		a.used++
	}
	if _, err := a.w.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Compress makes a zip of the given items as a new file in parentID, under
// a free name. The items stay where they are.
func (d *Drive) Compress(ctx context.Context, userID, parentID, name string, nodeIDs []string, password string) (Node, error) {
	if !strings.HasSuffix(strings.ToLower(name), ".zip") {
		name += ".zip"
	}
	name, err := names.Clean(name)
	if err != nil {
		return Node{}, err
	}
	if _, _, err := d.liveDir(ctx, d.db, userID, parentID); err != nil {
		return Node{}, err
	}
	entries, err := d.ZipEntries(ctx, userID, nodeIDs)
	if err != nil {
		return Node{}, err
	}
	var total int64
	for _, e := range entries {
		total += e.Size
	}
	// About as large as what goes in, at worst; names, encryption and a file that grows meanwhile add to that,
	// so what is written is counted too.
	h, err := d.HoldIn(ctx, userID, parentID, total)
	if err != nil {
		return Node{}, err
	}
	defer h.Release()
	tmp, err := d.tempFor(ctx, userID, parentID)
	if err != nil {
		return Node{}, err
	}
	defer d.remove(tmp.Name()) // does nothing once the file is in place
	err = d.WriteZip(ctx, entries, h.Writer(ctx, tmp), password)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Node{}, err
	}
	fi, err := d.lstat(tmp.Name())
	if err != nil {
		return Node{}, err
	}
	sum, err := d.hashFile(tmp.Name())
	if err != nil {
		return Node{}, err
	}
	u := Upload{ID: ids.New(), UserID: userID, ParentID: parentID, Name: name, Size: fi.Size(), OnConflict: "rename"}
	return d.commitFile(WithHold(ctx, h), u, tmp.Name(), sum, "application/zip")
}

// DeleteAccount deletes a user and everything they have, for good: files, trash, versions they alone referred
// to (collected later, like all unused versions), share links, sessions, unfinished uploads. No one gets in as
// them from the first moment; the rows then go in short turns, so that a hundred thousand files keep nobody
// waiting (ADR 0053). Their files are not touched until the database has no account any more: if it stops
// before that, the account is there, disabled, with its files, and is deleted by asking again.
func (d *Drive) DeleteAccount(ctx context.Context, userID, username string) error {
	dir := filepath.Join(d.filesDir, username)
	if username == "" || filepath.Dir(dir) != d.filesDir {
		return fmt.Errorf("delete account: unsafe user folder %q", username)
	}
	// It may be on a disk of its own that is away: then this waits for it.
	if away, err := d.rootAway(ctx, userID, dir); err != nil {
		return err
	} else if away {
		return fmt.Errorf("%w (%s)", ErrStorageUnavailable, dir)
	}
	now := d.now().UnixMilli()
	err := d.write(ctx, func(tx *sql.Tx) (func(), error) {
		if err := auth.MayGo(ctx, d.db, tx, userID); err != nil {
			return nil, err
		}
		res, err := tx.ExecContext(ctx, `UPDATE users SET disabled_at = COALESCE(disabled_at, ?) WHERE id = ?`, now, userID)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, ErrNotFound
		}
		for _, q := range []string{`DELETE FROM sessions WHERE user_id = ?`, `DELETE FROM app_passwords WHERE user_id = ?`} {
			if _, err := tx.ExecContext(ctx, q, userID); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
	if err != nil {
		return err
	}
	// A scan passes over a disabled account, but what had begun before (an upload's last byte, a copy) can still
	// put a row into a folder between two turns: such a folder is left for the next round.
	for round := 0; ; round++ {
		ids, err := queryStrings(ctx, d.db, `WITH RECURSIVE sub(id, depth) AS (
				SELECT id, 0 FROM nodes WHERE owner_id = ? AND parent_id IS NULL
				UNION ALL
				SELECT c.id, sub.depth + 1 FROM nodes c JOIN sub ON c.parent_id = sub.id
			) SELECT id FROM sub WHERE depth > 0 ORDER BY depth DESC`, userID)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			break
		}
		if round == 20 {
			return errors.New("delete account: files keep coming in; try again in a moment")
		}
		if err := d.inTurns(ctx, len(ids), func(tx *turn, i int) error {
			// What is in their trash or their locked folder is known by its row alone: written down as that goes, for
			// FinishDeleting, which leaves the files until the account is gone (leavingPath). In the data folder's own
			// trash only: an attached disk is left as it is.
			if _, err := tx.exec(ctx, `INSERT INTO deletions (node_id, owner_id, path, asked_at)
				SELECT id, owner_id, CASE WHEN trashed_at = -1 THEN '`+leavingPath+lockedPrefix+`' ELSE '`+leavingPath+`' END || id, ? FROM nodes
				WHERE id = ? AND (trashed_at > 0 OR trashed_at = -1) AND NOT EXISTS (SELECT 1 FROM nodes c WHERE c.parent_id = ?)
				ON CONFLICT (node_id) DO UPDATE SET path = excluded.path`, now, ids[i], ids[i]); err != nil {
				return err
			}
			_, err := tx.exec(ctx, `DELETE FROM nodes WHERE id = ? AND NOT EXISTS (SELECT 1 FROM nodes c WHERE c.parent_id = ?)`, ids[i], ids[i])
			return err
		}, nil); err != nil {
			return err
		}
	}
	var changes int
	if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM change_log WHERE owner_id = ?`, userID).Scan(&changes); err != nil {
		return err
	}
	const part = 500
	if err := d.inTurns(ctx, changes/part, func(tx *turn, _ int) error {
		_, err := tx.exec(ctx, `DELETE FROM change_log WHERE seq IN (SELECT seq FROM change_log WHERE owner_id = ? ORDER BY seq LIMIT ?)`, userID, part)
		return err
	}, nil); err != nil {
		return err
	}
	// Out of the way before the account goes, in one step: if the server stops right after the account is
	// deleted, a new account of the same name must still never find these files. Until the account is gone
	// they wait under a name FinishDeleting does not remove: it puts them back if the account is still there,
	// and makes them an account's to remove if it is not.
	// FinishDeleting waits meanwhile: it would put the folder back while the account is still there (2026-12-20).
	d.deleteMu.Lock()
	defer d.deleteMu.Unlock()
	if err := d.ownFolder(d.trashDir); err != nil {
		d.log.Error("delete account: trash folder", "err", err)
	}
	leaving := filepath.Join(d.trashDir, leavingPrefix+userID)
	moved := false
	if err := os.Rename(dir, leaving); err == nil {
		moved = true
	} else if !errors.Is(err, os.ErrNotExist) {
		// On a disk of its own, for one. Then it is emptied where it is, before the account goes.
		d.log.Warn("delete account: the folder cannot be moved aside; emptying it", "path", dir, "err", err)
		if err := emptyFolder(dir); err != nil {
			return fmt.Errorf("delete account: its files could not be removed; the account stays, disabled: %w", err)
		}
	}
	var uploads []string
	err = d.write(ctx, func(tx *sql.Tx) (func(), error) {
		var err error
		if uploads, err = queryStrings(ctx, tx, `SELECT id FROM upload_sessions WHERE user_id = ?`, userID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE deletions SET path = substr(path, ?) WHERE owner_id = ? AND path LIKE '`+leavingPath+`%'`, len(leavingPath)+1, userID); err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID)
		return nil, err
	})
	if err != nil {
		if moved {
			if err := os.Rename(leaving, dir); err != nil {
				d.log.Error("delete account: could not put the folder back; the next start does", "path", leaving, "err", err)
			}
		}
		return err
	}
	// FinishDeleting removes them, also after a restart.
	gone := filepath.Join(d.trashDir, accountPrefix+userID)
	from := dir
	if moved {
		from = leaving
	}
	if err := os.Rename(from, gone); err != nil && !errors.Is(err, os.ErrNotExist) {
		d.log.Error("delete account: could not move the folder aside", "path", from, "err", err)
		if moved {
			// Still under the waiting name: the next start finds the account gone and finishes this.
		} else if err := os.RemoveAll(dir); err != nil {
			d.log.Error("delete account: the empty folder stays; remove it by hand", "path", dir, "err", err)
		}
	}
	for _, id := range uploads {
		d.remove(d.uploadPath(id))
	}
	d.wakeDeleting()
	// The disks in memory are by username: a new account of this name must not get the old one's.
	if err := d.LoadDisks(ctx); err != nil {
		d.log.Error("delete account: reading the disks again", "err", err)
	}
	return nil
}

func emptyFolder(dir string) error {
	in, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // somebody deleted it by hand
	}
	if err != nil {
		return err
	}
	for _, de := range in {
		if err := os.RemoveAll(filepath.Join(dir, de.Name())); err != nil {
			return err
		}
	}
	return nil
}

func queryStrings(ctx context.Context, q querier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
