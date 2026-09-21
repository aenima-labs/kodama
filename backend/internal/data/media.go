package data

import (
	"mime"
	"path/filepath"
	"strings"
)

// NormalizeMediaMIME returns a cleaned image/* or video/* type, or ok=false
// when the file is not a picture or video. Empty / octet-stream Content-Type
// falls back to the filename extension.
func NormalizeMediaMIME(headerType, filename string) (string, bool) {
	mt := strings.ToLower(strings.TrimSpace(headerType))
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = strings.TrimSpace(mt[:i])
	}
	if mt == "" || mt == "application/octet-stream" {
		ext := strings.ToLower(filepath.Ext(filename))
		if inferred := mime.TypeByExtension(ext); inferred != "" {
			mt = strings.ToLower(inferred)
		} else {
			switch ext {
			case ".jpg", ".jpeg":
				mt = "image/jpeg"
			case ".png":
				mt = "image/png"
			case ".gif":
				mt = "image/gif"
			case ".webp":
				mt = "image/webp"
			case ".heic", ".heif":
				mt = "image/heic"
			case ".mp4", ".m4v":
				mt = "video/mp4"
			case ".mov":
				mt = "video/quicktime"
			case ".webm":
				mt = "video/webm"
			}
		}
	}
	if strings.HasPrefix(mt, "image/") || strings.HasPrefix(mt, "video/") {
		return mt, true
	}
	return mt, false
}

// IsImageMIME reports whether mt is an image type.
func IsImageMIME(mt string) bool {
	return strings.HasPrefix(strings.ToLower(mt), "image/")
}

// IsVideoMIME reports whether mt is a video type.
func IsVideoMIME(mt string) bool {
	return strings.HasPrefix(strings.ToLower(mt), "video/")
}
