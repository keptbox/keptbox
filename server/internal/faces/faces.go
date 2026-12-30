// Package faces runs the faces helper (ADR 0039): a small Python program with OpenCV beside the server,
// started once and fed a picture's path a line at a time. Without python3 and OpenCV there is no helper,
// and no faces; nothing else changes.
package faces

import (
	"archive/zip"
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/drive"
)

//go:embed faces.py
var script []byte

// Model is one of the two the helper needs, fetched once and checked. SHA256 and Size are the model's own;
// one that comes inside a package (Member of the zip at URL) is checked as the package first, by PackSHA256
// and PackSize, then as itself.
type Model struct {
	File, URL, SHA256 string
	Size              int64
	Member            string
	PackSHA256        string
	PackSize          int64
}

// The models: OpenCV Zoo's YuNet (MIT) finds the faces, SFace (Apache 2.0) turns each into numbers.
// YuNet comes in two: the 2023 one needs OpenCV 4.8 or newer, and the 2022 one runs on older OpenCVs
// only (4.6 is what Debian 12 and Ubuntu 24.04 install; measured both ways, K1715). Each is fetched
// from a fixed commit, so the address cannot come to mean another file.
var (
	YuNet2023 = Model{"face_detection_yunet_2023mar.onnx", "https://media.githubusercontent.com/media/opencv/opencv_zoo/f12e12798e8314f7c074a6656816c048dcc95b7a/models/face_detection_yunet/face_detection_yunet_2023mar.onnx", "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4", 232589, "", "", 0}
	YuNet2022 = Model{"face_detection_yunet_2022mar.onnx", "https://media.githubusercontent.com/media/opencv/opencv_zoo/c97242ce7f2a554e288b50eabd9f5df957e78801/models/face_detection_yunet/face_detection_yunet_2022mar.onnx", "50ef07f702a31741ca46a4c0d947773b64143b9362780237bf0d427d6c79bab7", 345478, "", "", 0}
	SFace     = Model{"face_recognition_sface_2021dec.onnx", "https://media.githubusercontent.com/media/opencv/opencv_zoo/ba91a3b91d00d76e86540d4013f944bd6b514e39/models/face_recognition_sface/face_recognition_sface_2021dec.onnx", "0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79", 38696353, "", "", 0}
)

// ArcFace is InsightFace's recognizer w600k_r50, from InsightFace's own buffalo_l package of its v0.7
// release (K1716, K1723): better at telling people apart (on the test photos the same person 0.82 and up,
// different people 0.20 at most; SFace 0.67 and 0.33), 512 numbers a face, 174 MB (the package 289 MB).
// The administrator's choice, never the default.
var ArcFace = Model{"arcface_w600k_r50.onnx", "https://github.com/deepinsight/insightface/releases/download/v0.7/buffalo_l.zip", "4c06341c33c2ca1f86781dab0e829f88ad5b64be9fba56e56bc9ebdefc619e43", 174383860,
	"w600k_r50.onnx", "80ffe37d8a5940d59a7384c201a2a38d4741f2f3c51eef46ebb28218a7b0ca2f", 288621354}

// The recognizers to choose from: Light (SFace) and ArcFace; or Off, no faces looked for at all, nothing
// fetched and no helper started (the owner, 2026-12-09: finding faces must not be a must).
const (
	Off         = "off"
	Light       = "light"
	ArcFaceName = "arcface"
)

// Idle is how long the helper stays with nothing to read before it ends, giving back its memory (about
// 0.5 GB with Light, 1.2 GB with ArcFace, measured); the next photo starts it again (the owner, 2026-12-09).
const Idle = 5 * time.Minute

// ModelsWith is ModelsFor with the recognizer chosen.
func ModelsWith(version, choice string) []Model {
	m := ModelsFor(version)
	if choice == ArcFaceName {
		m[1] = ArcFace
	}
	return m
}

// ModelsFor answers the two models an OpenCV of this version runs: the detector, then the recognizer.
func ModelsFor(version string) []Model {
	var major, minor int
	fmt.Sscanf(version, "%d.%d", &major, &minor)
	if major > 4 || major == 4 && minor >= 8 {
		return []Model{YuNet2023, SFace}
	}
	return []Model{YuNet2022, SFace}
}

// Choice is the recognizer chosen.
func (f *Finder) Choice() string { return f.choice }

// size is how many numbers a face is with the recognizer in use.
func (f *Finder) size() int {
	if f.models[1] == ArcFace {
		return drive.FaceSizeArcFace
	}
	return drive.FaceSize
}

// Status is how fetching the models goes, for the admin page (K1740): the file on its way, how much of
// it has come, and the last error. Safe to read while it is written.
type Status struct {
	mu    sync.Mutex
	name  string
	done  int64
	total int64
	err   string
}

// StatusNow answers the file on its way ("" when none), its bytes so far and in all, and the last error.
func (s *Status) StatusNow() (name string, done, total int64, err string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.name, s.done, s.total, s.err
}

// Failed says what is wrong besides a download: a helper that does not start; "" when it works again.
func (s *Status) Failed(why string) { s.set("", 0, 0, why) }

func (s *Status) set(name string, done, total int64, err string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.name, s.done, s.total, s.err = name, done, total, err
	s.mu.Unlock()
}

func (s *Status) add(n int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.done += n
	s.mu.Unlock()
}

// Report has the Finder tell s how its downloads go.
func (f *Finder) Report(s *Status) { f.status = s }

// counted is a reader that tells the status what has come.
type counted struct {
	r io.Reader
	s *Status
}

func (c counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.s.add(int64(n))
	return n, err
}

// Engine names the models in use: faces found by other ones are looked for again where none were found.
func (f *Finder) Engine() string { return f.models[0].File + " " + f.models[1].File }

// Available reports whether faces can be found here: python3 with an OpenCV that has YuNet and SFace
// (4.5.4 or newer), and KEPT_FACES not "off". It answers the python to run and OpenCV's version. The
// python is KEPT_FACES_PYTHON (one's own choosing, such as a venv), else fetched (the server's own, K1717),
// else python3 on the system.
func Available(ctx context.Context, fetched string) (python, version string, ok bool) {
	if config.SwitchedOff(os.Getenv("KEPT_FACES")) {
		return "", "", false
	}
	python, err := exec.LookPath(cmp.Or(os.Getenv("KEPT_FACES_PYTHON"), fetched, "python3"))
	if err != nil {
		return "", "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, python, "-c", "import cv2; cv2.FaceDetectorYN; cv2.FaceRecognizerSF; print(cv2.__version__)").Output()
	if err != nil {
		return "", "", false
	}
	return python, strings.TrimSpace(string(out)), true
}

// ErrHelper: the helper stopped, answered nonsense, or took too long. It is started again next time.
var ErrHelper = errors.New("the faces helper did not answer")

// Finder talks to one helper.
type Finder struct {
	what    string // which helper, for the log
	dir     string // the models and the script
	program []byte // the script itself, kept beside the models under file
	file    string
	models  []Model
	choice  string
	command []string
	log     *slog.Logger
	timeout time.Duration
	idle    time.Duration // ended after this long with nothing to read; 0: kept
	fetch   func(ctx context.Context, url string) (io.ReadCloser, error)

	status *Status // how a download goes, for the admin page (K1740); may be nil

	mu    sync.Mutex
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	used  time.Time   // the last photo asked about
	timer *time.Timer // ends an idle helper
}

// New makes a Finder keeping its models and script in dir, run with python, whose OpenCV is version, with
// the recognizer chosen (Light or ArcFaceName).
func New(dir, python, version, choice string, log *slog.Logger) *Finder {
	f := NewHelper("faces helper", dir, python, "faces.py", script, ModelsWith(version, choice), log)
	f.choice = choice
	return f
}

// NewHelper makes a Finder of another helper of this kind (the text in photos, ADR 0071): a script kept beside its
// models and started with their paths, which says it is ready and then answers each picture's path with a line. Asked
// with Ask.
func NewHelper(what, dir, python, file string, program []byte, models []Model, log *slog.Logger) *Finder {
	f := &Finder{what: what, dir: dir, program: program, file: file, models: models, log: log, timeout: 2 * time.Minute, idle: Idle, fetch: get}
	f.command = []string{python, filepath.Join(dir, file)}
	for _, m := range models {
		f.command = append(f.command, filepath.Join(dir, m.File))
	}
	return f
}

// newWith is New with another command and fetcher, for tests.
func newWith(dir string, command []string, fetch func(context.Context, string) (io.ReadCloser, error)) *Finder {
	return &Finder{what: "faces helper", dir: dir, program: script, file: "faces.py", models: ModelsFor("4.8"), command: command, log: slog.New(slog.NewTextHandler(io.Discard, nil)), timeout: 10 * time.Second, fetch: fetch}
}

func get(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	return res.Body, nil
}

// Prepare fetches what is missing of the models, checked against their SHA-256, and writes the script.
func (f *Finder) Prepare(ctx context.Context) error {
	if err := disks.MakeFolder(f.dir); err != nil {
		return err
	}
	sweepPrefix(f.dir, ".model-")
	for _, m := range f.models {
		path := filepath.Join(f.dir, m.File)
		if sum, err := fileSum(path); err == nil && sum == m.SHA256 {
			continue
		}
		if err := f.download(ctx, m, path); err != nil {
			f.status.set("", 0, 0, err.Error())
			return err
		}
		f.status.set("", 0, 0, "")
	}
	return os.WriteFile(filepath.Join(f.dir, f.file), f.program, 0o640)
}

func (f *Finder) download(ctx context.Context, m Model, path string) error {
	body, err := f.fetch(ctx, m.URL)
	if err != nil {
		return err
	}
	defer body.Close()
	size, sum := m.Size, m.SHA256
	if m.Member != "" {
		size, sum = m.PackSize, m.PackSHA256
	}
	f.status.set(m.File, 0, size, "")
	var in io.Reader = body
	if f.status != nil {
		in = counted{body, f.status}
	}
	tmp, err := f.fetched(in, size, sum, m.File)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if m.Member == "" {
		return os.Rename(tmp, path)
	}
	// The package is the one named; the model is taken out of it and checked as itself too.
	z, err := zip.OpenReader(tmp)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, e := range z.File {
		if e.Name != m.Member {
			continue
		}
		rc, err := e.Open()
		if err != nil {
			return err
		}
		out, err := f.fetched(rc, m.Size, m.SHA256, m.File)
		rc.Close()
		if err != nil {
			return err
		}
		defer os.Remove(out)
		return os.Rename(out, path)
	}
	return fmt.Errorf("%s: %s is not in the package", m.File, m.Member)
}

// sweepPrefix removes leftover temporary downloads from interrupted runs.
func sweepPrefix(dir, prefix string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// fetched writes r to a file in the models' folder and answers its path, when it is size bytes with this
// SHA-256; otherwise nothing is left.
func (f *Finder) fetched(r io.Reader, size int64, sum, name string) (string, error) {
	tmp, err := os.CreateTemp(f.dir, ".model-*")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, size+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && (n != size || hex.EncodeToString(h.Sum(nil)) != sum) {
		err = fmt.Errorf("%s: not the model it should be", name)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

func fileSum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type answer struct {
	Ready string `json:"ready"`
	Error string `json:"error"`
	Faces []struct {
		Box       [4]float64 `json:"box"`
		Score     float64    `json:"score"`
		Embedding []float32  `json:"embedding"`
	} `json:"faces"`
}

// start runs the helper and waits for it to say it is ready. The caller holds mu.
func (f *Finder) start(ctx context.Context) error {
	cmd := exec.Command(f.command[0], f.command[1:]...)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	f.cmd, f.in, f.out = cmd, in, bufio.NewReaderSize(out, 1<<16)
	var a answer
	if line, err := f.read(ctx, f.timeout); err != nil || json.Unmarshal(line, &a) != nil || a.Ready == "" {
		f.stop()
		if a.Error != "" {
			return fmt.Errorf("%w: %s", ErrHelper, a.Error)
		}
		return fmt.Errorf("%w: it did not start", ErrHelper)
	}
	f.log.Info(f.what+" ready", "opencv", a.Ready)
	return nil
}

// read waits for one line of the helper's, as long as the timeout. The caller holds mu.
func (f *Finder) read(ctx context.Context, timeout time.Duration) ([]byte, error) {
	type line struct {
		text []byte
		err  error
	}
	got := make(chan line, 1)
	out := f.out
	go func() {
		text, err := out.ReadBytes('\n')
		got <- line{text, err}
	}()
	select {
	case l := <-got:
		return l.text, l.err
	case <-time.After(timeout):
		return nil, ErrHelper
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// stop ends the helper; the next Find starts one again. The caller holds mu.
func (f *Finder) stop() {
	if f.cmd == nil {
		return
	}
	f.in.Close()
	if f.cmd.Process != nil {
		f.cmd.Process.Kill()
	}
	f.cmd.Wait()
	f.cmd, f.in, f.out = nil, nil, nil
}

// Ask has the helper read the picture at path and puts its answer into into.
func (f *Finder) Ask(ctx context.Context, path string, into any) error {
	return f.ask(ctx, map[string]string{"path": path}, f.timeout, into)
}

// AskOf is Ask of several pictures at once, which have as much more time.
func (f *Finder) AskOf(ctx context.Context, paths []string, into any) error {
	return f.ask(ctx, map[string][]string{"paths": paths}, time.Duration(len(paths))*f.timeout, into)
}

func (f *Finder) ask(ctx context.Context, question any, timeout time.Duration, into any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	defer f.rested()
	if f.cmd == nil {
		if err := f.start(ctx); err != nil {
			return err
		}
	}
	ask, _ := json.Marshal(question)
	if _, err := f.in.Write(append(ask, '\n')); err != nil {
		f.stop()
		return fmt.Errorf("%w: %v", ErrHelper, err)
	}
	line, err := f.read(ctx, timeout)
	if err == nil {
		err = json.Unmarshal(line, into)
	}
	if err != nil {
		f.stop() // stuck or gone: a fresh one next time
		return fmt.Errorf("%w: %v", ErrHelper, err)
	}
	return nil
}

// Find answers the faces in the picture at path.
func (f *Finder) Find(ctx context.Context, path string) ([]drive.FoundFace, error) {
	var a answer
	if err := f.Ask(ctx, path, &a); err != nil {
		return nil, err
	}
	if a.Error != "" {
		return nil, fmt.Errorf("faces: %s", a.Error)
	}
	out := make([]drive.FoundFace, 0, len(a.Faces))
	for _, x := range a.Faces {
		if len(x.Embedding) != f.size() {
			continue
		}
		out = append(out, drive.FoundFace{Box: x.Box, Score: x.Score, Embedding: x.Embedding})
	}
	return out, nil
}

// rested notes a photo asked about and sets the helper to end after idle with no other. The caller holds mu.
func (f *Finder) rested() {
	f.used = time.Now()
	if f.idle <= 0 && f.timer != nil {
		f.timer.Stop() // kept up: no end set before stays
	}
	if f.idle <= 0 || f.cmd == nil {
		return
	}
	if f.timer == nil {
		f.timer = time.AfterFunc(f.idle, f.idleEnd)
	} else {
		f.timer.Reset(f.idle)
	}
}

// idleEnd ends a helper with nothing to read for idle. One asked about meanwhile keeps it.
func (f *Finder) idleEnd() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cmd == nil || f.idle <= 0 || time.Since(f.used) < f.idle {
		return
	}
	f.stop()
	f.log.Info(f.what + " ended: nothing to read for a while; the next photo starts it again")
}

// Running is whether the helper is up now.
func (f *Finder) Running() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cmd != nil
}

// Close ends the helper.
func (f *Finder) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.timer != nil {
		f.timer.Stop()
	}
	f.stop()
}
