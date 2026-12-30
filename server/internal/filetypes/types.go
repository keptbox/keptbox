package filetypes

import (
	"mime"
	"path"
	"strings"
)

// types are the photos, films and sounds that a small system without a list of types (/etc/mime.types, shared-mime-info) does not know: an
// iPhone's photos were not looked through for faces and text there, and some cameras' raw ones were in no photo list. The container has a list.
var types = map[string]string{
	".heic": "image/heif", ".heif": "image/heif", ".avif": "image/avif", ".jxl": "image/jxl", ".tif": "image/tiff",
	".tiff": "image/tiff", ".bmp": "image/bmp", ".dng": "image/x-adobe-dng", ".cr2": "image/x-canon-cr2", ".cr3": "image/x-canon-cr3",
	".crw": "image/x-canon-crw", ".nef": "image/x-nikon-nef", ".nrw": "image/x-nikon-nrw", ".arw": "image/x-sony-arw", ".srf": "image/x-sony-srf",
	".sr2": "image/x-sony-sr2", ".raf": "image/x-fuji-raf", ".orf": "image/x-olympus-orf", ".rw2": "image/x-panasonic-rw2", ".pef": "image/x-pentax-pef",
	".srw": "image/x-samsung-srw", ".rwl": "image/x-panasonic-rw2", ".x3f": "image/x-sigma-x3f", ".jpe": "image/jpeg", ".jfif": "image/jpeg",
	".m4v": "video/mp4", ".mov": "video/quicktime", ".3gp": "video/3gpp", ".3g2": "video/3gpp2", ".mkv": "video/matroska",
	".avi": "video/vnd.avi", ".mpg": "video/mpeg", ".mpeg": "video/mpeg", ".mts": "video/mp2t", ".m2ts": "video/mp2t",
	".wmv": "video/x-ms-wmv", ".flv": "video/x-flv", ".ogv": "video/ogg",
	".m4a": "audio/mp4", ".m4b": "audio/x-m4b", ".aac": "audio/aac", ".flac": "audio/flac", ".oga": "audio/ogg",
	".opus": "audio/ogg", ".wma": "audio/x-ms-wma", ".aif": "audio/x-aiff", ".aiff": "audio/x-aiff", ".mid": "audio/midi",
	".midi": "audio/midi", ".amr": "audio/AMR",
}

// TypeOf is a file's type by its name, or nothing: as the system says, and for a photo, a film or a sound also when that says nothing.
func TypeOf(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return types[ext]
}
