package filetypes

import (
	"mime"
	"strings"
	"testing"
)

// A system without a list of types knows the same photos, films and sounds as one that has a list.
func TestEveryPhotoFilmAndSoundHasAType(t *testing.T) {
	builtin := map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".avif": true, ".mp4": true, ".webm": true, ".mp3": true, ".wav": true, ".ogg": true} // Go's own
	for kind, list := range map[string][]string{Media: media, Audio: audio} {
		for _, ext := range list {
			own := types[ext]
			if own == "" && !builtin[ext] {
				t.Errorf("%s has none", ext)
			}
			for _, said := range []string{own, TypeOf("a" + strings.ToUpper(ext))} {
				if said != "" && strings.HasPrefix(said, "audio/") != (kind == Audio) || strings.HasPrefix(said, "application/") {
					t.Errorf("%s is %s", ext, said)
				}
			}
		}
	}
	if err := mime.AddExtensionType(".heic", "image/of-the-system"); err != nil {
		t.Fatal(err)
	}
	if got := TypeOf("a.heic"); got != "image/of-the-system" {
		t.Errorf("the system's word does not count: %s", got)
	}
	if got := TypeOf("heic") + TypeOf("a.nobodys-ending") + TypeOf(""); got != "" {
		t.Errorf("%q for none", got)
	}
}
