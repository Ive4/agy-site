package server

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/pkg/safepath"
)

func (s *Server) registerAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.handleRoot)
	mux.HandleFunc("GET /admin", s.handleAdminRedirect)
	mux.HandleFunc("GET /admin/{path...}", s.handleAdminSPA)
}

func applyAdminSecurityHeaders(w http.ResponseWriter, allowFrameEmbed bool) {
	h := w.Header()
	csp := "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; object-src 'none'; base-uri 'self'"
	if !allowFrameEmbed {
		csp += "; frame-ancestors 'none'"
		h.Set("X-Frame-Options", "DENY")
	}
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	applyAdminSecurityHeaders(w, s.cfg.AllowFrameEmbed)
	if _, err := s.sessions.VerifyRequest(r); err == nil {
		http.Redirect(w, r, "/admin/", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/admin/login", http.StatusFound)
}

func (s *Server) handleAdminRedirect(w http.ResponseWriter, r *http.Request) {
	applyAdminSecurityHeaders(w, s.cfg.AllowFrameEmbed)
	http.Redirect(w, r, "/admin/", http.StatusFound)
}

func (s *Server) handleAdminSPA(w http.ResponseWriter, r *http.Request) {
	applyAdminSecurityHeaders(w, s.cfg.AllowFrameEmbed)

	reqPath := strings.TrimPrefix(r.PathValue("path"), "/")
	if reqPath != "" && reqPath != "index.html" && path.Ext(reqPath) != "" {
		cleanRel, err := safepath.CleanRelPath(reqPath)
		if err == nil {
			if data, readErr := fs.ReadFile(s.adminFS, cleanRel); readErr == nil {
				w.Header().Set("Content-Type", mimeutil.DetectContentType(cleanRel))
				w.Header().Set("Cache-Control", "public, max-age=3600")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
				return
			}
		}
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.adminHTML)
}

// injectAdminModeMeta injects `<meta name="devsite-mode" content="server">` inside `<head>`.
func injectAdminModeMeta(htmlBytes []byte, mode string) []byte {
	tag := []byte(`<meta name="devsite-mode" content="` + mode + `">`)
	if idx := bytes.Index(bytes.ToLower(htmlBytes), []byte("</head>")); idx >= 0 {
		out := make([]byte, 0, len(htmlBytes)+len(tag)+1)
		out = append(out, htmlBytes[:idx]...)
		out = append(out, tag...)
		out = append(out, '\n')
		out = append(out, htmlBytes[idx:]...)
		return out
	}
	return append(append([]byte{}, tag...), htmlBytes...)
}
