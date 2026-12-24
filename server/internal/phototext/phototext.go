// Package phototext reads the text in photos (ADR 0071) with a helper of the kind the faces have (ADR 0039): a small
// Python program with OpenCV, started when there is something to read and ended when there is not. The models are
// PaddleOCR's PP-OCRv5, fetched once and checked. Nothing leaves the server.
package phototext

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"

	"github.com/keptbox/keptbox/server/internal/faces"
)

//go:embed texts.py
var script []byte

const from = "https://huggingface.co/PaddlePaddle/"

// Models are PaddlePaddle's own (Apache 2.0), each at a fixed revision: one finds the lines, one reads those written
// with Latin letters (Turkish, English, German, French, Spanish, Portuguese and forty more), and its settings, which
// hold the letters its answers stand for. 13 MB in all.
var Models = []faces.Model{
	{File: "ppocrv5_mobile_det.onnx", URL: from + "PP-OCRv5_mobile_det_onnx/resolve/e6f4fa85f00e168c862bc462aebca69eef9b3d3d/inference.onnx", SHA256: "a431985659dc921974177a95adcfbb90fd9e51989a5e04d70d0b75f597b6e61d", Size: 4826518},
	{File: "ppocrv5_latin_rec.onnx", URL: from + "latin_PP-OCRv5_mobile_rec_onnx/resolve/89d3a50e2c27e2e7cceeab0e944c25c807d5db4f/inference.onnx", SHA256: "7888113072263cb471b93f66dd5e2ad70548dc526fa1ace760d0d973dd121498", Size: 8042023},
	{File: "ppocrv5_latin_rec.yml", URL: from + "latin_PP-OCRv5_mobile_rec_onnx/resolve/89d3a50e2c27e2e7cceeab0e944c25c807d5db4f/inference.yml", SHA256: "0bbe984570f597af3638e50bdf2e8276f3ab26a61966096538b3b0d1849f5c84", Size: 6817},
}

// Reader reads pictures one at a time.
type Reader struct{ helper *faces.Finder }

// New makes a Reader keeping its models and script in dir, run with python.
func New(dir, python string, log *slog.Logger) *Reader {
	return &Reader{faces.NewHelper("photo text helper", dir, python, "texts.py", script, Models, log)}
}

// Report has the Reader tell s how its downloads go.
func (r *Reader) Report(s *faces.Status) { r.helper.Report(s) }

// Prepare fetches what is missing of the models and writes the script.
func (r *Reader) Prepare(ctx context.Context) error { return r.helper.Prepare(ctx) }

// Close ends the helper.
func (r *Reader) Close() { r.helper.Close() }

// Read answers the text in the picture at path, a line of the picture a line; "" when there is none. The error is
// faces.ErrHelper when the helper stopped, and another one when this picture cannot be read.
func (r *Reader) Read(ctx context.Context, path string) (string, error) {
	var a struct{ Text, Error string }
	if err := r.helper.Ask(ctx, path, &a); err != nil {
		return "", err
	}
	if a.Error != "" {
		return "", fmt.Errorf("photo text: %s", a.Error)
	}
	return a.Text, nil
}
