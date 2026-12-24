package faces

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The helper is played by this test binary itself (TestHelperProcess), as the mode in KEPT_FAKE_FACES
// says: answering, answering an error, hanging, or dying.

func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("KEPT_FAKE_FACES")
	if mode == "" {
		return
	}
	defer os.Exit(0)
	if mode == "cannot" {
		// What faces.py says when this OpenCV cannot run the models (K1715).
		fmt.Println(`{"error": "OpenCV 4.6.0 cannot run the models: (-215:Assertion failed) inputs[vecIdx][j] == inputs[i][j]"}`)
		os.Exit(1)
	}
	fmt.Println(`{"ready": "fake"}`)
	in := bytes.NewBuffer(nil)
	buf := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			in.Write(buf[:n])
		}
		for {
			line, rest, found := bytes.Cut(in.Bytes(), []byte("\n"))
			if !found {
				break
			}
			var ask struct{ Path string }
			json.Unmarshal(line, &ask)
			in = bytes.NewBuffer(append([]byte{}, rest...))
			switch {
			case mode == "hang":
				time.Sleep(time.Hour)
			case mode == "die":
				os.Exit(3)
			case strings.HasSuffix(ask.Path, "broken.jpg"):
				fmt.Println(`{"error": "the picture cannot be read"}`)
			default:
				numbers := make([]string, 128)
				for i := range numbers {
					numbers[i] = "0.5"
				}
				fmt.Printf(`{"faces": [{"box": [0.1, 0.2, 0.3, 0.4], "score": 0.97, "embedding": [%s]}, {"box": [0, 0, 1, 1], "score": 0.5, "embedding": [1, 2]}]}`+"\n", strings.Join(numbers, ","))
			}
		}
		if err != nil {
			return
		}
	}
}

func fake(t *testing.T, mode string) *Finder {
	t.Helper()
	t.Setenv("KEPT_FAKE_FACES", mode)
	f := newWith(t.TempDir(), []string{os.Args[0], "-test.run=TestHelperProcess"}, nil)
	f.timeout = 2 * time.Second
	t.Cleanup(f.Close)
	return f
}

func TestTheHelperAnswersFaces(t *testing.T) {
	f := fake(t, "ok")
	got, err := f.Find(context.Background(), "/data/p.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Box != [4]float64{0.1, 0.2, 0.3, 0.4} || got[0].Score != 0.97 || len(got[0].Embedding) != 128 {
		t.Fatalf("faces: %+v", got)
	}
	// A picture it cannot read is that picture's trouble: the helper goes on.
	if _, err := f.Find(context.Background(), "/data/broken.jpg"); err == nil || errors.Is(err, ErrHelper) {
		t.Fatalf("broken picture: %v", err)
	}
	if got, err := f.Find(context.Background(), "/data/q.jpg"); err != nil || len(got) != 1 {
		t.Fatalf("after it: %v %v", got, err)
	}
}

func TestAHelperThatHangsOrDiesIsStartedAgain(t *testing.T) {
	f := fake(t, "hang")
	f.timeout = 300 * time.Millisecond
	if _, err := f.Find(context.Background(), "/data/p.jpg"); !errors.Is(err, ErrHelper) {
		t.Fatalf("hanging: %v", err)
	}
	if f.cmd != nil {
		t.Fatal("a stuck helper is ended")
	}
	t.Setenv("KEPT_FAKE_FACES", "ok")
	f.timeout = 10 * time.Second // the short limit was for the hang; starting again may take longer on a busy machine
	if got, err := f.Find(context.Background(), "/data/p.jpg"); err != nil || len(got) != 1 {
		t.Fatalf("started again: %v %v", got, err)
	}

	d := fake(t, "die")
	if _, err := d.Find(context.Background(), "/data/p.jpg"); !errors.Is(err, ErrHelper) {
		t.Fatalf("dying: %v", err)
	}
}

// With nothing to read for a while the helper ends, giving its memory back; the next photo starts it again,
// and one photo after another keeps it (the owner, 2026-12-09).
func TestAnIdleHelperEndsAndTheNextPhotoStartsItAgain(t *testing.T) {
	f := fake(t, "ok")
	f.idle = 300 * time.Millisecond
	if _, err := f.Find(context.Background(), "/data/p.jpg"); err != nil || !f.Running() {
		t.Fatalf("started: %v", err)
	}
	for end := time.Now().Add(250 * time.Millisecond); time.Now().Before(end); time.Sleep(60 * time.Millisecond) {
		if _, err := f.Find(context.Background(), "/data/p.jpg"); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(150 * time.Millisecond) // past idle since it started, not since the last photo
	if !f.Running() {
		t.Fatal("ended while photos kept coming")
	}
	deadline := time.Now().Add(5 * time.Second)
	for f.Running() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if f.Running() {
		t.Fatal("still up with nothing to read")
	}
	if got, err := f.Find(context.Background(), "/data/q.jpg"); err != nil || len(got) != 1 || !f.Running() {
		t.Fatalf("started again: %v %v", got, err)
	}
	f.idle = 0
	f.Find(context.Background(), "/data/q.jpg")
	time.Sleep(500 * time.Millisecond)
	if !f.Running() {
		t.Fatal("idle 0 keeps it")
	}
}

func TestModelsAreFetchedOnceAndChecked(t *testing.T) {
	good, bad := []byte("a model's bytes"), []byte("something else!")
	sum := sha256.Sum256(good)
	dir := t.TempDir()
	fetched := 0
	serve := good
	f := newWith(dir, nil, func(ctx context.Context, url string) (io.ReadCloser, error) {
		fetched++
		return io.NopCloser(bytes.NewReader(serve)), nil
	})
	f.models = []Model{{File: "m.onnx", URL: "https://example.org/m.onnx", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(good))}}
	serve = bad
	if err := f.Prepare(context.Background()); err == nil {
		t.Fatal("a model that is not the one asked for is taken")
	}
	if _, err := os.Stat(filepath.Join(dir, "m.onnx")); err == nil {
		t.Fatal("a wrong model is kept")
	}
	serve = good
	if err := f.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := f.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fetched != 2 {
		t.Fatalf("fetched %d times: once wrong, once right, and then kept", fetched)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "faces.py")); err != nil || !bytes.Equal(b, script) {
		t.Fatalf("the script: %v", err)
	}
}

// YuNet's 2023 model needs OpenCV 4.8; the 2022 one runs on what Debian 12 and Ubuntu 24.04 install (4.6),
// and not on 5 (K1715, measured on both).
func TestTheDetectorFitsTheOpenCV(t *testing.T) {
	for version, want := range map[string]Model{
		"4.5.4": YuNet2022, "4.6.0": YuNet2022, "4.7.0": YuNet2022,
		"4.8.0": YuNet2023, "4.10.0": YuNet2023, "4.12.0-dev": YuNet2023, "5.1.0": YuNet2023,
		"": YuNet2022,
	} {
		got := ModelsFor(version)
		if got[0] != want || got[1] != SFace {
			t.Errorf("OpenCV %q: %s and %s", version, got[0].File, got[1].File)
		}
	}
	for _, m := range []Model{YuNet2022, YuNet2023, SFace} {
		if !strings.Contains(m.URL, "/opencv_zoo/") || strings.Contains(m.URL, "/main/") {
			t.Errorf("%s comes from %s: not a fixed commit", m.File, m.URL)
		}
	}
}

// ArcFace is the administrator's choice, beside the detector that fits the OpenCV, fetched from
// a fixed revision.
func TestArcFaceIsAChoice(t *testing.T) {
	if got := ModelsWith("4.6.0", ArcFaceName); got[0] != YuNet2022 || got[1] != ArcFace {
		t.Errorf("4.6 with ArcFace: %v", got)
	}
	if got := ModelsWith("5.1.0", Light); got[0] != YuNet2023 || got[1] != SFace {
		t.Errorf("5.1, light: %v", got)
	}
	if got := ModelsWith("5.1.0", "anything else"); got[1] != SFace {
		t.Errorf("an unknown choice is the light one: %v", got)
	}
	if !strings.HasPrefix(ArcFace.URL, "https://github.com/deepinsight/insightface/releases/download/v0.7/") || ArcFace.Member == "" {
		t.Errorf("not InsightFace's own release: %s", ArcFace.URL)
	}
}

// A model in a package: the package is checked as the one named, then the model taken out of it as
// itself; another package, or another file under the model's name, is refused and nothing kept.
func TestAModelComesOutOfItsPackage(t *testing.T) {
	pack := func(member, body string) []byte {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		for name, data := range map[string]string{"other.onnx": "something else", member: body} {
			f, _ := w.Create(name)
			f.Write([]byte(data))
		}
		w.Close()
		return buf.Bytes()
	}
	model := []byte("the recognizer's bytes")
	good := pack("w600k_r50.onnx", string(model))
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	for name, c := range map[string]struct {
		served []byte
		named  []byte // the package the model says
		ok     bool
	}{
		"the package and the model as named":  {good, good, true},
		"another package":                     {pack("w600k_r50.onnx", string(model)+"!"), good, false},
		"another model in a package as named": {pack("w600k_r50.onnx", "not it"), pack("w600k_r50.onnx", "not it"), false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			f := newWith(dir, nil, func(ctx context.Context, url string) (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(c.served)), nil
			})
			f.models = []Model{{File: "m.onnx", URL: "https://example.org/pack.zip", SHA256: sum(model), Size: int64(len(model)), Member: "w600k_r50.onnx", PackSHA256: sum(c.named), PackSize: int64(len(c.named))}}
			err := f.Prepare(context.Background())
			got, readErr := os.ReadFile(filepath.Join(dir, "m.onnx"))
			if c.ok && (err != nil || !bytes.Equal(got, model)) {
				t.Fatalf("taken out: %v %v", err, readErr)
			}
			if !c.ok && (err == nil || readErr == nil) {
				t.Fatalf("refused? %v, kept? %v", err, readErr == nil)
			}
			if left, _ := filepath.Glob(filepath.Join(dir, ".model-*")); len(left) != 0 {
				t.Fatalf("left behind: %v", left)
			}
		})
	}
}

// An OpenCV that cannot run the models says so at the start, with its reason, before any photo: none is
// taken for one without faces (K1715).
func TestAHelperThatCannotRunTheModelsSaysWhy(t *testing.T) {
	f := fake(t, "cannot")
	_, err := f.Find(context.Background(), "/data/p.jpg")
	if !errors.Is(err, ErrHelper) || !strings.Contains(err.Error(), "OpenCV 4.6.0 cannot run the models") {
		t.Fatalf("got %v", err)
	}
}

// KEPT_FACES_PYTHON names the python3 to use, such as a venv with a newer OpenCV from pip.
func TestAPythonOfOnesChoosing(t *testing.T) {
	py := filepath.Join(t.TempDir(), "python")
	if err := os.WriteFile(py, []byte("#!/bin/sh\necho 4.12.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KEPT_FACES", "")
	t.Setenv("KEPT_FACES_PYTHON", py)
	python, version, ok := Available(context.Background(), "/the/fetched/python3")
	if !ok || python != py || version != "4.12.0" || ModelsFor(version)[0] != YuNet2023 {
		t.Fatalf("%q %q %v", python, version, ok)
	}
	t.Setenv("KEPT_FACES_PYTHON", filepath.Join(t.TempDir(), "none"))
	if _, _, ok := Available(context.Background(), ""); ok {
		t.Fatal("a python that is not there")
	}
}

func TestFacesCanBeTurnedOff(t *testing.T) {
	t.Setenv("KEPT_FACES", "off")
	if _, _, ok := Available(context.Background(), ""); ok {
		t.Fatal("off, yet available")
	}
}

// With the real helper and models, where they are (KEPT_FACES_PYTHON: a python3 with OpenCV;
// KEPT_FACES_MODELS: a folder with both models and a photo of people, people.jpg). Run by hand.
func TestTheRealHelper(t *testing.T) {
	python, models := os.Getenv("KEPT_FACES_PYTHON"), os.Getenv("KEPT_FACES_MODELS")
	if python == "" || models == "" {
		t.Skip("KEPT_FACES_PYTHON and KEPT_FACES_MODELS not set")
	}
	out, err := exec.Command(python, "-c", "import cv2; print(cv2.__version__)").Output()
	if err != nil {
		t.Fatal(err)
	}
	choice := os.Getenv("KEPT_FACES_CHOICE") // "arcface" for ArcFace; it is fetched (174 MB) unless there
	f := New(models, python, strings.TrimSpace(string(out)), cmp.Or(choice, Light), nil)
	f.log = newWith("", nil, nil).log
	if err := f.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := f.Find(context.Background(), filepath.Join(models, "people.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("no face found in a photo of people")
	}
	t.Logf("%d faces of %d numbers", len(got), len(got[0].Embedding))
}

// A model on its way says so, for the admin page (K1740): which file, how much of it, and an error when it
// fails; nothing once it is in.
func TestADownloadSaysHowItGoes(t *testing.T) {
	model := bytes.Repeat([]byte("m"), 3000)
	sum := sha256.Sum256(model)
	var seen []int64
	s := &Status{}
	served := model
	f := newWith(t.TempDir(), nil, func(ctx context.Context, url string) (io.ReadCloser, error) {
		return io.NopCloser(readerFunc(func(p []byte) (int, error) {
			if name, done, total, _ := s.StatusNow(); name == "m.onnx" && total == 3000 {
				seen = append(seen, done)
			}
			if len(served) == 0 {
				return 0, io.EOF
			}
			n := copy(p[:min(len(p), 1000)], served)
			served = served[n:]
			return n, nil
		})), nil
	})
	f.Report(s)
	f.models = []Model{{File: "m.onnx", URL: "https://example.org/m.onnx", SHA256: hex.EncodeToString(sum[:]), Size: 3000}}
	if err := f.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(seen) < 3 || seen[0] != 0 || seen[2] != 2000 {
		t.Fatalf("progress seen: %v", seen)
	}
	if name, _, _, failed := s.StatusNow(); name != "" || failed != "" {
		t.Fatalf("still said: %q %q", name, failed)
	}
	// One that is not the model: the error is said.
	os.Remove(filepath.Join(f.dir, "m.onnx"))
	served = []byte("not it")
	if err := f.Prepare(context.Background()); err == nil {
		t.Fatal("took another file")
	}
	if _, _, _, failed := s.StatusNow(); !strings.Contains(failed, "not the model") {
		t.Fatalf("error said: %q", failed)
	}
}

type readerFunc func([]byte) (int, error)

func (r readerFunc) Read(p []byte) (int, error) { return r(p) }

// Interrupted downloads leave .model-* files behind; Prepare sweeps them at start without touching unrelated files.
func TestPrepareSweepsLeftoverDownloads(t *testing.T) {
	dir := t.TempDir()
	leftover := filepath.Join(dir, ".model-12345")
	keep := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(leftover, bytes.Repeat([]byte("x"), 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newWith(dir, nil, func(ctx context.Context, url string) (io.ReadCloser, error) {
		return nil, errors.New("offline")
	})
	_ = f.Prepare(context.Background())
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatalf("leftover %s was not removed: %v", leftover, err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("unrelated file was removed: %v", err)
	}
}
