package drive

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/xml"
	"errors"
	"github.com/keptbox/keptbox/server/internal/machine"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"io"
	"os/exec"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Search inside files (ADR 0016). A background job reads text out of files
// into a SQLite full-text index. Files come from anyone, so reading is bounded:
// only some types, only files up to maxIndexedFile, and at most maxIndexedText
// of text from each, however much a document claims to hold.
const (
	maxIndexedFile       = 50 << 20
	maxIndexedText       = 1 << 20
	maxXMLBytes          = 32 << 20 // of a document's XML once unzipped
	maxXMLDepth          = 64       // bounds encoding/xml's element stack on unclosed tags
	maxXMLTokens         = 500_000  // generous for real documents, stops floods of empty tags
	maxXMLTagBytes       = 64 << 10 // bounds a single tag, comment or directive before dec.Token() returns
	maxXMLTextBytes      = 4 << 20  // bounds a single text or CDATA run in memory
	maxXMLAttrsPerElem   = 256      // bounds attributes on any one start element
	maxXMLTotalAttrBytes = 4 << 20  // bounds cumulative attribute bytes across the document
)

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

// xmlTagLimiter wraps an XML stream so a single oversized tag, attribute flood,
// comment, directive or text run is stopped before encoding/xml buffers it.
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
	state, quote, dirDepth, cdataIdx := l.state, l.quote, l.dirDepth, l.cdataIdx
	tagBytes, textBytes, maxTag, maxText := l.tagBytes, l.textBytes, l.maxTag, l.maxText
	const cdata = "[CDATA["
	for _, b := range p[:n] {
		if state == xmlStateText {
			if b == '<' {
				state = xmlStateTagStart
				tagBytes = 1
				textBytes = 0
				continue
			}
			textBytes++
			if maxText > 0 && textBytes > maxText {
				l.err = errXMLLimit
				return 0, errXMLLimit
			}
			continue
		}
		if state == xmlStateCDATA || state == xmlStateCDATABracket1 || state == xmlStateCDATABracket2 {
			textBytes++
			if maxText > 0 && textBytes > maxText {
				l.err = errXMLLimit
				return 0, errXMLLimit
			}
		} else {
			tagBytes++
			if tagBytes > maxTag {
				l.err = errXMLLimit
				return 0, errXMLLimit
			}
		}
		switch state {
		case xmlStateTagStart:
			switch b {
			case '?':
				state = xmlStatePI
			case '!':
				state = xmlStateBang
				cdataIdx = 0
			case '>':
				state = xmlStateText
			case '"', '\'':
				state = xmlStateTag
				quote = b
			default:
				state = xmlStateTag
				quote = 0
			}
		case xmlStateBang:
			if cdataIdx == 0 && b == '-' {
				state = xmlStateBangDash
			} else if b == cdata[cdataIdx] {
				cdataIdx++
				if cdataIdx == len(cdata) {
					state = xmlStateCDATA
					textBytes = 0
				}
			} else {
				state = xmlStateDirective
				dirDepth = 1
				quote = 0
				switch b {
				case '"', '\'':
					quote = b
				case '<':
					dirDepth++
				case '>':
					state = xmlStateText
				}
			}
		case xmlStateBangDash:
			if b == '-' {
				state = xmlStateComment
			} else {
				state = xmlStateDirective
				dirDepth = 1
				quote = 0
				switch b {
				case '"', '\'':
					quote = b
				case '<':
					dirDepth++
				case '>':
					state = xmlStateText
				}
			}
		case xmlStateComment:
			if b == '-' {
				state = xmlStateCommentDash1
			}
		case xmlStateCommentDash1:
			if b == '-' {
				state = xmlStateCommentDash2
			} else {
				state = xmlStateComment
			}
		case xmlStateCommentDash2:
			if b == '>' {
				state = xmlStateText
			} else if b != '-' {
				state = xmlStateComment
			}
		case xmlStateCDATA:
			if b == ']' {
				state = xmlStateCDATABracket1
			}
		case xmlStateCDATABracket1:
			if b == ']' {
				state = xmlStateCDATABracket2
			} else {
				state = xmlStateCDATA
			}
		case xmlStateCDATABracket2:
			if b == '>' {
				state = xmlStateText
				textBytes = 0
			} else if b != ']' {
				state = xmlStateCDATA
			}
		case xmlStatePI:
			if b == '?' {
				state = xmlStatePIQuestion
			}
		case xmlStatePIQuestion:
			if b == '>' {
				state = xmlStateText
			} else if b != '?' {
				state = xmlStatePI
			}
		case xmlStateTag:
			if quote != 0 {
				if b == quote {
					quote = 0
				}
			} else if b == '"' || b == '\'' {
				quote = b
			} else if b == '>' {
				state = xmlStateText
			}
		case xmlStateDirective:
			if quote != 0 {
				if b == quote {
					quote = 0
				}
			} else {
				switch b {
				case '"', '\'':
					quote = b
				case '<':
					dirDepth++
				case '>':
					dirDepth--
					if dirDepth == 0 {
						state = xmlStateText
					}
				}
			}
		}
	}
	l.state, l.quote, l.dirDepth, l.cdataIdx = state, quote, dirDepth, cdataIdx
	l.tagBytes, l.textBytes = tagBytes, textBytes
	return n, err
}

var textFiles = extensions(`txt md markdown rst log csv tsv json yaml yml toml ini conf xml html htm css
	js ts jsx tsx svelte go py rb rs java kt c h cpp hpp cs php sh bat ps1 sql srt vtt tex`)

// documents maps an office type to the file inside it that holds the text.
var documents = map[string]string{"docx": "word/document.xml", "odt": "content.xml", "odp": "content.xml", "ods": "content.xml"}

func extOf(name string) string { return strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".") }

func indexable(n Node) bool {
	ext := extOf(n.Name)
	return n.Size > 0 && n.Size <= maxIndexedFile && (textFiles[ext] || documents[ext] != "" || strings.HasPrefix(nodeMime(n), "text/"))
}

// readsPDF says whether this file is a PDF that can be read here: with pdftotext, within the bound.
func (d *Drive) readsPDF(n Node) bool {
	return d.PDFText != "" && extOf(n.Name) == "pdf" && n.Size > 0 && n.Size <= maxIndexedFile
}

// pdfTimeout bounds one PDF: a file made to be slow to read must not hold the others up.
var pdfTimeout = 30 * time.Second // a variable for tests

// pdfText reads a PDF's text with pdftotext (poppler), given the file on its standard input: a PDF is
// untrusted, so the program gets nothing else (no other file, no network to ask for), a time limit, and
// only the first maxIndexedText of what it writes is kept. Not a PDF, or one it cannot read: no text.
func pdfText(ctx context.Context, program string, f io.Reader) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, pdfTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "-q", "-enc", "UTF-8", "-nopgbrk", "-", "-")
	cmd.Stdin = f
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	machine.Bound(cmd.Process.Pid, machine.Share(1))
	text, readErr := plainText(out)
	io.Copy(io.Discard, io.LimitReader(out, 1)) // more than wanted: the program is stopped below
	cancel()
	cmd.Wait()
	if readErr != nil {
		return "", nil
	}
	return text, nil
}

// plainText is the start of a text file, or "" if it is not text.
func plainText(r io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxIndexedText))
	if err != nil {
		return "", err
	}
	for len(data) > 0 && !utf8.Valid(data) && len(data) > maxIndexedText-utf8.UTFMax {
		data = data[:len(data)-1] // the limit may have cut a letter in two
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", nil
	}
	return string(data), nil
}

// documentText reads the text of an office document: words between XML tags.
func documentText(r io.ReaderAt, size int64, inner string) (string, error) {
	z, err := openZipCapped(r, size) // within a bound, as unpacking (K1790)
	if err != nil {
		return "", nil // not what its name says, or too long a list to read
	}
	f, err := z.Open(inner)
	if err != nil {
		return "", nil
	}
	defer f.Close()
	var out strings.Builder
	xr := &xmlTagLimiter{r: io.LimitReader(f, maxXMLBytes), maxTag: maxXMLTagBytes, maxText: maxXMLTextBytes}
	dec := xml.NewDecoder(xr)
	dec.Strict = false
	depth, attrBytes := 0, 0
	for tokens := 0; out.Len() < maxIndexedText; {
		if tokens++; tokens > maxXMLTokens {
			return "", nil
		}
		tok, err := dec.RawToken()
		if err != nil {
			if errors.Is(err, errXMLLimit) || xr.err != nil {
				return "", nil
			}
			break // the end, or broken XML: keep what was read
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if depth++; depth > maxXMLDepth {
				return "", nil
			}
			if len(t.Attr) > maxXMLAttrsPerElem {
				return "", nil
			}
			for _, a := range t.Attr {
				attrBytes += len(a.Name.Space) + len(a.Name.Local) + len(a.Value) + 48
				if attrBytes > maxXMLTotalAttrBytes {
					return "", nil
				}
			}
		case xml.EndElement:
			if depth > 0 {
				depth--
			}
			if t.Name.Local == "p" {
				out.WriteByte('\n')
			}
		case xml.CharData:
			if rem := maxIndexedText - out.Len(); len(t) > rem {
				t = t[:rem]
			}
			out.Write(t)
		}
	}
	return strings.ToValidUTF8(out.String(), ""), nil
}

// readText gets the searchable text of a file.
func (d *Drive) readText(ctx context.Context, n Node) (string, error) {
	f, _, err := d.Open(ctx, n.OwnerID, n.ID)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if inner := documents[extOf(n.Name)]; inner != "" {
		return documentText(f, n.Size, inner)
	}
	if d.readsPDF(n) {
		return pdfText(ctx, d.PDFText, f)
	}
	return plainText(f)
}

// IndexPending reads files that changed since they were last read, and
// returns how many it read. Files that cannot be searched are noted, so they
// are not looked at again until they change.
func (d *Drive) IndexPending(ctx context.Context) (int, error) {
	done, after := 0, ""
	for {
		batch, err := scanNodes(d.db.QueryContext(ctx, `SELECT `+prefixed("n.", nodeCols)+`
			FROM nodes n LEFT JOIN content_index c ON c.node_id = n.id
			WHERE n.kind = 'file' AND n.trashed_at IS NULL AND n.id > ? AND (c.node_id IS NULL OR c.rev != n.rev)
			ORDER BY n.id LIMIT 100`, after))
		if err != nil {
			return done, err
		}
		if len(batch) == 0 {
			return done, nil
		}
		for _, n := range batch {
			after = n.ID
			if err := ctx.Err(); err != nil {
				return done, err
			}
			text := ""
			if indexable(n) || d.readsPDF(n) {
				if in, err := d.InVault(ctx, n.OwnerID, n.ID); err != nil {
					if errors.Is(err, ErrNotFound) {
						continue // inside a trashed folder: read when it comes back
					}
					return done, err
				} else if in {
					// The vault's files are the app's to show (K813): noted as read, with no text.
					if err := d.storeText(ctx, n, "", false); err != nil {
						return done, err
					}
					continue
				}
				text, err = d.readText(ctx, n)
				if errors.Is(err, ErrNotFound) {
					continue // inside a trashed folder: read when it comes back
				}
				if err != nil {
					d.log.Debug("content search: cannot read file", "node", n.ID, "err", err)
					text = ""
				}
				done++
			}
			if err := d.storeText(ctx, n, text, false); err != nil {
				return done, err
			}
		}
	}
}

// storeText puts a file's text in the index. seen: it is a photo's, looked at for text (ADR 0071), found or not.
func (d *Drive) storeText(ctx context.Context, n Node, text string, seen bool) error {
	var looked int64
	if seen {
		looked = n.Rev
	}
	return d.write(ctx, func(tx *sql.Tx) (func(), error) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM content_index WHERE node_id = ?`, n.ID); err != nil {
			return nil, err
		}
		// Gone meanwhile (locked, or deleted for good while its text was read): its text is not kept anywhere, not
		// even unlinked in the index, which a deletion for good must leave without a trace (K1791, audit A12).
		var here int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE id = ? AND (trashed_at IS NULL OR trashed_at >= 0)`, n.ID).Scan(&here); err != nil || here == 0 {
			return nil, err
		}
		if seen {
			if wanted, err := stillWanted(ctx, tx, n, true); err != nil || !wanted {
				return nil, err
			}
		}
		var doc any
		if strings.TrimSpace(text) != "" {
			if d.postgres {
				// PostgreSQL's index (ADR 0040): the words of the text without its accents, as SQLite's has them.
				var id int64
				if err := tx.QueryRowContext(ctx, `INSERT INTO content_fts (body, words) VALUES (?, to_tsvector('simple', ?)) RETURNING doc`,
					text, folded(text)).Scan(&id); err != nil {
					return nil, err
				}
				doc = id
			} else {
				res, err := tx.ExecContext(ctx, `INSERT INTO content_fts (body) VALUES (?)`, text)
				if err != nil {
					return nil, err
				}
				if doc, err = res.LastInsertId(); err != nil {
					return nil, err
				}
			}
		}
		// The file may be gone by now: nothing to record then.
		_, err := tx.ExecContext(ctx, `INSERT INTO content_index (node_id, rev, doc, looked_rev)
			SELECT id, ?, ?, ? FROM nodes WHERE id = ?`, n.Rev, doc, looked, n.ID)
		return nil, err
	})
}

// A ContentHit is a file with the words in it, and a piece of text around them.
type ContentHit struct {
	Node    Node   `json:"node"`
	Snippet string `json:"snippet"`
}

// searchLetters is how much of what was typed a search goes by. No name is that long, and a text pasted whole is found by its beginning. The
// index takes longer for each word than for the one before: minutes for half a megabyte of them, and everybody else waits.
const searchLetters = 1000

// typed is the part of q a search goes by, without what is no letter at all: PostgreSQL takes no such bytes.
func typed(q string) string {
	n := 0
	for i := range q {
		if n++; n > searchLetters {
			q = q[:i]
			break
		}
	}
	return strings.ToValidUTF8(q, "")
}

// searchWords is how many different words of a search count: the index looks for each of them at every place where one is. searchParts is how
// many runs of letters they have together: a word with signs in it is looked for as its parts next to each other.
const searchWords, searchParts = 32, 100

// wordsOf is what a search inside files goes by: the words typed, each once, the last one last, because results follow the typing.
func wordsOf(q string) []string {
	q = typed(q)
	for n, at := 0, 0; ; n++ {
		from, to, ok := nextWord(q, at)
		if !ok {
			break
		}
		if n == searchParts {
			q = q[:from]
			break
		}
		at = to
	}
	all := strings.Fields(q)
	if len(all) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, w := range all[:len(all)-1] {
		if k := strings.ToLower(folded(w)); !seen[k] && len(out) < searchWords-1 {
			seen[k] = true
			out = append(out, w)
		}
	}
	return append(out, all[len(all)-1])
}

// matchQuery turns what someone typed into words for the index: each one
// quoted, so nothing typed is taken as query syntax, and the last one as the
// start of a word, because results follow the typing.
func matchQuery(q string) string {
	words := wordsOf(q)
	for i, w := range words {
		words[i] = `"` + strings.ReplaceAll(w, `"`, `""`) + `"`
	}
	if len(words) == 0 {
		return ""
	}
	return strings.Join(words, " ") + "*"
}

// folded is text without the marks on its letters (ç is c, é is e, İ is I), as SQLite's index reads it
// (remove_diacritics): so "cicekci" finds "çiçekçi" on PostgreSQL too.
func folded(s string) string {
	out, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), s)
	if err != nil {
		return s
	}
	return out
}

// tsQuery is matchQuery for PostgreSQL: each word a quoted term without its accents, all of them needed,
// the last one the start of a word. Nothing typed is taken as query syntax.
func tsQuery(q string) string {
	words := strings.Fields(folded(strings.Join(wordsOf(q), " ")))
	for i, w := range words {
		words[i] = "'" + strings.NewReplacer(`\`, `\\`, `'`, `''`).Replace(w) + "'"
	}
	if len(words) == 0 {
		return ""
	}
	return strings.Join(words, " & ") + ":*"
}

// SearchContent finds the user's files with these words in them.
func (d *Drive) SearchContent(ctx context.Context, userID, q string, limit int) ([]ContentHit, error) {
	return d.SearchInside(ctx, userID, SearchQuery{Q: q}, limit)
}

// searchLook is how many files with the words are looked at when a filter may pass over most of them: fifty documents with the word hid
// every photo with it.
const searchLook = 2000

// SearchInside finds the user's files that have the words of the search in them and pass its filters, the best ones first.
func (d *Drive) SearchInside(ctx context.Context, userID string, sq SearchQuery, limit int) ([]ContentHit, error) {
	out := []ContentHit{}
	match := matchQuery(sq.Q)
	if d.postgres {
		match = tsQuery(sq.Q)
	}
	if match == "" || sq.Category == SearchFolders { // a folder holds no text
		return out, nil
	}
	narrowed, look := sq.Filtered() || sq.NoHidden, limit*4
	if narrowed {
		look = max(look, searchLook)
	}
	query, args := `SELECT `+prefixed("n.", nodeCols)+`
		FROM content_fts JOIN content_index c ON c.doc = content_fts.rowid JOIN nodes n ON n.id = c.node_id
		WHERE content_fts MATCH ? AND n.owner_id = ? AND n.trashed_at IS NULL AND c.rev = n.rev
		ORDER BY rank LIMIT ?`, []any{match, userID, look}
	if d.postgres {
		query, args = `SELECT `+prefixed("n.", nodeCols)+`
		FROM content_fts f JOIN content_index c ON c.doc = f.doc JOIN nodes n ON n.id = c.node_id
		WHERE f.words @@ to_tsquery('simple', ?) AND n.owner_id = ? AND n.trashed_at IS NULL AND c.rev = n.rev
		ORDER BY ts_rank(f.words, to_tsquery('simple', ?)) DESC LIMIT ?`, []any{match, userID, match, look}
	}
	found, err := scanNodes(d.db.QueryContext(ctx, query, args...))
	if err != nil {
		return nil, err
	}
	// The text around the words only of those that are shown, and of what the file says now: it may be a megabyte each.
	body := `SELECT f.body FROM content_index c JOIN content_fts f ON f.` + d.docKey() + ` = c.doc WHERE c.node_id = ? AND c.rev = ?`
	words := wordsOf(sq.Q)
	for _, n := range found {
		if len(out) == limit {
			break
		}
		if narrowed && !d.searchMatch(ctx, userID, sq, n) {
			continue
		}
		// No trashed ancestor, and not in the vault: read before it went in, its words are still indexed.
		if in, err := d.InVault(ctx, userID, n.ID); err != nil || in {
			continue
		}
		var text string
		if err := d.db.QueryRowContext(ctx, body, n.ID, n.Rev).Scan(&text); errors.Is(err, sql.ErrNoRows) {
			continue // changed or gone since
		} else if err != nil {
			return nil, err
		}
		out = append(out, ContentHit{n, around(text, words)})
	}
	return out, nil
}
