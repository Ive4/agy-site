package mimeutil

import (
	"path"
	"strings"
)

var extensionMIME = map[string]string{
	".html":        "text/html; charset=utf-8",
	".htm":         "text/html; charset=utf-8",
	".js":          "application/javascript; charset=utf-8",
	".mjs":         "application/javascript; charset=utf-8",
	".cjs":         "application/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".svg":         "image/svg+xml",
	".json":        "application/json; charset=utf-8",
	".map":         "application/json; charset=utf-8",
	".webmanifest": "application/manifest+json; charset=utf-8",
	".wasm":        "application/wasm",
	".png":         "image/png",
	".jpg":         "image/jpeg",
	".jpeg":        "image/jpeg",
	".gif":         "image/gif",
	".webp":        "image/webp",
	".avif":        "image/avif",
	".ico":         "image/x-icon",
	".bmp":         "image/bmp",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
	".ttf":         "font/ttf",
	".otf":         "font/otf",
	".eot":         "application/vnd.ms-fontobject",
	".xml":         "application/xml; charset=utf-8",
	".txt":         "text/plain; charset=utf-8",
	".md":          "text/markdown; charset=utf-8",
	".csv":         "text/csv; charset=utf-8",
	".pdf":         "application/pdf",
	".mp4":         "video/mp4",
	".webm":        "video/webm",
	".mp3":         "audio/mpeg",
	".ogg":         "audio/ogg",
	".wav":         "audio/wav",
}

// DetectContentType returns a deterministic, security-safe Content-Type based on file extension.
// Untrusted client-declared MIME types are intentionally ignored.
func DetectContentType(filePath string) string {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(filePath, "\\", "/")))
	if ct, ok := extensionMIME[ext]; ok {
		return ct
	}
	return "application/octet-stream"
}

// IsHTML reports whether the Content-Type represents an HTML document.
func IsHTML(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	return strings.HasPrefix(ct, "text/html")
}

// IsTextLike reports whether a file extension is plain text / source code suitable for preflight text scanning.
func IsTextLike(filePath string) bool {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(filePath, "\\", "/")))
	switch ext {
	case ".html", ".htm", ".js", ".mjs", ".cjs", ".css", ".json", ".svg", ".xml", ".txt", ".md", ".csv", ".webmanifest":
		return true
	default:
		return false
	}
}

// IsBrowserExecutable reports whether a MIME type can execute active scripts if rendered inline
// on a trusted origin (e.g. HTML, SVG, XML, JavaScript).
func IsBrowserExecutable(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	return strings.HasPrefix(ct, "text/html") ||
		strings.HasPrefix(ct, "image/svg+xml") ||
		strings.HasPrefix(ct, "application/xml") ||
		strings.HasPrefix(ct, "text/xml") ||
		strings.HasPrefix(ct, "application/javascript") ||
		strings.HasPrefix(ct, "text/javascript")
}
