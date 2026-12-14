package drive

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
