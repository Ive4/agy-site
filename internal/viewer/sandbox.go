package viewer

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/devsite/devsite/internal/domain"
)

const (
	// IsolationModeSingle uses /raw/{slug}/v/{ver}/... inside an opaque sandboxed iframe.
	IsolationModeSingle = "single"
	// IsolationModeSubdomain serves prototypes from <slug>--v<ver>.<preview-domain>.
	IsolationModeSubdomain = "subdomain"

	// SandboxAttrSingle strictly omits allow-same-origin and allow-top-navigation
	// so prototype scripts execute in an opaque origin (null) and cannot read Admin cookies or DOM.
	SandboxAttrSingle = "allow-scripts allow-forms allow-downloads"

	// SandboxAttrSubdomain is only used when the prototype is hosted on a separate preview origin.
	SandboxAttrSubdomain = "allow-scripts allow-forms allow-downloads allow-same-origin allow-popups"
)

// SandboxHeaderConfig controls security response headers for served prototype assets.
type SandboxHeaderConfig struct {
	SubdomainMode   bool
	PublicOrigin    string
	AllowFrameEmbed bool
}

// ApplyRawSecurityHeaders sets mandatory security isolation headers on every prototype asset response.
func ApplyRawSecurityHeaders(w http.ResponseWriter, cfg SandboxHeaderConfig) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")

	csp := "default-src 'self' 'unsafe-inline' 'unsafe-eval' data: blob:; object-src 'none'; base-uri 'self'"
	corp := "same-origin"
	if cfg.SubdomainMode {
		corp = "cross-origin"
	}
	if !cfg.AllowFrameEmbed {
		frameAncestors := "'self'"
		if cfg.SubdomainMode {
			if origin := ExtractOrigin(cfg.PublicOrigin); origin != "" {
				frameAncestors = origin
			}
		}
		csp += "; frame-ancestors " + frameAncestors
	} else {
		corp = "cross-origin"
	}

	h.Set("Content-Security-Policy", csp)
	h.Set("Cross-Origin-Resource-Policy", corp)
}

// ApplyShellSecurityHeaders sets anti-clickjacking and MIME-sniffing protection headers on Viewer Shell HTML.
// When allowFrameEmbed is true (local IDE side-pane preview mode), frame-blocking headers are omitted.
func ApplyShellSecurityHeaders(w http.ResponseWriter, allowFrameEmbed ...bool) {
	allow := len(allowFrameEmbed) > 0 && allowFrameEmbed[0]
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	if !allow {
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
	}
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Cache-Control", "no-store")
}

// ExtractOrigin extracts scheme://host[:port] from a URL string.
func ExtractOrigin(rawURL string) string {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

// ParsePreviewHost checks whether host matches `<slug>--v<ver>.<previewDomain>`.
func ParsePreviewHost(host, previewDomain string) (slug string, versionNum int, ok bool) {
	pd := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(previewDomain), "*."))
	if pd == "" {
		return "", 0, false
	}
	h := strings.ToLower(strings.TrimSpace(host))
	// Strip optional :port (handles IPv4/hostnames; IPv6 never matches a preview domain suffix).
	if idx := strings.LastIndexByte(h, ':'); idx > 0 && !strings.Contains(h, "]") {
		h = h[:idx]
	}

	suffix := "." + pd
	if !strings.HasSuffix(h, suffix) {
		return "", 0, false
	}
	label := strings.TrimSuffix(h, suffix)
	if label == "" || strings.ContainsRune(label, '.') {
		return "", 0, false
	}

	sepIdx := strings.LastIndex(label, "--v")
	if sepIdx <= 0 || sepIdx+3 >= len(label) {
		return "", 0, false
	}
	candSlug := label[:sepIdx]
	verStr := label[sepIdx+3:]
	if err := domain.ValidateSlug(candSlug); err != nil {
		return "", 0, false
	}
	ver, err := strconv.Atoi(verStr)
	if err != nil || ver <= 0 {
		return "", 0, false
	}
	return candSlug, ver, true
}

// SandboxAttrForMode returns the iframe sandbox attribute value for the active isolation mode.
func SandboxAttrForMode(previewDomain string) string {
	if strings.TrimSpace(previewDomain) != "" {
		return SandboxAttrSubdomain
	}
	return SandboxAttrSingle
}

// IsolationModeName returns "subdomain" when previewDomain is configured, otherwise "single".
func IsolationModeName(previewDomain string) string {
	if strings.TrimSpace(previewDomain) != "" {
		return IsolationModeSubdomain
	}
	return IsolationModeSingle
}

// LatestURL builds the canonical latest preview URL (`<publicURL>/s/<slug>/`).
func LatestURL(publicURL, slug string) string {
	base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	return fmt.Sprintf("%s/s/%s/", base, url.PathEscape(slug))
}

// VersionURL builds the canonical pinned-version preview URL (`<publicURL>/s/<slug>/v/<ver>/`).
func VersionURL(publicURL, slug string, versionNum int) string {
	base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	return fmt.Sprintf("%s/s/%s/v/%d/", base, url.PathEscape(slug), versionNum)
}

// ShareURL builds the canonical share link URL (`<publicURL>/l/<token>`).
func ShareURL(publicURL, token string) string {
	base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	return fmt.Sprintf("%s/l/%s", base, url.PathEscape(token))
}

// SandboxURL builds the absolute sandbox content URL for a version's entry path.
func SandboxURL(publicURL, previewDomain, slug string, versionNum int, entryPath string) string {
	entry := strings.TrimPrefix(strings.TrimSpace(entryPath), "/")
	if entry == "" {
		entry = "index.html"
	}
	pd := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(previewDomain), "*."))
	if pd != "" {
		scheme := "https"
		if u, err := url.Parse(strings.TrimSpace(publicURL)); err == nil && u.Scheme != "" {
			scheme = strings.ToLower(u.Scheme)
		}
		return fmt.Sprintf("%s://%s--v%d.%s/%s", scheme, slug, versionNum, pd, escapeRelPath(entry))
	}
	base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	return fmt.Sprintf("%s/raw/%s/v/%d/%s", base, url.PathEscape(slug), versionNum, escapeRelPath(entry))
}

// IframeSrc builds the iframe src URL embedded inside the Viewer Shell.
// In single-domain mode it returns a root-relative /raw/... path so it works across proxies/hosts.
func IframeSrc(publicURL, previewDomain, slug string, versionNum int, entryPath, shareToken, accessToken string) string {
	entry := strings.TrimPrefix(strings.TrimSpace(entryPath), "/")
	if entry == "" {
		entry = "index.html"
	}
	pd := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(previewDomain), "*."))
	var base string
	if pd != "" {
		base = SandboxURL(publicURL, pd, slug, versionNum, entry)
	} else {
		base = fmt.Sprintf("/raw/%s/v/%d/%s", url.PathEscape(slug), versionNum, escapeRelPath(entry))
	}

	q := url.Values{}
	if shareToken != "" {
		q.Set("share_token", shareToken)
	}
	// In subdomain mode, host-only cookies on the main origin are not forwarded to the preview subdomain,
	// so pass the scoped HMAC access token if present.
	if pd != "" && accessToken != "" {
		q.Set("_ds_access", accessToken)
	}
	if encoded := q.Encode(); encoded != "" {
		return base + "?" + encoded
	}
	return base
}

func escapeRelPath(rel string) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
