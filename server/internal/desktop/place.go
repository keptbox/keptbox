package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Where the program came from (ADR 0083): a file on its own, an AppImage, or the system's package.

// packaged is where the packages and the AppImage hold the program, with Dolphin's plugins beside it.
const packaged = "usr/lib/keptbox-desktop/keptbox-desktop"

// AppImage answers the AppImage file this program runs from, or "". The variables alone are not believed: a program started
// from another AppImage has that one's.
func AppImage() string {
	exe, err := os.Executable()
	if err != nil || runtime.GOOS != "linux" {
		return ""
	}
	return appImage(exe, os.Getenv("APPIMAGE"), os.Getenv("APPDIR"))
}

func appImage(exe, image, dir string) string {
	if !filepath.IsAbs(image) || !filepath.IsAbs(dir) || strings.ContainsAny(image, "\r\n") || exe != filepath.Join(dir, packaged) {
		return ""
	}
	return image
}

// ForOthers takes out of the environment what the AppImage set for this program alone: the browser and the file manager
// it opens would load the AppImage's few libraries in place of the system's. Called first; this program has its own by then.
func ForOthers() {
	if AppImage() == "" {
		return
	}
	keepOpenFiles() // the AppImage is unmounted once nobody has its pipe
	if rest := librariesOutside(os.Getenv("LD_LIBRARY_PATH"), os.Getenv("APPDIR")); rest != "" {
		os.Setenv("LD_LIBRARY_PATH", rest)
	} else {
		os.Unsetenv("LD_LIBRARY_PATH")
	}
}

func librariesOutside(paths, dir string) string {
	return strings.Join(slices.DeleteFunc(strings.Split(paths, ":"), func(p string) bool {
		return p == "" || strings.HasPrefix(p, strings.TrimRight(dir, "/")+"/")
	}), ":")
}

// Program is what starts KeptBox again: the AppImage and not the place it is unpacked at, which is gone when it ends.
func Program() (string, error) {
	if image := AppImage(); image != "" {
		return image, nil
	}
	return os.Executable()
}
