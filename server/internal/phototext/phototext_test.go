package phototext

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The real helper on a receipt, seen at an angle: with KEPT_FACES_PYTHON (one that has OpenCV) and KEPT_FACES_MODELS (a
// folder the models are kept in, fetched there when missing). Skipped without them: 13 MB come over the network.
func TestTheRealReader(t *testing.T) {
	python, models := os.Getenv("KEPT_FACES_PYTHON"), os.Getenv("KEPT_FACES_MODELS")
	if python == "" || models == "" {
		t.Skip("KEPT_FACES_PYTHON and KEPT_FACES_MODELS not set")
	}
	r := New(models, python, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer r.Close()
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Minute)
	defer stop()
	if err := r.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	here, _ := os.Getwd()
	receipt, nothing := filepath.Join(here, "testdata", "receipt.jpg"), filepath.Join(here, "testdata", "nothing.jpg")
	// Together, among them one with nothing to read in it and one that is no picture: each has its own answer.
	got, err := r.Read(ctx, []string{nothing, receipt, filepath.Join(here, "phototext.go"), receipt})
	if err != nil {
		t.Fatal(err)
	}
	text := got[1].Text
	for _, want := range []string{"SÜT YARIM YAĞLI 1L", "ÇİKOLATA FINDIKLI", "TOPLAM *297,65", "Bizi tercih ettiğiniz için teşekkürler", "İade süresi: 14 gün"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q was not read", want)
		}
	}
	if t.Failed() {
		t.Log(text)
	}
	if got[0] != (Read{}) || got[1].Err != nil || got[2].Err == nil || got[3] != got[1] {
		t.Errorf("%+v", got)
	}
	if got, err := r.Read(ctx, []string{receipt}); err != nil || got[0].Text != text {
		t.Errorf("after a broken one, alone: %+v %v", got, err)
	}
}

// A Python whose OpenCV is too old, as Debian 12's is, gets a sentence the administrator can act on; another failure
// says what went wrong. The OpenCV here is a stand-in that cannot do anything.
func TestAnOpenCVThatCannotReadSaysSo(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	for version, want := range map[string]string{
		"4.6.0":  "OpenCV 4.6.0 is too old to read text, it takes 4.10 or newer",
		"4.14.0": "OpenCV 4.14.0 cannot run the models: no such luck",
	} {
		dir := t.TempDir()
		for name, text := range map[string]string{
			"texts.py": string(script),
			"numpy.py": "",
			"cv2.py":   "__version__ = '" + version + "'\ndef setNumThreads(n):\n    raise Exception('\\n>\\nno such luck\\n>')\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		out, err := exec.Command(python, filepath.Join(dir, "texts.py"), "a", "b", "c").Output()
		var said struct{ Error string }
		if err == nil || json.Unmarshal(out, &said) != nil || said.Error != want {
			t.Errorf("%s: %v, %s", version, err, out)
		}
	}
}
