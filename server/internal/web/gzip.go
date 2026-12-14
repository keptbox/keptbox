package web

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
)

// TakesGzip says whether the client reads gzip.
func TakesGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, q, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") {
			q = strings.ReplaceAll(q, " ", "")
			return q != "q=0" && q != "q=0.0" && q != "q=0.00" && q != "q=0.000"
		}
	}
	return false
}

// zippedFiles are the web app's files as gzip, each made the first time it is asked for and kept: they are
// compiled in and never change. The app is a few MB of text that went over the line as it is.
type zippedFiles struct {
	root fs.FS
	made sync.Map // name -> []byte
}

var zippable = map[string]bool{".js": true, ".mjs": true, ".css": true, ".svg": true, ".json": true, ".webmanifest": true, ".wasm": true, ".txt": true, ".map": true}

// serve answers with the zipped file, or says it did not: the caller then sends it as it is.
func (z *zippedFiles) serve(w http.ResponseWriter, r *http.Request, name string) bool {
	ext := path.Ext(name)
	kind := mime.TypeByExtension(ext)
	if !zippable[ext] || kind == "" {
		return false
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if !TakesGzip(r) || r.Header.Get("Range") != "" {
		return false
	}
	body, ok := z.made.Load(name)
	if !ok {
		plain, err := fs.ReadFile(z.root, name)
		if err != nil {
			return false
		}
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		_, _ = gz.Write(plain)
		_ = gz.Close()
		body = buf.Bytes()
		z.made.Store(name, body)
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Length", strconv.Itoa(len(body.([]byte))))
	if r.Method != http.MethodHead {
		_, _ = w.Write(body.([]byte))
	}
	return true
}
