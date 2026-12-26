package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strconv"
	"strings"
	"testing"
)

// A program started from a terminal has the terminal's language in its environment: on macOS and Windows the person's is the
// system's own.
func TestTheLanguageIsTheSystems(t *testing.T) {
	english := func(k string) string { return map[string]string{"LANG": "en_US.UTF-8"}[k] }
	none := func(string) string { return "" }
	for _, c := range []struct {
		goos   string
		env    func(string) string
		system string
		want   string
	}{
		{"darwin", english, "tr-TR", "tr"},
		{"windows", english, "tr-TR", "tr"},
		{"linux", english, "tr-TR", "en"},
		{"linux", none, "tr-TR", "tr"},
		{"linux", func(string) string { return "C" }, "", "en"},
		{"darwin", none, "", "en"},
	} {
		if got := systemLanguage(c.goos, c.env, c.system); got != c.want {
			t.Errorf("%s, system %q: %s, not %s", c.goos, c.system, got, c.want)
		}
	}
}

// The question before copies are deleted for good stood in English in a Turkish window: every text of the program has a
// translation, and with the same places for numbers and names.
func TestEveryTextIsTranslated(t *testing.T) {
	parsed, err := parser.ParseDir(token.NewFileSet(), ".", func(f fs.FileInfo) bool { return !strings.HasSuffix(f.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := func(e ast.Expr) string {
		if l, ok := e.(*ast.BasicLit); ok && l.Kind == token.STRING {
			s, _ := strconv.Unquote(l.Value)
			return s
		}
		return ""
	}
	texts, named := map[string]bool{}, map[string]string{}
	for _, p := range parsed {
		ast.Inspect(p, func(n ast.Node) bool {
			if v, ok := n.(*ast.ValueSpec); ok {
				for i := range v.Values {
					named[v.Names[i].Name] = text(v.Values[i])
				}
			}
			return true
		})
		ast.Inspect(p, func(n ast.Node) bool {
			var said []ast.Expr
			switch v := n.(type) {
			case *ast.CallExpr:
				if f, ok := v.Fun.(*ast.Ident); ok && f.Name == "T" {
					said = v.Args
				}
			case *ast.CompositeLit:
				if f, ok := v.Type.(*ast.Ident); ok && f.Name == "copyWords" {
					said = v.Elts
				}
			}
			for _, e := range said {
				s := text(e)
				if id, ok := e.(*ast.Ident); ok {
					s = named[id.Name]
				}
				if s != "" {
					texts[s] = true
				}
			}
			return true
		})
	}
	if len(texts) < 200 {
		t.Fatalf("only %d texts found", len(texts))
	}
	for l, c := range catalogs {
		for s := range texts {
			if c[s] == "" {
				t.Errorf("%s has no %q", l, s)
			} else if strings.Count(c[s], "%") != strings.Count(s, "%") {
				t.Errorf("%s: %q is not %q", l, c[s], s)
			}
		}
	}
}
