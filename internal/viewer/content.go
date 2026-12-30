package viewer

import (
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/pkg/safepath"
)

// HasRawPathTraversal inspects both raw request URI / RawPath and decoded path
// to catch encoded traversal attempts (such as %2e%2e%2f, backslashes, null bytes, or drive letters)
// even before net/http.ServeMux normalizes URL paths.
func HasRawPathTraversal(r *http.Request) bool {
	candidates := []string{r.URL.Path}
	if r.URL.RawPath != "" {
		candidates = append(candidates, r.URL.RawPath)
	}
	if r.RequestURI != "" {
		rawURI := r.RequestURI
		if qIdx := strings.IndexByte(rawURI, '?'); qIdx >= 0 {
			rawURI = rawURI[:qIdx]
		}
		candidates = append(candidates, rawURI)
	}

	for _, c := range candidates {
		lower := strings.ToLower(c)
		if strings.Contains(lower, "%2e") ||
			strings.Contains(lower, "%5c") ||
			strings.Contains(lower, "%00") ||
			strings.ContainsRune(c, '\\') ||
			strings.ContainsRune(c, 0) {
			return true
		}
		if hasDotDotSegment(c) {
			return true
		}
		if unesc, err := url.PathUnescape(c); err == nil {
			if strings.ContainsRune(unesc, '\\') || strings.ContainsRune(unesc, 0) || hasDotDotSegment(unesc) {
				return true
			}
			// Check for Windows drive prefix anywhere after a leading slash (e.g. /C:/windows/...)
			trimmed := strings.TrimPrefix(unesc, "/")
			if len(trimmed) >= 2 && isASCIIAlpha(trimmed[0]) && trimmed[1] == ':' {
				return true
			}
		}
	}
	return false
}

func hasDotDotSegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// dangerousAttachmentExtensions forces Content-Disposition: attachment for executable binary types.
var dangerousAttachmentExtensions = map[string]struct{}{
	".exe": {},
	".dll": {},
	".msi": {},
	".bat": {},
	".cmd": {},
	".sh":  {},
	".swf": {},
	".jar": {},
	".apk": {},
	".dmg": {},
}

// serveRawContent streams a versioned static asset directly from CAS without modifying prototype HTML.
func (v *Viewer) serveRawContent(w http.ResponseWriter, r *http.Request, outcome *GateOutcome, rawRelPath string, subdomainMode bool) {
	secCfg := SandboxHeaderConfig{
		SubdomainMode:   subdomainMode,
		PublicOrigin:    v.cfg.PublicURL,
		AllowFrameEmbed: v.cfg.AllowFrameEmbed,
	}
	ApplyRawSecurityHeaders(w, secCfg)

	if HasRawPathTraversal(r) {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}

	if outcome.Expired {
		http.Error(w, "prototype or share link has expired", http.StatusGone)
		return
	}
	if outcome.Revoked || outcome.NotFound || outcome.Version == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if outcome.Locked || !outcome.Allowed {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	reqPath := strings.TrimPrefix(rawRelPath, "/")
	if reqPath == "" {
		reqPath = outcome.Version.EntryPath
		if reqPath == "" {
			reqPath = "index.html"
		}
	} else if strings.HasSuffix(reqPath, "/") {
		reqPath = reqPath + "index.html"
	}

	cleanRel, err := safepath.CleanRelPath(reqPath)
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	vf, err := v.store.GetVersionFile(ctx, outcome.Version.ID, cleanRel)
	if err != nil {
		if !domain.IsCode(err, domain.ErrVersionNotFound) {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		// SPA fallback is strictly limited to extensionless routes (e.g., /checkout/step-2).
		if path.Ext(cleanRel) == "" {
			entry := outcome.Version.EntryPath
			if entry == "" {
				entry = "index.html"
			}
			vf, err = v.store.GetVersionFile(ctx, outcome.Version.ID, entry)
			if err != nil {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
		} else {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
	}

	ct := mimeutil.DetectContentType(vf.RelPath)
	etag := `"` + vf.SHA256 + `"`
	cacheControl := "public, max-age=31536000, immutable"
	if outcome.Protected {
		cacheControl = "private, max-age=3600"
	}

	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("ETag", etag)
	h.Set("Cache-Control", cacheControl)

	ext := strings.ToLower(path.Ext(vf.RelPath))
	if _, dangerous := dangerousAttachmentExtensions[ext]; dangerous {
		h.Set("Content-Disposition", "attachment")
	}

	// Fast-path conditional GET without opening the blob on disk.
	if matchETag(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	rc, _, err := v.blobs.Open(ctx, vf.SHA256)
	if err != nil {
		if domain.IsCode(err, domain.ErrBlobNotFound) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	defer rc.Close()

	// Stream bytes verbatim via http.ServeContent (zero script injection into prototype HTML).
	http.ServeContent(w, r, path.Base(vf.RelPath), time.Time{}, rc)
}

func matchETag(ifNoneMatch, etag string) bool {
	if ifNoneMatch == "" {
		return false
	}
	for _, part := range strings.Split(ifNoneMatch, ",") {
		cand := strings.TrimSpace(part)
		if cand == "*" || cand == etag || strings.TrimPrefix(cand, "W/") == etag {
			return true
		}
	}
	return false
}
