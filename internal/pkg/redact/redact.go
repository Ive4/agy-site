package redact

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
)

const RedactedValue = "[REDACTED]"

var (
	reDSKToken     = regexp.MustCompile(`dsk_[A-Za-z0-9_-]{6,}`)
	reDSAToken     = regexp.MustCompile(`dsa_[A-Za-z0-9._-]{10,}`)
	reBearer       = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{6,}`)
	reSessionCook  = regexp.MustCompile(`(?i)(devsite_session|devsite_access_[A-Za-z0-9_-]+)=[^;\s,"']+`)
	reJSONSecret   = regexp.MustCompile(`(?i)("(?:password|password_hash|plain_token|access_token|api_token|token|secret|authorization|cookie|set-cookie)"\s*:\s*)"[^"]*"`)
	reKVSecret     = regexp.MustCompile(`(?i)\b(password|plain_token|access_token|token|secret)=([^\s&;,]+)`)
)

var sensitiveKeys = map[string]struct{}{
	"password":                {},
	"password_hash":           {},
	"plain_token":             {},
	"access_token":            {},
	"api_token":               {},
	"token":                   {},
	"secret":                  {},
	"authorization":           {},
	"cookie":                  {},
	"set-cookie":              {},
	"x-devsite-access-token":  {},
	"api_key":                 {},
	"apikey":                  {},
	"session_secret":          {},
	"devsite_token":           {},
	"devsite_admin_password":  {},
}

// String replaces sensitive DevSite tokens, Bearer credentials, cookies, and passwords in s.
func String(s string) string {
	if s == "" {
		return s
	}
	out := reDSKToken.ReplaceAllString(s, "dsk_"+RedactedValue)
	out = reDSAToken.ReplaceAllString(out, "dsa_"+RedactedValue)
	out = reBearer.ReplaceAllString(out, "Bearer "+RedactedValue)
	out = reSessionCook.ReplaceAllString(out, "$1="+RedactedValue)
	out = reJSONSecret.ReplaceAllString(out, `$1"`+RedactedValue+`"`)
	out = reKVSecret.ReplaceAllString(out, "$1="+RedactedValue)
	return out
}

// IsSensitiveKey reports whether an attribute or header key holds sensitive secret material.
func IsSensitiveKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if _, ok := sensitiveKeys[k]; ok {
		return true
	}
	return strings.Contains(k, "password") || strings.Contains(k, "secret")
}

// Headers returns a shallow-cloned copy of http.Header with sensitive headers redacted.
func Headers(h http.Header) http.Header {
	if h == nil {
		return nil
	}
	out := make(http.Header, len(h))
	for k, vals := range h {
		if IsSensitiveKey(k) {
			out[k] = []string{RedactedValue}
			continue
		}
		cp := make([]string, len(vals))
		for i, v := range vals {
			cp[i] = String(v)
		}
		out[k] = cp
	}
	return out
}

// Handler wraps a slog.Handler to automatically redact sensitive keys and secret patterns in messages and attributes.
type Handler struct {
	next slog.Handler
}

// NewHandler wraps next with automatic secret redaction.
func NewHandler(next slog.Handler) slog.Handler {
	if next == nil {
		return nil
	}
	return &Handler{next: next}
}

func (h *Handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	redacted := slog.NewRecord(r.Time, r.Level, String(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		redacted.AddAttrs(redactAttr(a))
		return true
	})
	return h.next.Handle(ctx, redacted)
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cleaned := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		cleaned[i] = redactAttr(a)
	}
	return &Handler{next: h.next.WithAttrs(cleaned)}
}

func (h *Handler) WithGroup(name string) slog.Handler {
	return &Handler{next: h.next.WithGroup(name)}
}

func redactAttr(a slog.Attr) slog.Attr {
	if IsSensitiveKey(a.Key) {
		return slog.String(a.Key, RedactedValue)
	}
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, String(v.String()))
	case slog.KindGroup:
		groupAttrs := v.Group()
		cleaned := make([]slog.Attr, len(groupAttrs))
		for i, ga := range groupAttrs {
			cleaned[i] = redactAttr(ga)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(cleaned...)}
	case slog.KindAny:
		if err, ok := v.Any().(error); ok && err != nil {
			return slog.String(a.Key, String(err.Error()))
		}
	}
	return a
}
