package mimeutil

import "testing"

func TestDetectContentType(t *testing.T) {
	cases := map[string]string{
		"index.html":        "text/html; charset=utf-8",
		"PAGE.HTM":          "text/html; charset=utf-8",
		"assets/app.js":     "application/javascript; charset=utf-8",
		"assets/mod.mjs":    "application/javascript; charset=utf-8",
		"styles/main.css":   "text/css; charset=utf-8",
		"img/logo.svg":      "image/svg+xml",
		"data/config.json":  "application/json; charset=utf-8",
		"pkg/core.wasm":     "application/wasm",
		"img/hero.png":      "image/png",
		"img/hero.webp":     "image/webp",
		"fonts/inter.woff2": "font/woff2",
		"bin/unknown.xyz":   "application/octet-stream",
		"noext":             "application/octet-stream",
	}
	for path, want := range cases {
		if got := DetectContentType(path); got != want {
			t.Errorf("DetectContentType(%q) = %q, want %q", path, got, want)
		}
	}

	if !IsHTML("text/html; charset=utf-8") || IsHTML("text/plain") {
		t.Errorf("IsHTML check failed")
	}
	if !IsTextLike("a.js") || IsTextLike("a.png") {
		t.Errorf("IsTextLike check failed")
	}
	if !IsBrowserExecutable("image/svg+xml") || IsBrowserExecutable("image/png") {
		t.Errorf("IsBrowserExecutable check failed")
	}
}
