// Package web serves the web app, which is built from ../web into dist/ and
// compiled into the binary, so the server needs no separate web server.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
)

//go:embed all:dist
var dist embed.FS

const notBuilt = `<!doctype html><meta charset="utf-8"><title>KeptBox</title>
<p style="font:15px system-ui;margin:3rem">The KeptBox server is running, but this binary was built without the web app.
Build it with <code>pnpm --dir web build</code> and rebuild the server.</p>`

// InlineScriptHashes returns the Content-Security-Policy sources
// ('sha256-…') of the inline scripts in index.html, so that the policy can
// allow exactly these and no other inline script.
func InlineScriptHashes() []string {
	root, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil
	}
	return scriptHashes(root)
}

var inlineScript = regexp.MustCompile(`(?s)<script(\s[^>]*)?>(.*?)</script>`)

func scriptHashes(root fs.FS) []string {
	body, err := fs.ReadFile(root, "index.html")
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range inlineScript.FindAllSubmatch(body, -1) {
		if strings.Contains(string(m[1]), "src=") {
			continue // loaded from 'self', not inline
		}
		sum := sha256.Sum256(m[2])
		out = append(out, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return out
}

// Handler serves static files and falls back to index.html for client-side routes.
func Handler() http.Handler {
	root, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return handler(root)
}

func handler(root fs.FS) http.Handler {
	files := http.FileServerFS(root)
	zipped := &zippedFiles{root: root}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if st, err := fs.Stat(root, name); err == nil && !st.IsDir() {
				if strings.HasPrefix(name, "_app/immutable/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				if !zipped.serve(w, r, name) {
					files.ServeHTTP(w, r)
				}
				return
			}
			// A missing asset is a real 404, not a client-side route.
			if strings.HasPrefix(name, "_app/") || path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		serveIndex(w, r, root)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request, root fs.FS) {
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	body, err := fs.ReadFile(root, "index.html")
	if err != nil {
		body = []byte(notBuilt)
	}
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}
