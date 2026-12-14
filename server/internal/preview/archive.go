package preview

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

// Limits. Archives are untrusted: nothing is extracted to disk, only listed
// or streamed to the client, and every read is bounded.
const (
	MaxEntries    = 10_000
	maxNames      = 2 << 20 // what all names together may take: a single one can be a megabyte
	listTimeout   = 10 * time.Second
	MaxEntryBytes = 4 << 30  // largest single entry that can be downloaded
	rarMaxDict    = 64 << 20 // RAR dictionary memory (the library default is 4 GB)
)

// Variables so tests can lower them.
var (
	// maxDecompressed bounds the bytes read through a gzip stream while
	// looking for an entry or listing. Once the entry is found, only its own
	// size counts.
	maxDecompressed int64 = 2 << 30
	// maxZipRecords bounds the central directory, which archive/zip reads into
	// memory in full: ~200 bytes per entry, so 500,000 entries is ~100 MB.
	maxZipRecords uint64 = 500_000
	// max7zHeader bounds the 7z header that the library loads into memory.
	max7zHeader int64 = 16 << 20
	// maxZipDirBytes bounds what archive/zip may read while it loads the
	// central directory. It reads headers until it meets something else,
	// whatever the end record claims (it compares only 16 bits of the count
	// and ignores the directory size), so the end record cannot be trusted
	// for this. A header takes at least 46 bytes on disk and ~250 in memory:
	// 24 MiB is at most ~550,000 entries, ~130 MB.
	maxZipDirBytes int64 = 24 << 20
)

var (
	ErrNotArchive    = errors.New("this file is not a supported archive")
	ErrEncrypted     = errors.New("this archive is password protected")
	ErrUnreadable    = errors.New("this file could not be read from the archive; it may be password protected or damaged")
	ErrEntryNotFound = errors.New("that file is not in the archive")
	ErrEntryTooBig   = errors.New("that file is too large to download from inside the archive")
	ErrBudget        = errors.New("archive is too large to read completely")
	ErrDeadline      = errors.New("reading the archive took too long")
	ErrTooMany       = errors.New("this archive holds too many files to list")
)

type Entry struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Dir       bool   `json:"dir"`
	Modified  int64  `json:"modified"` // Unix milliseconds, 0 if unknown
	Encrypted bool   `json:"encrypted,omitempty"`
}

type Listing struct {
	Format    string  `json:"format"`
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
}

// Kind names the archive format by file name: zip, tar, tgz, 7z, rar, or "".
// Office documents, jars and apks are zip files too, but are not treated as
// archives.
func Kind(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".zip"):
		return "zip"
	case strings.HasSuffix(n, ".tar.gz"), strings.HasSuffix(n, ".tgz"):
		return "tgz"
	case strings.HasSuffix(n, ".tar"):
		return "tar"
	case strings.HasSuffix(n, ".7z"):
		return "7z"
	case strings.HasSuffix(n, ".rar"):
		return "rar"
	}
	return ""
}

func displayName(s string) string {
	return strings.TrimPrefix(strings.ToValidUTF8(s, "�"), "./")
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// guard lets us stop reading a file once a deadline passes, so a hostile
// archive that decompresses for ever fails at its next read. The deadline
// covers finding an entry; streaming it is paced by the client, so the
// guard is switched off then.
type guard struct {
	r        io.Reader
	deadline time.Time
	off      bool
}

func (g *guard) Read(p []byte) (int, error) {
	if !g.off && time.Now().After(g.deadline) {
		return 0, ErrDeadline
	}
	return g.r.Read(p)
}

// Seek passes on to the file: the RAR library skips file contents only if it
// can seek. Without it, listing an archive reads all of it.
func (g *guard) Seek(offset int64, whence int) (int64, error) {
	if !g.off && time.Now().After(g.deadline) {
		return 0, ErrDeadline
	}
	s, ok := g.r.(io.Seeker)
	if !ok {
		return 0, errors.New("cannot seek")
	}
	return s.Seek(offset, whence)
}

// guardAt is guard for io.ReaderAt (7z).
type guardAt struct {
	r        io.ReaderAt
	deadline time.Time
	off      bool
}

func (g *guardAt) ReadAt(p []byte, off int64) (int, error) {
	if !g.off && time.Now().After(g.deadline) {
		return 0, ErrDeadline
	}
	return g.r.ReadAt(p, off)
}

type budget struct {
	r    io.Reader
	left int64
	off  bool
}

func (b *budget) Read(p []byte) (int, error) {
	if b.off {
		return b.r.Read(p)
	}
	if b.left <= 0 {
		return 0, ErrBudget
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	return n, err
}

// List lists the entries of the archive in f.
func List(f *os.File, kind string) (Listing, error) {
	fi, err := f.Stat()
	if err != nil {
		return Listing{}, err
	}
	l := Listing{Format: kind, Entries: []Entry{}}
	deadline := time.Now().Add(listTimeout)
	names := 0
	seen := map[string]bool{}
	// add takes one more entry, or says that the listing is as long as it may get.
	add := func(e Entry) bool {
		if seen[e.Path] {
			return true // a name that is in it twice: what is opened by that name is the first
		}
		if names += len(e.Path); len(l.Entries) >= MaxEntries || names > maxNames {
			l.Truncated = true
			return false
		}
		l.Entries = append(l.Entries, e)
		seen[e.Path] = true
		return true
	}
	switch kind {
	case "zip":
		z, err := openZip(f, fi.Size())
		if err != nil {
			return l, err
		}
		for _, e := range z.File {
			if !add(Entry{Path: displayName(e.Name), Size: int64(e.UncompressedSize64),
				Dir: e.FileInfo().IsDir(), Modified: millis(e.Modified), Encrypted: e.Flags&0x1 != 0}) {
				break
			}
		}
	case "tar", "tgz":
		tr, err := openTar(f, kind, deadline)
		if err != nil {
			return l, err
		}
		defer tr.close()
		for {
			h, err := tr.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if errors.Is(err, ErrBudget) || errors.Is(err, ErrDeadline) {
				l.Truncated = true // partial listing is still useful
				break
			}
			if err != nil {
				if len(l.Entries) == 0 {
					return l, ErrNotArchive
				}
				l.Truncated = true
				break
			}
			if time.Now().After(deadline) {
				l.Truncated = true
				break
			}
			if !add(Entry{Path: displayName(h.Name), Size: h.Size, Dir: h.Typeflag == tar.TypeDir,
				Modified: millis(h.ModTime)}) {
				break
			}
		}
		if len(l.Entries) == 0 && !l.Truncated {
			return l, ErrNotArchive // archive/tar reads short garbage as an empty archive
		}
	case "7z":
		if err := check7zHeader(f, fi.Size()); err != nil {
			return l, err
		}
		z, err := sevenzip.NewReader(&guardAt{r: f, deadline: deadline}, fi.Size())
		if err != nil {
			if errors.Is(err, ErrDeadline) {
				return l, ErrDeadline
			}
			return l, sevenzipErr(f, fi.Size(), err)
		}
		for _, e := range z.File {
			if !add(Entry{Path: displayName(e.Name), Size: int64(e.UncompressedSize),
				Dir: e.FileInfo().IsDir(), Modified: millis(e.Modified)}) {
				break
			}
		}
	case "rar":
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return l, err
		}
		rr, err := rardecode.NewReader(&guard{r: f, deadline: deadline}, rardecode.MaxDictionarySize(rarMaxDict))
		if err != nil {
			return l, rarErr(err)
		}
		for {
			h, err := rr.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				if len(l.Entries) == 0 {
					return l, rarErr(err)
				}
				l.Truncated = true
				break
			}
			if h.HeaderEncrypted {
				return l, ErrEncrypted
			}
			if !add(Entry{Path: displayName(h.Name), Size: h.UnPackedSize, Dir: h.IsDir,
				Modified: millis(h.ModificationTime), Encrypted: h.Encrypted}) {
				break
			}
		}
	default:
		return l, ErrNotArchive
	}
	return l, nil
}

type tarStream struct {
	*tar.Reader
	close func()
	// unbound lifts the search limits once the wanted entry is found.
	unbound func()
}

func openTar(f *os.File, kind string, deadline time.Time) (*tarStream, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if kind == "tar" {
		// The file itself, so that archive/tar can seek over file contents
		// instead of reading them: listing a 50 GB tar stays fast.
		return &tarStream{Reader: tar.NewReader(f), close: func() {}, unbound: func() {}}, nil
	}
	g := &guard{r: f, deadline: deadline}
	gz, err := gzip.NewReader(g)
	if err != nil {
		return nil, ErrNotArchive
	}
	// The budget limits what comes OUT of gzip: a bomb is tiny going in.
	b := &budget{r: gz, left: maxDecompressed}
	return &tarStream{Reader: tar.NewReader(b), close: func() { gz.Close() }, unbound: func() { g.off, b.off = true, true }}, nil
}

type entryReader struct {
	io.Reader
	close func()
}

func (e *entryReader) Close() error {
	if e.close != nil {
		e.close()
	}
	return nil
}

// OpenEntry streams one file out of an archive. The caller sends it to the
// client as an attachment; it is never written to disk or interpreted. The
// returned size is the declared size, which is only a hint.
func OpenEntry(f *os.File, kind, path string) (io.ReadCloser, int64, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	deadline := time.Now().Add(2 * time.Minute)
	switch kind {
	case "zip":
		z, err := openZip(f, fi.Size())
		if err != nil {
			return nil, 0, err
		}
		for _, e := range z.File {
			if displayName(e.Name) != path {
				continue
			}
			if e.FileInfo().IsDir() {
				return nil, 0, ErrEntryNotFound
			}
			if e.Flags&0x1 != 0 {
				return nil, 0, ErrEncrypted
			}
			if e.UncompressedSize64 > MaxEntryBytes {
				return nil, 0, ErrEntryTooBig
			}
			rc, err := e.Open()
			if err != nil {
				return nil, 0, fmt.Errorf("open entry: %w", ErrEncrypted)
			}
			// The declared size can lie; never deliver more than it says.
			return &entryReader{Reader: io.LimitReader(rc, int64(e.UncompressedSize64)), close: func() { rc.Close() }},
				int64(e.UncompressedSize64), nil
		}
	case "tar", "tgz":
		tr, err := openTar(f, kind, deadline)
		if err != nil {
			return nil, 0, err
		}
		closeFn := tr.close
		for {
			if time.Now().After(deadline) {
				closeFn()
				return nil, 0, ErrDeadline
			}
			h, err := tr.Next()
			if err != nil {
				closeFn()
				if errors.Is(err, io.EOF) {
					break
				}
				if errors.Is(err, ErrBudget) || errors.Is(err, ErrDeadline) {
					return nil, 0, err
				}
				return nil, 0, ErrNotArchive
			}
			if displayName(h.Name) != path {
				continue
			}
			if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA { //nolint:staticcheck // old archives use the legacy flag
				closeFn()
				return nil, 0, ErrEntryNotFound // directories, links, devices: nothing to download
			}
			if h.Size > MaxEntryBytes {
				closeFn()
				return nil, 0, ErrEntryTooBig
			}
			tr.unbound()
			return &entryReader{Reader: io.LimitReader(tr, h.Size), close: closeFn}, h.Size, nil
		}
	case "7z":
		if err := check7zHeader(f, fi.Size()); err != nil {
			return nil, 0, err
		}
		g := &guardAt{r: f, deadline: deadline}
		z, err := sevenzip.NewReader(g, fi.Size())
		if err != nil {
			if errors.Is(err, ErrDeadline) {
				return nil, 0, ErrDeadline
			}
			return nil, 0, sevenzipErr(f, fi.Size(), err)
		}
		for _, e := range z.File {
			if displayName(e.Name) != path {
				continue
			}
			if e.FileInfo().IsDir() {
				return nil, 0, ErrEntryNotFound
			}
			if e.UncompressedSize > MaxEntryBytes {
				return nil, 0, ErrEntryTooBig
			}
			rc, err := e.Open()
			if err != nil {
				return nil, 0, ErrUnreadable
			}
			// Decode the first bytes now: encrypted or damaged contents fail
			// here, before any response has been started.
			// In a solid archive this also decodes everything stored before the
			// entry, which is what the deadline bounds.
			br := bufio.NewReaderSize(io.LimitReader(rc, int64(e.UncompressedSize)), 64<<10)
			if _, err := br.Peek(1); err != nil && !errors.Is(err, io.EOF) {
				rc.Close()
				if errors.Is(err, ErrDeadline) {
					return nil, 0, ErrDeadline
				}
				return nil, 0, ErrUnreadable
			}
			g.off = true
			return &entryReader{Reader: br, close: func() { rc.Close() }}, int64(e.UncompressedSize), nil
		}
	case "rar":
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, 0, err
		}
		g := &guard{r: f, deadline: deadline}
		rr, err := rardecode.NewReader(g, rardecode.MaxDictionarySize(rarMaxDict))
		if err != nil {
			return nil, 0, rarErr(err)
		}
		for {
			h, err := rr.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, 0, rarErr(err)
			}
			if displayName(h.Name) != path {
				continue
			}
			if h.IsDir {
				return nil, 0, ErrEntryNotFound
			}
			if h.Encrypted || h.HeaderEncrypted {
				return nil, 0, ErrEncrypted
			}
			if h.UnPackedSize > MaxEntryBytes {
				return nil, 0, ErrEntryTooBig
			}
			g.off = true
			return &entryReader{Reader: io.LimitReader(rr, h.UnPackedSize)}, h.UnPackedSize, nil
		}
	default:
		return nil, 0, ErrNotArchive
	}
	return nil, 0, ErrEntryNotFound
}

// sevenzipErr explains why a 7z could not be opened. With encrypted headers
// the library only reports garbage ("unexpected id"), so the file is
// inspected: such an archive has a compressed header whose coder is AES.
func sevenzipErr(f *os.File, size int64, err error) error {
	if headerEncrypted(f, size) {
		return ErrEncrypted
	}
	return ErrNotArchive
}

func headerEncrypted(f *os.File, size int64) bool {
	var sig [32]byte
	if _, err := f.ReadAt(sig[:], 0); err != nil || string(sig[:6]) != "7z\xBC\xAF\x27\x1C" {
		return false
	}
	off := int64(binary.LittleEndian.Uint64(sig[12:20]))
	n := int64(binary.LittleEndian.Uint64(sig[20:28]))
	if off < 0 || n <= 0 || n > 1<<20 || 32+off+n > size {
		return false
	}
	hdr := make([]byte, n)
	if _, err := f.ReadAt(hdr, 32+off); err != nil {
		return false
	}
	// 0x17 = encoded header; 06 F1 07 01 = AES-256 + SHA-256 coder.
	return hdr[0] == 0x17 && bytes.Contains(hdr, []byte{0x06, 0xF1, 0x07, 0x01})
}

func rarErr(err error) error {
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "password") || strings.Contains(msg, "encrypt") {
		return ErrEncrypted
	}
	if errors.Is(err, ErrDeadline) {
		return ErrDeadline
	}
	return ErrNotArchive
}

// openZip opens a zip, refusing one whose central directory would take too
// much memory: first by what its end record says (cheap, and enough for an
// honest archive), then by what archive/zip actually reads while loading it.
func openZip(f *os.File, size int64) (*zip.Reader, error) {
	if err := checkZipDirectory(f, size); err != nil {
		return nil, err
	}
	// The end record search reads up to 66 KiB before the directory.
	c := &cappedAt{r: f, left: maxZipDirBytes + 128<<10}
	z, err := zip.NewReader(c, size)
	if errors.Is(err, ErrTooMany) {
		return nil, ErrTooMany
	}
	if err != nil {
		return nil, ErrNotArchive
	}
	c.off = true // entries are read through the same reader: no cap for them
	return z, nil
}

// cappedAt fails reads once left bytes have been read, until switched off.
type cappedAt struct {
	r    io.ReaderAt
	left int64
	off  bool
}

func (c *cappedAt) ReadAt(p []byte, off int64) (int, error) {
	if !c.off {
		if int64(len(p)) > c.left {
			return 0, ErrTooMany
		}
		c.left -= int64(len(p))
	}
	return c.r.ReadAt(p, off)
}

// checkZipDirectory refuses zips whose central directory would take too much
// memory to load (archive/zip reads it in full before we can stop early).
// It reads the end-of-central-directory record, and its zip64 variant.
func checkZipDirectory(f *os.File, size int64) error {
	const eocdLen, maxComment = 22, 65535
	tail := min(size, eocdLen+maxComment)
	buf := make([]byte, tail)
	if _, err := f.ReadAt(buf, size-tail); err != nil && !errors.Is(err, io.EOF) {
		return ErrNotArchive
	}
	i := bytes.LastIndex(buf, []byte("PK\x05\x06"))
	if i < 0 || len(buf)-i < eocdLen {
		return ErrNotArchive
	}
	records := uint64(binary.LittleEndian.Uint16(buf[i+10:]))
	dirSize := uint64(binary.LittleEndian.Uint32(buf[i+12:]))
	if records == 0xFFFF || dirSize == 0xFFFFFFFF {
		// zip64: the locator sits just before the classic record.
		loc := size - tail + int64(i) - 20
		var l [20]byte
		if loc < 0 {
			return ErrNotArchive
		}
		if _, err := f.ReadAt(l[:], loc); err != nil || string(l[:4]) != "PK\x06\x07" {
			return ErrNotArchive
		}
		recOff := int64(binary.LittleEndian.Uint64(l[8:]))
		var r [56]byte
		if recOff < 0 || recOff+56 > size {
			return ErrNotArchive
		}
		if _, err := f.ReadAt(r[:], recOff); err != nil || string(r[:4]) != "PK\x06\x06" {
			return ErrNotArchive
		}
		records = binary.LittleEndian.Uint64(r[32:])
		dirSize = binary.LittleEndian.Uint64(r[40:])
	}
	if records > maxZipRecords || dirSize > maxZipRecords*512 {
		return ErrTooMany
	}
	return nil
}

// check7zHeader refuses 7z files whose header is too large to load.
func check7zHeader(f *os.File, size int64) error {
	var sig [32]byte
	if _, err := f.ReadAt(sig[:], 0); err != nil || string(sig[:6]) != "7z\xBC\xAF\x27\x1C" {
		return ErrNotArchive
	}
	n := int64(binary.LittleEndian.Uint64(sig[20:28]))
	if n < 0 || n > max7zHeader {
		return ErrTooMany
	}
	return nil
}
