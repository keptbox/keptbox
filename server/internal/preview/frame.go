package preview

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/machine"
)

// Pictures of what Go cannot decode, from programs installed beside the server (K115): ffmpeg for a frame
// of a video, pdftoppm (poppler) for a PDF's first page. Both are optional: without them a picture comes
// from the phone or the browser that sees the file first, as before. With them, every video and PDF has
// one, whichever way it came (WebDAV, a folder backup, the web).
//
// They read untrusted files, so: only the file protocol and only real video containers for ffmpeg (a
// "video" that is an HLS playlist would otherwise make it read other files or addresses and draw them into
// the picture); a time limit and a bound on their memory; and what they answer is decoded and encoded again like a picture from a
// client, so nothing but pixels is kept.

type framers struct {
	ffmpeg, pdftoppm string
	pdfPython        string // without pdftoppm: a python with pypdfium2 and OpenCV, and the script to draw with
	pdfScript        string
}

func (f *framers) pdf() bool { return f.pdftoppm != "" || f.pdfPython != "" }

// UseHelpers takes the programs fetched by the server itself (K1717): their ffmpeg, known and new, in place
// of an installed one; their PDF drawing where pdftoppm is not installed. KEPT_FRAMES=off still keeps them
// off.
func (s *Service) UseHelpers(ffmpeg, python, pdfScript string) {
	if config.SwitchedOff(os.Getenv("KEPT_FRAMES")) {
		return
	}
	f := *s.framers.Load()
	if ffmpeg != "" {
		f.ffmpeg = ffmpeg
	}
	if f.pdftoppm == "" && python != "" && pdfScript != "" {
		f.pdfPython, f.pdfScript = python, pdfScript
	}
	s.framers.Store(&f)
	s.noFrameMu.Lock()
	s.noFrame = nil // these may do what the ones before could not
	s.noFrameMu.Unlock()
}

// findFramers looks for the programs; KEPT_FRAMES=off leaves the pictures to the clients, as before them
// (the browser tests do, to keep testing the browser's way).
func findFramers() framers {
	var f framers
	if config.SwitchedOff(os.Getenv("KEPT_FRAMES")) {
		return f
	}
	f.ffmpeg, _ = exec.LookPath("ffmpeg")
	f.pdftoppm, _ = exec.LookPath("pdftoppm")
	return f
}

// The containers ffmpeg may open: those phones and cameras make. Not hls, concat, image2 or the like.
const videoFormats = "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,avi,mpegts,flv,asf"

var frameTimeout = 30 * time.Second // a variable for tests

var videoEndings = map[string]bool{".mp4": true, ".m4v": true, ".mov": true, ".3gp": true, ".3g2": true, ".mkv": true, ".webm": true, ".avi": true, ".ts": true, ".mts": true, ".m2ts": true, ".flv": true, ".wmv": true}

func isVideo(name, mime string) bool {
	return strings.HasPrefix(mime, "video/") || videoEndings[strings.ToLower(filepath.Ext(name))]
}

func isPDF(name, mime string) bool {
	return mime == "application/pdf" || strings.ToLower(filepath.Ext(name)) == ".pdf"
}

// CanFrame reports whether a picture of this file can be made here.
func (s *Service) CanFrame(name, mime string) bool {
	f := s.framers.Load()
	return (f.ffmpeg != "" && isVideo(name, mime)) || (f.pdf() && isPDF(name, mime))
}

// ErrNoFrame: the program made no picture of it (no video stream, a broken file, not allowed).
var ErrNoFrame = errors.New("no picture could be made of this file")

// Frame makes a picture of a file and keeps it under key, in every size, as StoreThumbnail does with one from
// a client. The program gets the open file and not its path: by the time it starts there may be a link in that
// place, on a disk others write to, and it would follow that to anybody's film.
func (s *Service) Frame(ctx context.Context, key, name, mime string, f *os.File) error {
	if key == "" || strings.ContainsAny(key, `/\.`) || f == nil {
		return ErrUnsupported
	}
	parent := ctx
	// A few at a time, as every decode: a grid of films must not start a program for each at once.
	// Wait using parent so queuing never eats into frameTimeout or marks a film as having no frame.
	var release func()
	for {
		var err error
		if release, err = s.Limit(parent); err != nil {
			return err
		}
		// Somebody else may have had it tried while we waited.
		if s.HasThumbnail(key) {
			release()
			return nil
		}
		if s.hadNoFrame(key) {
			release()
			return ErrNoFrame
		}
		// Or is at it now: that one picture does for all who ask. The place goes to another file meanwhile.
		busy := s.claim(key)
		if busy == nil {
			break
		}
		release()
		select {
		case <-busy:
		case <-parent.Done():
			return parent.Err()
		}
	}
	defer s.unclaim(key) // once the picture is kept, or it is noted that there is none
	runCtx, cancel := context.WithTimeout(parent, frameTimeout)
	defer cancel()
	var data []byte
	fr := s.framers.Load()
	switch {
	case fr.ffmpeg != "" && isVideo(name, mime):
		// A second in, past a black first frame; a film shorter than that from its start.
		for _, at := range []string{"1", "0"} {
			if data = s.run(runCtx, f, fr.ffmpeg, ffmpegArgs(at, given(f))...); len(data) > 0 {
				break
			}
		}
	case fr.pdf() && isPDF(name, mime):
		data = s.firstPage(runCtx, fr, f)
	default:
		release()
		return ErrUnsupported
	}
	if len(data) == 0 {
		// Cut off because the caller left (or its own deadline expired), it says nothing about the file.
		// Noted before the slot is given on: whoever gets it next asks first whether it was tried.
		if parent.Err() == nil && (runCtx.Err() == nil || errors.Is(runCtx.Err(), context.DeadlineExceeded)) {
			s.noteNoFrame(key)
		}
		release()
		return ErrNoFrame
	}
	release() // StoreThumbnail takes a slot of its own
	return s.StoreThumbnail(parent, key, data)
}

// frameAgain is after how long a file without a picture is tried once more; noFrameMost how many are known.
const (
	frameAgain  = 6 * time.Hour
	noFrameMost = 10_000
)

// claim takes the drawing of this file's picture on, and answers nil; or, when somebody is at it, what is closed at its end.
func (s *Service) claim(key string) <-chan struct{} {
	s.noFrameMu.Lock()
	defer s.noFrameMu.Unlock()
	if busy, ok := s.framing[key]; ok {
		return busy
	}
	if s.framing == nil {
		s.framing = map[string]chan struct{}{}
	}
	s.framing[key] = make(chan struct{})
	return nil
}

func (s *Service) unclaim(key string) {
	s.noFrameMu.Lock()
	defer s.noFrameMu.Unlock()
	close(s.framing[key])
	delete(s.framing, key)
}

func (s *Service) hadNoFrame(key string) bool {
	s.noFrameMu.Lock()
	defer s.noFrameMu.Unlock()
	at, ok := s.noFrame[key]
	return ok && time.Since(at) < frameAgain
}

func (s *Service) noteNoFrame(key string) {
	s.noFrameMu.Lock()
	defer s.noFrameMu.Unlock()
	if s.noFrame == nil || len(s.noFrame) >= noFrameMost {
		s.noFrame = map[string]time.Time{}
	}
	s.noFrame[key] = time.Now()
}

// ffmpegArgs asks for one frame of the file at path, [at] seconds in. The two whitelists are what keeps
// an older ffmpeg (4.x, 6.x, as distributions ship) from following a playlist or a concat list to other
// files or addresses: ffmpeg 9 refuses those by itself, so the tests check that they are always asked.
//
// It would start as many threads as there are cores for each of its parts, and each holds pictures of its own: for one frame that is
// three times the memory and no time won. And no film has more pixels than a photo may have here, as an 8K one has 33 million.
func ffmpegArgs(at, path string) []string {
	return []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-filter_threads", "1",
		"-threads", "2", "-max_pixels", strconv.Itoa(MaxPixels),
		"-protocol_whitelist", "file", "-format_whitelist", videoFormats,
		"-ss", at, "-i", "file:" + path,
		"-frames:v", "1", "-vf", "scale='min(2048,iw)':'min(2048,ih)':force_original_aspect_ratio=decrease",
		"-threads", "1", "-f", "mjpeg", "-q:v", "3", "pipe:1"}
}

// firstPage has pdftoppm draw the first page into a folder of its own, and reads it: it does not write a
// single page to its output.
func (s *Service) firstPage(ctx context.Context, fr *framers, file *os.File) []byte {
	dir, err := os.MkdirTemp("", "kept-page-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	if fr.pdftoppm != "" {
		if s.run(ctx, file, fr.pdftoppm, "-q", "-jpeg", "-f", "1", "-l", "1", "-singlefile", "-scale-to", "2048", given(file), filepath.Join(dir, "page")) == nil {
			return nil
		}
	} else if s.run(ctx, file, fr.pdfPython, fr.pdfScript, given(file), filepath.Join(dir, "page.jpg")) == nil {
		return nil // pdfium, through the fetched python (K1717)
	}
	f, err := os.Open(filepath.Join(dir, "page.jpg"))
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBrowserThumbnail+1))
	if err != nil || len(data) > MaxBrowserThumbnail {
		return nil
	}
	return data
}

// given is the name under which a program that run starts finds the file it was given: opened anew there, from
// its beginning, and the same one whatever is at its path by then.
func given(f *os.File) string {
	if runtime.GOOS == "linux" {
		return "/proc/self/fd/3"
	}
	return f.Name()
}

// run answers what the program wrote (an empty answer when it wrote nothing), or nil when it failed, took too
// long or wrote too much.
func (s *Service) run(ctx context.Context, f *os.File, program string, args ...string) []byte {
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stdout = &limited{buf: &out, max: MaxBrowserThumbnail}
	cmd.Stderr = nil
	if runtime.GOOS == "linux" {
		cmd.ExtraFiles = []*os.File{f} // its third, after the usual three
	}
	cmd.WaitDelay = 2 * time.Second // what it may have started itself does not hold the place
	err := cmd.Start()
	if err == nil {
		if err := machine.Bound(cmd.Process.Pid, s.programMemory); err != nil && s.log != nil {
			s.log.Debug("no bound on its memory", "program", filepath.Base(program), "err", err)
		}
		err = cmd.Wait()
	}
	if err != nil {
		if s.log != nil && ctx.Err() == nil {
			s.log.Debug("no frame", "program", filepath.Base(program), "err", err)
		}
		return nil
	}
	return append([]byte{}, out.Bytes()...)
}

// limited keeps at most max bytes and then refuses, which stops the program.
type limited struct {
	buf *bytes.Buffer
	max int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		return 0, errors.New("too much")
	}
	return l.buf.Write(p)
}
