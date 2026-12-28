package drive

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// What is typed becomes quoted words for PostgreSQL's index (ADR 0040), never its query syntax, without
// accents as the index keeps them, all needed, the last one the start of a word.
func TestTypedWordsForPostgresSearch(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "",
		"   ":                    "",
		"brown":                  "'brown':*",
		"BROWN fox":              "'BROWN' & 'fox':*",
		"çiçekçi İstanbul":       "'cicekci' & 'Istanbul':*",
		"it's":                   "'it''s':*",
		`back\slash`:             `'back\\slash':*`,
		"a & b | !c <-> d:* (e)": "'a' & '&' & 'b' & '|' & '!c' & '<->' & 'd:*' & '(e)':*",
		"'; DROP TABLE nodes;--": "''';' & 'DROP' & 'TABLE' & 'nodes;--':*",
	} {
		if got := tsQuery(in); got != want {
			t.Errorf("tsQuery(%q)\n got %s\nwant %s", in, got, want)
		}
	}
}

// However much is typed, the index has an end of words, of their parts and of letters to look for, and the last word counts still.
func TestTheWordsOfASearchHaveAnEnd(t *testing.T) {
	many := func(n int, sep string) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "%c%c%s", 'a'+i%26, 'a'+i/26%26, sep)
		}
		return b.String()
	}
	for what, q := range map[string]string{
		"one letter again and again": strings.Repeat("a/", 5000), "different words": many(600, " "), "different parts": many(600, "-"),
		"one long word": strings.Repeat("ç", 5000), "signs alone": strings.Repeat("/ ", 5000), "all of it": many(60, "-") + " " + many(600, " "),
	} {
		words := wordsOf(q)
		all := strings.Join(words, " ")
		parts := 0
		for at := 0; ; parts++ {
			_, to, ok := nextWord(all, at)
			if !ok {
				break
			}
			at = to
		}
		if len(words) == 0 || len(words) > 32 || parts > 100 || utf8.RuneCountInString(all) > 1000 {
			t.Errorf("%s: %d words, %d parts, %d letters", what, len(words), parts, utf8.RuneCountInString(all))
		}
	}
	short := many(40, " ")
	if got, want := wordsOf(short), strings.Fields(short); len(got) != 32 || got[0] != want[0] || got[31] != want[39] {
		t.Errorf("the first ones and the last: %q", got)
	}
	if got := strings.Join(wordsOf("The the THE thé water of the"), "|"); got != "The|water|of|the" {
		t.Errorf("each once: %q", got)
	}
}

// A PDF made to be slow to read gives up after the time limit, with no text.
func TestASlowPDFIsGivenUpOn(t *testing.T) {
	slow := filepath.Join(t.TempDir(), "pdftotext")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	defer func(was time.Duration) { pdfTimeout = was }(pdfTimeout)
	pdfTimeout = 300 * time.Millisecond
	start := time.Now()
	text, err := pdfText(context.Background(), slow, strings.NewReader("%PDF"))
	if err != nil || text != "" || time.Since(start) > 5*time.Second {
		t.Fatalf("%q %v after %v", text, err, time.Since(start))
	}
}

func zipWithXML(xml string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.Create("word/document.xml")
	if err != nil {
		panic(err)
	}
	if _, err := f.Write([]byte(xml)); err != nil {
		panic(err)
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// A tiny zipped document of unclosed start tags must not make encoding/xml allocate hundreds of MB
// on its unbounded element stack, nor may a flood of empty tags spin forever.
func TestDocumentTextBoundsXMLDepthAndTokens(t *testing.T) {
	// 2 million unclosed <a> tags (~6 MB XML, ~6 KB zipped): previously allocated ~160 MB+.
	bomb := zipWithXML(strings.Repeat("<a>", 2_000_000))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	text, err := documentText(bytes.NewReader(bomb), int64(len(bomb)), "word/document.xml")
	runtime.ReadMemStats(&after)
	if err != nil || text != "" {
		t.Fatalf("unclosed tag bomb: got %q, %v; want empty text", text, err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 8<<20 {
		t.Fatalf("unclosed tag bomb allocated %d MB, want <= 8 MB", took>>20)
	}

	// Closed-tag flood (<a></a> repeated): depth stays 1, so token limit must stop it quickly.
	flood := zipWithXML(strings.Repeat("<a></a>", 1_000_000))
	start := time.Now()
	text, err = documentText(bytes.NewReader(flood), int64(len(flood)), "word/document.xml")
	if err != nil || text != "" {
		t.Fatalf("closed tag flood: got %q, %v; want empty text", text, err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("closed tag flood took %v", time.Since(start))
	}

	// Normal document with realistic nesting still returns its words.
	okDoc := zipWithXML(`<w:document><w:body>` + strings.Repeat(`<w:p><w:r><w:t>hello world</w:t></w:r></w:p>`, 20) + `</w:body></w:document>`)
	text, err = documentText(bytes.NewReader(okDoc), int64(len(okDoc)), "word/document.xml")
	if err != nil || !strings.Contains(text, "hello world") {
		t.Fatalf("normal document: %q, %v", text, err)
	}
}

// A single start element with millions of bare attributes or xmlns declarations must not allocate
// hundreds of MB inside dec.Token(), and elements with excessive attribute counts or cumulative
// attribute bytes must be stopped at the token level.
func TestDocumentTextBoundsXMLAttributes(t *testing.T) {
	// 1. Bare attribute flood inside token #1 (3 MB uncompressed, ~4 KB zipped).
	bareBomb := zipWithXML("<a " + strings.Repeat("ab ", 1_000_000) + ">hello</a>")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	text, err := documentText(bytes.NewReader(bareBomb), int64(len(bareBomb)), "word/document.xml")
	runtime.ReadMemStats(&after)
	if err != nil || text != "" {
		t.Fatalf("bare attribute bomb: got %q, %v; want empty text", text, err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 8<<20 {
		t.Fatalf("bare attribute bomb allocated %d MB, want <= 8 MB", took>>20)
	}

	// 2. xmlns flood inside token #1 (3 MB uncompressed, ~4 KB zipped).
	xmlnsBomb := zipWithXML("<a " + strings.Repeat("xmlns ", 500_000) + ">hello</a>")
	runtime.ReadMemStats(&before)
	text, err = documentText(bytes.NewReader(xmlnsBomb), int64(len(xmlnsBomb)), "word/document.xml")
	runtime.ReadMemStats(&after)
	if err != nil || text != "" {
		t.Fatalf("xmlns bomb: got %q, %v; want empty text", text, err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 8<<20 {
		t.Fatalf("xmlns bomb allocated %d MB, want <= 8 MB", took>>20)
	}

	// 3. Attribute count per element over limit (small tag, fits under tag byte cap).
	var manyAttrs strings.Builder
	manyAttrs.WriteString("<w:p")
	for range 300 {
		manyAttrs.WriteString(` x="1"`)
	}
	manyAttrs.WriteString(">hello</w:p>")
	manyAttrDoc := zipWithXML(manyAttrs.String())
	if text, err := documentText(bytes.NewReader(manyAttrDoc), int64(len(manyAttrDoc)), "word/document.xml"); err != nil || text != "" {
		t.Fatalf("too many attrs on one element: got %q, %v; want empty text", text, err)
	}

	// 4. Total attribute bytes across elements over limit.
	bigAttrElem := `<w:r a="` + strings.Repeat("x", 4096) + `"/>`
	totalAttrDoc := zipWithXML(`<w:document>` + strings.Repeat(bigAttrElem, 1200) + `<w:t>hello</w:t></w:document>`)
	if text, err := documentText(bytes.NewReader(totalAttrDoc), int64(len(totalAttrDoc)), "word/document.xml"); err != nil || text != "" {
		t.Fatalf("total attribute bytes over limit: got %q, %v; want empty text", text, err)
	}

	// 5. Realistic document with namespaces and an apostrophe inside a comment still indexes.
	var ns strings.Builder
	ns.WriteString(`<w:document`)
	for i := range 30 {
		ns.WriteString(` xmlns:ns` + string(rune('a'+i%26)) + string(rune('0'+i/26)) + `="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`)
	}
	ns.WriteString(`><!-- don't break on quotes in comments --><w:body><w:p><w:r><w:t>hello world</w:t></w:r></w:p></w:body></w:document>`)
	okDoc := zipWithXML(ns.String())
	if text, err := documentText(bytes.NewReader(okDoc), int64(len(okDoc)), "word/document.xml"); err != nil || !strings.Contains(text, "hello world") {
		t.Fatalf("normal doc with namespaces & comment: %q, %v", text, err)
	}
}
