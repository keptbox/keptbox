package drive_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) index() int {
	e.t.Helper()
	n, err := e.d.IndexPending(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) searchInside(q string) []drive.ContentHit {
	e.t.Helper()
	hits, err := e.d.SearchContent(e.ctx, e.user.ID, q, 50)
	if err != nil {
		e.t.Fatalf("%q: %v", q, err)
	}
	return hits
}

// holds says whether any file in the data folder contains s, database and log included.
func (e *env) holds(s string) bool {
	e.t.Helper()
	found := false
	err := filepath.WalkDir(e.cfg.DataDir, func(p string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(s)) {
			e.t.Logf("%q in %s", s, p)
			found = true
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return found
}

// indexed counts the search index's documents with this word, on either database.
func (e *env) indexed(word string) int {
	e.t.Helper()
	q := `SELECT count(*) FROM content_fts WHERE content_fts MATCH ?`
	if dbtest.OnPostgres() {
		q = `SELECT count(*) FROM content_fts WHERE body LIKE '%' || ? || '%'`
	}
	var n int
	if err := e.db.QueryRowContext(e.ctx, q, word).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func office(inner, xml string) string {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, _ := w.Create(inner)
	f.Write([]byte(xml))
	w.Close()
	return b.String()
}

func TestSearchInsideFiles(t *testing.T) {
	e := setup(t)
	notes := e.upload(e.root, "notes.txt", "The quick brown fox jumps over the lazy dog", "")
	doc := e.upload(e.root, "report.docx", office("word/document.xml", `<w:document xmlns:w="x"><w:p><w:t>Quarterly </w:t><w:t>elephant numbers</w:t></w:p></w:document>`), "")
	odt := e.upload(e.root, "letter.odt", office("content.xml", `<office:text xmlns:office="x"><text:p xmlns:text="y">Sevgili İstanbul çiçekçisi</text:p></office:text>`), "")
	e.upload(e.root, "photo.bin", "giraffe", "") // not a type that is read
	e.index()

	for q, want := range map[string]string{
		"brown":     notes.ID,
		"BROWN fox": notes.ID,
		"qui":       notes.ID, // what has been typed so far
		"elephant":  doc.ID,
		"cicekcisi": odt.ID, // without the Turkish letters
	} {
		hits := e.searchInside(q)
		if len(hits) != 1 || hits[0].Node.ID != want {
			t.Errorf("%q: %+v", q, hits)
		}
	}
	if hits := e.searchInside("elephant"); !strings.Contains(hits[0].Snippet, "elephant numbers") {
		t.Errorf("snippet: %q", hits[0].Snippet)
	}
	if hits := e.searchInside("giraffe"); len(hits) != 0 {
		t.Errorf("a file of another type was read: %+v", hits)
	}
}

// What people type is text, never query syntax.
// What a file deleted for good said must not stay readable anywhere in the data
// folder: not in pages the database freed, in its write-ahead log, or in the search
// index, where deleted words otherwise wait for the next merge.
func TestDeletedForGoodLeavesNoTrace(t *testing.T) {
	const words, rare, name = "the launch code is swordfish-marlin", "marlin", "moon-plans.txt"
	secrets := []string{words, rare, name}

	for _, how := range []struct {
		name string
		gone func(e *env, n drive.Node)
	}{
		{"one file", func(e *env, n drive.Node) {
			if err := e.purge(n.ID); err != nil {
				e.t.Fatal(err)
			}
		}},
		{"the whole trash", func(e *env, n drive.Node) {
			if _, err := e.d.EmptyTrash(e.ctx, e.user.ID); err != nil {
				e.t.Fatal(err)
			}
		}},
		{"old trash", func(e *env, n drive.Node) {
			time.Sleep(2 * time.Millisecond)
			if purged, err := e.d.PurgeOldTrash(e.ctx, time.Millisecond); err != nil || purged != 1 {
				e.t.Fatal(purged, err)
			}
		}},
	} {
		t.Run(how.name, func(t *testing.T) {
			e := setup(t)
			// Others around it, so that the pages it was on stay in use.
			for i := range 20 {
				e.upload(e.root, fmt.Sprintf("other-%d.txt", i), fmt.Sprintf("just some other words %d", i), "")
			}
			n := e.upload(e.root, name, words, "")
			e.index()
			if len(e.searchInside(rare)) != 1 || e.indexed(rare) != 1 {
				t.Fatal("not in the index to begin with")
			}
			if !e.holds(secrets[0]) {
				t.Fatal("the check finds nothing even before the delete")
			}
			if err := e.d.Trash(e.ctx, e.user.ID, n.ID, n.Rev); err != nil {
				t.Fatal(err)
			}
			how.gone(e, n)
			e.settle()
			for _, s := range secrets {
				if e.holds(s) {
					t.Errorf("%q is still in the data folder", s)
				}
			}
			// On PostgreSQL the database is not in the data folder: its index row must be gone at least
			// (the pages it was on are PostgreSQL's to reuse, ADR 0040).
			if e.indexed(rare) != 0 {
				t.Error("still in the search index")
			}
			if len(e.searchInside("just")) != 20 {
				t.Error("the other files are no longer found")
			}
		})
	}
}

func TestSearchInsideTakesAnyInput(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "a.txt", `say "hello" NEAR the door`, "")
	e.index()
	for _, q := range []string{`"`, `""`, `*`, `hello"`, `(`, `NEAR(`, `AND`, `OR NOT`, `body:hello`, `^hello`, `-`, `'`, `\`, `a"b*c`, "  "} {
		e.searchInside(q) // no error
	}
	if len(e.searchInside(`"hello"`)) != 1 {
		t.Error("quotes around a word")
	}
}

// Somebody pastes a whole letter into the search box, or sends half a megabyte of words on purpose: that took the index 79 seconds with not
// one file on the server (2026-12-28), and a few of them at once everybody else's turn.
func TestALongSearchTakesNoLongerThanAShortOne(t *testing.T) {
	e := setup(t)
	letter := strings.Repeat("Eine Rechnung über zwanzig Stühle und einen Tisch, geliefert am Montag. ", 200)
	e.upload(e.root, "letter.txt", letter, "")
	e.upload(e.root, "other.txt", "nothing of it", "")
	if old := e.upload(e.root, "old.txt", "old", ""); e.d.Trash(e.ctx, e.user.ID, old.ID, old.Rev) != nil {
		t.Fatal("not in the trash")
	}
	e.index()
	if hits := e.searchInside(letter); len(hits) != 1 || hits[0].Node.Name != "letter.txt" {
		t.Errorf("a letter pasted whole finds its file: %d hits", len(hits))
	}
	for name, q := range map[string]string{
		"half a megabyte of words": strings.Repeat("ab ", 170_000),
		"the shortest words":       strings.Repeat("a ", 200_000),
		"one word without end":     strings.Repeat("a", 500_000),
		"a language without gaps":  strings.Repeat("請求書", 60_000),
		"quotes":                   strings.Repeat(`"`, 200_000),
		"percent signs":            strings.Repeat("%", 200_000),
		"accents on one letter":    "a" + strings.Repeat("\u0301", 100_000),
		"broken letters":           strings.Repeat("\xff", 200_000),
	} {
		for where, search := range map[string]func() error{
			"inside": func() error { _, err := e.d.SearchContent(e.ctx, e.user.ID, q, 50); return err },
			"names":  func() error { _, err := e.d.SearchWith(e.ctx, e.user.ID, drive.SearchQuery{Q: q}, 50); return err },
			"trash":  func() error { _, err := e.d.SearchTrash(e.ctx, e.user.ID, q, 50); return err },
		} {
			began := time.Now()
			if err := search(); err != nil {
				t.Errorf("%s, %s: %.200v", name, where, err)
			}
			if took := time.Since(began); took > 2*time.Second {
				t.Errorf("%s, %s: took %v", name, where, took.Round(time.Second))
			}
		}
	}
}

// A book, a log or a long chat among the files: one letter typed into the search box held the server up for half a minute, a common word for
// eight seconds, and each letter typed asked again. What took so long was the piece of text around the words, not finding the file.
func TestSearchInsideALongTextIsQuick(t *testing.T) {
	e := setup(t)
	common := strings.Fields("the of and a to in is you that it he was for on are as with his they at be this have from or one had by word but not what all were we when your can said there use an each which she do how their if will up other about out many then them these so some")
	var book strings.Builder
	for i := 0; book.Len() < 1_000_000; i++ {
		book.WriteString(common[(i*i+i/7)%len(common)])
		if book.WriteByte(' '); i == 120_000 {
			book.WriteString("the captain's lantern went out. ")
		}
	}
	for _, name := range []string{"book.txt", "book 2.txt", "book 3.txt"} {
		e.upload(e.root, name, book.String(), "")
	}
	e.upload(e.root, "small.txt", "tea at the harbour", "")
	e.index()
	page := book.String()[500_000:503_000]
	for q, want := range map[string]struct {
		files int
		piece string
	}{
		"t":                {4, "t"},
		"the":              {4, "the"},
		"the of and a":     {3, "the"},
		"lantern the":      {3, "the captain's lantern went out. "},
		"went the lantern": {3, "captain's lantern went out"},
		page:               {3, strings.Fields(page)[1]},
	} {
		began := time.Now()
		hits := e.searchInside(q)
		if took := time.Since(began); took > 3*time.Second {
			t.Errorf("%.30q took %v", q, took.Round(time.Millisecond))
		} else {
			t.Logf("%.30q: %v", q, took.Round(time.Millisecond))
		}
		if len(hits) != want.files {
			t.Errorf("%.30q: %d files, want %d", q, len(hits), want.files)
		}
		for _, h := range hits {
			if !strings.Contains(h.Snippet, want.piece) && h.Node.Name != "small.txt" {
				t.Errorf("%.30q, %s: %q", q, h.Node.Name, h.Snippet)
			}
		}
	}
}

// With a filter more files are looked at than are asked for, and for folders none.
func TestSearchInsideGoesOnPastWhatAFilterLeavesOut(t *testing.T) {
	e := setup(t)
	for i := range 12 {
		e.upload(e.root, fmt.Sprintf("%d.txt", i), "a lantern", "")
	}
	e.upload(e.root, "last.md", "a lantern, and many more words so that it comes after the others in the list of what fits best", "")
	e.index()
	hits, err := e.d.SearchInside(e.ctx, e.user.ID, drive.SearchQuery{Q: "lantern", Ext: []string{"md"}}, 1)
	if err != nil || len(hits) != 1 || hits[0].Node.Name != "last.md" || !strings.Contains(hits[0].Snippet, "a lantern") {
		t.Errorf("the only one of its kind: %+v %v", hits, err)
	}
	if hits, err := e.d.SearchInside(e.ctx, e.user.ID, drive.SearchQuery{Q: "lantern"}, 5); err != nil || len(hits) != 5 {
		t.Errorf("no more than asked for: %d %v", len(hits), err)
	}
	gone, cancel := context.WithCancel(e.ctx)
	cancel()
	if hits, err := e.d.SearchInside(gone, e.user.ID, drive.SearchQuery{Q: "lantern", Category: drive.SearchFolders}, 5); err != nil || len(hits) != 0 {
		t.Errorf("folders have no text, and the index is not asked: %v %v", hits, err)
	}
}

func TestSearchInsideOnlyFindsWhatIsThere(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.txt", "first words", "")
	folder := e.mkdir(e.root, "Folder")
	inner := e.upload(folder, "b.txt", "inner words", "")
	e.index()

	// Changed content: the old words are gone, the new ones are found.
	f = e.upload(e.root, "a.txt", "second thoughts", "replace")
	if hits := e.searchInside("first"); len(hits) != 0 {
		t.Errorf("old words before reading: %+v", hits)
	}
	e.index()
	if len(e.searchInside("second")) != 1 || len(e.searchInside("first")) != 0 {
		t.Error("changed file")
	}

	// In the trash, also through its folder: not found. Back: found.
	if err := e.d.Trash(e.ctx, e.user.ID, folder.ID, folder.Rev); err != nil {
		t.Fatal(err)
	}
	if hits := e.searchInside("inner"); len(hits) != 0 {
		t.Errorf("trashed: %+v", hits)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, f.ID, f.Rev); err != nil {
		t.Fatal(err)
	}
	if hits := e.searchInside("second"); len(hits) != 0 {
		t.Errorf("trashed: %+v", hits)
	}

	// Deleted for good: the text goes too.
	if err := e.purge(f.ID); err != nil {
		t.Fatal(err)
	}
	if e.indexed("second") != 0 {
		t.Fatal("the text of a deleted file is still stored")
	}
	_ = inner
}

func TestSearchInsideIsPerUser(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "a.txt", "topsecret words", "")
	e.index()
	if hits, err := e.d.SearchContent(e.ctx, "someone-else", "topsecret", 50); err != nil || len(hits) != 0 {
		t.Fatalf("%v %+v", err, hits)
	}
}

// Files are from anyone: limits hold whatever a file claims.
func TestReadingForSearchIsBounded(t *testing.T) {
	e := setup(t)
	huge := strings.Repeat("filler ", 400_000) + "needleatend" // ~2.8 MB of text, over the limit
	e.upload(e.root, "long.txt", "needleatstart "+huge, "")
	bomb := "<a>" + strings.Repeat("<b>zip bomb text </b>", 3_000_000) + "</a>" // tiny once zipped
	e.upload(e.root, "bomb.docx", office("word/document.xml", bomb), "")
	e.upload(e.root, "fake.docx", "not a zip at all, needlefake", "")
	e.upload(e.root, "binary.txt", "needlebinary\x00\x01\x02", "")
	e.upload(e.root, "broken.odt", office("content.xml", "<a><b>needlebroken"), "")
	e.index()

	if len(e.searchInside("needleatstart")) != 1 || len(e.searchInside("needleatend")) != 0 {
		t.Error("the text limit does not hold")
	}
	if len(e.searchInside("needlefake")) != 0 || len(e.searchInside("needlebinary")) != 0 {
		t.Error("a file that is not what it says was indexed")
	}
	if len(e.searchInside("needlebroken")) != 1 {
		t.Error("what could be read of broken XML should count")
	}
	var longest int
	e.db.QueryRowContext(e.ctx, `SELECT max(length(body)) FROM content_fts`).Scan(&longest)
	if longest > 1<<20+1000 {
		t.Fatalf("stored %d bytes of one file", longest)
	}
}

func TestIndexingDoesNotRepeatItself(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "a.txt", "words", "")
	e.upload(e.root, "b.bin", "other", "")
	if n := e.index(); n != 1 {
		t.Fatalf("read %d", n)
	}
	if n := e.index(); n != 0 {
		t.Fatalf("read %d files again", n)
	}
}

// script writes a program for the indexer to run in pdftotext's place.
func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pdftotext")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// textPDF is a one-page PDF that says words.
func textPDF(words string) string {
	content := "BT /F1 12 Tf 20 100 Td (" + words + ") Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 400 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	out := "%PDF-1.4\n"
	offsets := []int{}
	for i, o := range objects {
		offsets = append(offsets, len(out))
		out += fmt.Sprintf("%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := len(out)
	out += fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, o := range offsets {
		out += fmt.Sprintf("%010d 00000 n \n", o)
	}
	return out + fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
}

// PDFs are read by pdftotext, given the file on its standard input and nothing else; without it they
// are not read; what it writes is bounded however much it writes (2026-12-06: PDFs were not searched).
func TestPDFsAreSearchedWithPdftotext(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "before.pdf", "giraffe", "")
	e.index()
	if hits := e.searchInside("giraffe"); len(hits) != 0 {
		t.Fatalf("read without pdftotext: %+v", hits)
	}
	// The fake says back what it is given, and only when asked as the indexer asks.
	e.d.PDFText = script(t, `[ "$*" = "-q -enc UTF-8 -nopgbrk - -" ] || exit 3; cat`)
	lease := e.upload(e.root, "lease.pdf", "Lease of the Moda flat", "")
	e.upload(e.root, "lease.txt.bin", "Moda", "") // not a PDF: never given to it
	e.index()
	if hits := e.searchInside("Moda"); len(hits) != 1 || hits[0].Node.ID != lease.ID {
		t.Fatalf("%+v", hits)
	}
	// One that never stops writing is cut off, and the indexing goes on.
	e.d.PDFText = script(t, `yes marmalade`)
	e.upload(e.root, "endless.pdf", "x", "")
	start := time.Now()
	e.index()
	if time.Since(start) > 20*time.Second || e.indexed("marmalade") != 1 {
		t.Fatalf("not bounded: %v, %d", time.Since(start), e.indexed("marmalade"))
	}
}

// With the real pdftotext, where it is installed (the Docker image; the host the e2e tests run on).
func TestARealPDFIsSearched(t *testing.T) {
	program, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Skip("pdftotext is not installed here")
	}
	e := setup(t)
	e.d.PDFText = program
	doc := e.upload(e.root, "tenancy.pdf", textPDF("Tenancy of the Moda flat in Kadikoy"), "")
	e.upload(e.root, "broken.pdf", "%PDF-1.4 not really", "")
	e.index()
	if hits := e.searchInside("kadikoy"); len(hits) != 1 || hits[0].Node.ID != doc.ID {
		t.Fatalf("%+v", hits)
	}
}
