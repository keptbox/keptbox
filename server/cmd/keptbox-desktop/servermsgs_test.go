package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// The server's messages in the window are the web app's translations of them, not a second copy kept by
// hand: servermsgs.go is made from web/src/lib/i18n by this test (KEPT_UPDATE=1 writes it), and the test
// fails when the two differ (K1808).
func TestTheServersMessagesAreTheWebs(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "web", "src", "lib", "i18n")
	src, err := os.ReadFile(filepath.Join(dir, "server.ts"))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, m := range regexp.MustCompile(`message\('((?:[^'\\]|\\.)*)'\)`).FindAllStringSubmatch(string(src), -1) {
		keys = append(keys, strings.ReplaceAll(m[1], `\'`, `'`))
	}
	if len(keys) < 50 {
		t.Fatalf("only %d of the server's messages read", len(keys))
	}
	files, _ := filepath.Glob(filepath.Join(dir, "??.json"))
	all := map[string]map[string]string{}
	for _, f := range files {
		lang := strings.TrimSuffix(filepath.Base(f), ".json")
		if lang == "en" {
			continue // the list of the texts, in English
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var cat map[string]string
		if err := json.Unmarshal(b, &cat); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		mine := map[string]string{}
		for _, k := range keys {
			if v, ok := cat[k]; ok && v != k { // not translated yet: English, as without it
				mine[k] = v
			}
		}
		all[lang] = mine
	}
	if len(all["tr"]) < len(keys) {
		t.Fatalf("the web's Turkish has %d of the %d messages", len(all["tr"]), len(keys))
	}
	var out bytes.Buffer
	out.WriteString("// Code made by TestTheServersMessagesAreTheWebs from web/src/lib/i18n; KEPT_UPDATE=1 makes it again. DO NOT EDIT.\n\npackage main\n\n")
	out.WriteString("// serverCatalogs are the web app's translations of the server's messages.\nvar serverCatalogs = map[string]map[string]string{\n")
	langs := make([]string, 0, len(all))
	for l := range all {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	for _, l := range langs {
		fmt.Fprintf(&out, "%q: {\n", l)
		ks := make([]string, 0, len(all[l]))
		for k := range all[l] {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			fmt.Fprintf(&out, "%s: %s,\n", strconv.Quote(k), strconv.Quote(all[l][k]))
		}
		out.WriteString("},\n")
	}
	out.WriteString("}\n")
	want, err := format.Source(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("KEPT_UPDATE") == "1" {
		if err := os.WriteFile("servermsgs.go", want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, _ := os.ReadFile("servermsgs.go")
	if !bytes.Equal(have, want) {
		t.Fatal("servermsgs.go is not the web's translations: run the test with KEPT_UPDATE=1")
	}
}

// A message the server sends comes in the person's language; one with details added stays as it is.
func TestAServersMessageIsSaidInTheLanguage(t *testing.T) {
	was := language
	defer func() { language = was }()
	language = "tr"
	if got := TS("wrong username or password"); got == "wrong username or password" || got == "" {
		t.Fatalf("%q", got)
	}
	if got := TS("invalid name: name is empty"); got != "invalid name: name is empty" {
		t.Fatalf("%q", got)
	}
	language = "en"
	if got := TS("wrong username or password"); got != "wrong username or password" {
		t.Fatalf("%q", got)
	}
}

// What the window says of a refusal: the server's message in the person's language.
func TestARefusalIsSaidInTheLanguage(t *testing.T) {
	was := language
	defer func() { language = was }()
	language = "tr"
	refused := fmt.Errorf("adding: %w", &desktop.APIError{Status: 409, Code: "conflict", Message: "an item with this name already exists"})
	if got := said(refused); got != serverCatalogs["tr"]["an item with this name already exists"] {
		t.Fatalf("%q", got)
	}
	if got := said(&desktop.APIError{Status: 401}); got != catalogs["tr"]["Wrong name or password."] {
		t.Fatalf("%q", got)
	}
}
