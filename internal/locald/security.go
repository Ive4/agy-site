package locald

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
)

// SecurityOptions configures locald defense-in-depth against DNS Rebinding and CSRF.
type SecurityOptions struct {
	AllowLAN bool
}

// SecurityMiddleware enforces strict loopback Host and Origin checks to defeat DNS Rebinding and CSRF:
//   - Host header MUST be 127.0.0.1, localhost, or [::1] (with or without port). Any other Host gets 403 Forbidden.
//   - All unsafe HTTP methods (POST, PUT, PATCH, DELETE) and /api/v1/local/* requests with an Origin header
//     MUST have a loopback Origin. Non-loopback or "null" Origins get 403 Forbidden.
//   - When AllowLAN is true, read-only GET/HEAD requests to /preview/* are permitted from LAN hosts,
//     while all /api/v1/local/* endpoints and unsafe methods remain strictly restricted to loopback.
func SecurityMiddleware(opts SecurityOptions, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isPreviewReadOnly := opts.AllowLAN &&
			(r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			strings.HasPrefix(r.URL.Path, "/preview/")

		if !isPreviewReadOnly {
			if !IsLoopbackHost(r.Host) {
				writeLocalError(w, domain.NewError(domain.ErrForbidden, "forbidden Host header: only loopback hosts (127.0.0.1, localhost, [::1]) are allowed"))
				return
			}
			// When AllowLAN is enabled, also ensure remote client IP on control endpoints is loopback.
			if opts.AllowLAN && r.RemoteAddr != "" && !isLoopbackRemoteAddr(r.RemoteAddr) {
				writeLocalError(w, domain.NewError(domain.ErrForbidden, "local control API is restricted to loopback clients"))
				return
			}
		}

		origin := strings.TrimSpace(r.Header.Get("Origin"))
		unsafeMethod := isUnsafeMethod(r.Method)
		isLocalAPI := strings.HasPrefix(r.URL.Path, "/api/v1/local/")

		if origin != "" && (unsafeMethod || isLocalAPI) {
			if !IsLoopbackOrigin(origin) {
				writeLocalError(w, domain.NewError(domain.ErrForbidden, "forbidden Origin header: cross-origin requests to locald are blocked"))
				return
			}
		}

		// Defense-in-depth: also reject Sec-Fetch-Site: cross-site on unsafe methods when Origin is omitted.
		if unsafeMethod {
			if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs == "cross-site" {
				writeLocalError(w, domain.NewError(domain.ErrForbidden, "cross-site mutation blocked by security policy"))
				return
			}
		}

		// Never emit wildcard CORS headers.
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// IsLoopbackHost validates that rawHost is strictly 127.0.0.1, localhost, or [::1] (with or without valid numeric port).
func IsLoopbackHost(rawHost string) bool {
	h := strings.TrimSpace(rawHost)
	if h == "" {
		return false
	}

	var hostOnly string
	if strings.HasPrefix(h, "[") {
		if strings.HasSuffix(h, "]") {
			hostOnly = h[1 : len(h)-1]
		} else {
			host, port, err := net.SplitHostPort(h)
			if err != nil || !isValidPort(port) {
				return false
			}
			hostOnly = host
		}
	} else if strings.Contains(h, ":") {
		host, port, err := net.SplitHostPort(h)
		if err != nil || !isValidPort(port) {
			return false
		}
		hostOnly = host
	} else {
		hostOnly = h
	}

	lower := strings.ToLower(hostOnly)
	return lower == "127.0.0.1" || lower == "localhost" || lower == "::1"
}

// IsLoopbackOrigin validates that rawOrigin is an http/https origin pointing strictly to 127.0.0.1, localhost, or [::1].
func IsLoopbackOrigin(rawOrigin string) bool {
	o := strings.TrimSpace(rawOrigin)
	if o == "" || strings.EqualFold(o, "null") {
		return false
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return IsLoopbackHost(u.Host)
}

func isValidPort(p string) bool {
	if p == "" {
		return false
	}
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535
}

func isUnsafeMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func writeLocalError(w http.ResponseWriter, err error) {
	appErr := domain.AsAppError(err)
	status := appErr.HTTPStatus
	if status == 0 {
		status = domain.HTTPStatusForCode(appErr.Code)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"request_id": idgen.NewID("req"),
		"error":      appErr,
	})
}

func writeLocalJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
