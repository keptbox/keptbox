package drive

import (
	"context"
	"encoding/hex"
	"io"
	"os"
	"strings"
	"sync/atomic"

	"github.com/zeebo/blake3"
)

// Progress is how far a copy, or a move from one disk to another, is (ADR 0104). It goes with the context of the
// work, which adds to it.
type Progress struct {
	files, doneFiles atomic.Int64
	bytes            atomic.Int64
	halves           atomic.Int64 // each byte once as it is written and once as it is read back and compared
	name             atomic.Pointer[string]
}

// ProgressNow is a Progress at one moment.
type ProgressNow struct {
	Files     int64  `json:"files"` // the files to copy; 0 when nothing has to be
	DoneFiles int64  `json:"done_files"`
	Bytes     int64  `json:"bytes"`
	DoneBytes int64  `json:"done_bytes"`
	Name      string `json:"name,omitempty"` // the file it is at
}

func (p *Progress) Now() (n ProgressNow) {
	n.Files, n.Bytes = p.files.Load(), p.bytes.Load()
	n.DoneFiles, n.DoneBytes = min(p.doneFiles.Load(), n.Files), min(p.halves.Load()/2, n.Bytes)
	if s := p.name.Load(); s != nil {
		n.Name = *s
	}
	return n
}

type progressKey struct{}

// WithProgress has what is copied with this context added to p.
func WithProgress(ctx context.Context, p *Progress) context.Context {
	return context.WithValue(ctx, progressKey{}, p)
}

func progressOf(ctx context.Context) *Progress {
	p, _ := ctx.Value(progressKey{}).(*Progress)
	if p == nil {
		p = &Progress{} // nobody looks
	}
	return p
}

// Expect adds what these items of userID's hold to the context's progress, as what is going to be copied. What
// cannot be read is said by the copying itself.
func (d *Drive) Expect(ctx context.Context, userID string, ids []string) {
	p, _ := ctx.Value(progressKey{}).(*Progress)
	if p == nil {
		return
	}
	for _, id := range ids {
		entries, err := d.ZipEntries(ctx, userID, []string{id})
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name, "/") {
				p.files.Add(1)
				p.bytes.Add(e.Size)
			}
		}
	}
}

// going is r, counted, and over as soon as its context is.
type going struct {
	ctx context.Context
	p   *Progress
	r   io.Reader
}

func (g going) Read(b []byte) (int, error) {
	if err := g.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := g.r.Read(b)
	g.p.halves.Add(int64(n))
	return n, err
}

// readBack is the checksum of a copy just written, counted as the second half of the work.
func (d *Drive) readBack(ctx context.Context, path string) (string, error) {
	f, err := d.openRead(path)
	if err != nil {
		return "", err
	}
	defer func(f *os.File) { f.Close() }(f)
	h := blake3.New()
	if _, err := io.Copy(h, going{ctx, progressOf(ctx), f}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
