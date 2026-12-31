package domain

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxPathDepth       = 32
	MinAuthorNameRunes = 1
	MaxAuthorNameRunes = 40
	MinCommentRunes    = 1
	MaxCommentRunes    = 2000
)

var (
	slugRegexp   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)
	sha256Regexp = regexp.MustCompile(`^[0-9a-f]{64}$`)
	ttlDayRegexp = regexp.MustCompile(`^([1-9][0-9]*)d$`)
)

var reservedSlugs = map[string]struct{}{
	"admin": {},
	"api":   {},
	"raw":   {},
	"s":     {},
	"l":     {},
}

// ValidateSlug checks slug syntax (^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$) and reserved keywords.
func ValidateSlug(slug string) error {
	if !slugRegexp.MatchString(slug) {
		return NewError(ErrInvalidSlug, "slug must be 3-64 lowercase alphanumeric or hyphen characters, starting and ending with alphanumeric")
	}
	if _, reserved := reservedSlugs[slug]; reserved {
		return NewError(ErrInvalidSlug, fmt.Sprintf("slug %q is reserved", slug))
	}
	return nil
}

// ValidateRelPath validates a canonical POSIX relative path for version files and entries.
func ValidateRelPath(relPath string) error {
	if relPath == "" {
		return NewError(ErrInvalidPath, "relative path cannot be empty")
	}
	if !utf8.ValidString(relPath) {
		return NewError(ErrInvalidPath, "relative path must be valid UTF-8")
	}
	if strings.HasPrefix(relPath, "/") || strings.HasSuffix(relPath, "/") {
		return NewError(ErrInvalidPath, "relative path must not start or end with '/'")
	}
	if strings.ContainsRune(relPath, '\\') {
		return NewError(ErrInvalidPath, "relative path must not contain backslashes")
	}
	// Reject Windows drive prefix like "C:" or "c:/..."
	if len(relPath) >= 2 && ((relPath[0] >= 'a' && relPath[0] <= 'z') || (relPath[0] >= 'A' && relPath[0] <= 'Z')) && relPath[1] == ':' {
		return NewError(ErrInvalidPath, "relative path must not contain a drive letter")
	}
	for i := 0; i < len(relPath); i++ {
		c := relPath[i]
		if c < 0x20 || c == 0x7f {
			return NewError(ErrInvalidPath, "relative path must not contain control characters")
		}
	}
	segments := strings.Split(relPath, "/")
	if len(segments) > MaxPathDepth {
		return NewError(ErrInvalidPath, fmt.Sprintf("relative path exceeds max directory depth (%d)", MaxPathDepth))
	}
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return NewError(ErrInvalidPath, "relative path contains illegal segment")
		}
	}
	return nil
}

// ValidateSHA256 verifies a 64-character lowercase hex SHA-256 digest.
func ValidateSHA256(hash string) error {
	if !sha256Regexp.MatchString(hash) {
		return NewError(ErrInvalidRequest, "sha256 must be a 64-character lowercase hex string")
	}
	return nil
}

// ParseTTL parses TTL expressions ("never", "", "7d", "24h", "1h", Go durations, or RFC3339 timestamps)
// relative to now (UTC). Returns nil for "never" or empty string.
func ParseTTL(ttl string, now time.Time) (*time.Time, error) {
	s := strings.TrimSpace(ttl)
	if s == "" || strings.EqualFold(s, "never") {
		return nil, nil
	}
	nowUTC := now.UTC()

	// Check day suffix e.g. "7d", "30d", "90d"
	if m := ttlDayRegexp.FindStringSubmatch(strings.ToLower(s)); len(m) == 2 {
		days, err := strconv.Atoi(m[1])
		if err != nil || days <= 0 || days > 36500 {
			return nil, NewError(ErrInvalidRequest, "invalid TTL day duration")
		}
		exp := nowUTC.Add(time.Duration(days) * 24 * time.Hour)
		return &exp, nil
	}

	// Check standard Go duration (e.g. "24h", "1h", "30m", "1h30m")
	if dur, err := time.ParseDuration(strings.ToLower(s)); err == nil {
		if dur <= 0 {
			return nil, NewError(ErrInvalidRequest, "TTL duration must be positive")
		}
		exp := nowUTC.Add(dur)
		return &exp, nil
	}

	// Check RFC3339 timestamp
	if ts, err := time.Parse(time.RFC3339, s); err == nil {
		utc := ts.UTC()
		return &utc, nil
	}

	return nil, NewError(ErrInvalidRequest, fmt.Sprintf("invalid TTL format %q (expected e.g. '7d', '24h', '1h', 'never', or RFC3339)", ttl))
}

// ValidateAccessMode checks whether mode is one of public, password, token.
func ValidateAccessMode(mode AccessMode) error {
	switch mode {
	case AccessPublic, AccessPassword, AccessToken:
		return nil
	default:
		return NewError(ErrInvalidRequest, fmt.Sprintf("invalid access_mode %q", mode))
	}
}

// ValidateSourceType checks whether sourceType is one of the canonical values.
func ValidateSourceType(st SourceType) error {
	switch st {
	case SourceSingleHTML, SourceStaticDir, SourceAxure, SourceSPAStatic, SourceZipArchive:
		return nil
	default:
		return NewError(ErrInvalidRequest, fmt.Sprintf("invalid source_type %q", st))
	}
}

// ValidateTokenScope checks a single token scope.
func ValidateTokenScope(s TokenScope) error {
	switch s {
	case ScopeRead, ScopePublish, ScopeComment, ScopeAdmin:
		return nil
	default:
		return NewError(ErrInvalidRequest, fmt.Sprintf("invalid token scope %q", s))
	}
}

// ValidateTokenScopes ensures scopes is non-empty and all values are valid.
func ValidateTokenScopes(scopes []TokenScope) error {
	if len(scopes) == 0 {
		return NewError(ErrInvalidRequest, "at least one token scope is required")
	}
	for _, s := range scopes {
		if err := ValidateTokenScope(s); err != nil {
			return err
		}
	}
	return nil
}

// ParseScopes parses a comma-separated scope string from SQLite into deduplicated TokenScope values.
func ParseScopes(csv string) ([]TokenScope, error) {
	if strings.TrimSpace(csv) == "" {
		return nil, NewError(ErrInvalidRequest, "scopes cannot be empty")
	}
	parts := strings.Split(csv, ",")
	seen := make(map[TokenScope]struct{}, len(parts))
	out := make([]TokenScope, 0, len(parts))
	for _, p := range parts {
		sc := TokenScope(strings.TrimSpace(p))
		if sc == "" {
			continue
		}
		if err := ValidateTokenScope(sc); err != nil {
			return nil, err
		}
		if _, ok := seen[sc]; !ok {
			seen[sc] = struct{}{}
			out = append(out, sc)
		}
	}
	if len(out) == 0 {
		return nil, NewError(ErrInvalidRequest, "scopes cannot be empty")
	}
	return out, nil
}

// FormatScopes joins validated scopes into a canonical comma-separated string.
func FormatScopes(scopes []TokenScope) string {
	parts := make([]string, 0, len(scopes))
	seen := make(map[TokenScope]struct{}, len(scopes))
	for _, s := range scopes {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			parts = append(parts, string(s))
		}
	}
	return strings.Join(parts, ",")
}

// ValidateCommentAnchor validates optional normalized anchor coordinates in [0.0, 1.0].
func ValidateCommentAnchor(anchorX, anchorY *float64) error {
	if anchorX != nil {
		if math.IsNaN(*anchorX) || math.IsInf(*anchorX, 0) || *anchorX < 0.0 || *anchorX > 1.0 {
			return NewError(ErrInvalidRequest, "anchor_x must be within [0.0, 1.0]")
		}
	}
	if anchorY != nil {
		if math.IsNaN(*anchorY) || math.IsInf(*anchorY, 0) || *anchorY < 0.0 || *anchorY > 1.0 {
			return NewError(ErrInvalidRequest, "anchor_y must be within [0.0, 1.0]")
		}
	}
	return nil
}

// ValidateComment validates comment author_name, body, and optional normalized anchor coordinates.
func ValidateComment(authorName, body string, anchorX, anchorY *float64) error {
	author := strings.TrimSpace(authorName)
	authorLen := utf8.RuneCountInString(author)
	if authorLen < MinAuthorNameRunes || authorLen > MaxAuthorNameRunes {
		return NewError(ErrInvalidRequest, fmt.Sprintf("author_name must be %d-%d characters", MinAuthorNameRunes, MaxAuthorNameRunes))
	}
	trimmedBody := strings.TrimSpace(body)
	bodyLen := utf8.RuneCountInString(trimmedBody)
	if bodyLen < MinCommentRunes || bodyLen > MaxCommentRunes {
		return NewError(ErrInvalidRequest, fmt.Sprintf("comment body must be %d-%d characters", MinCommentRunes, MaxCommentRunes))
	}
	return ValidateCommentAnchor(anchorX, anchorY)
}

// ValidateCommentBox validates optional normalized anchor coordinates and box dimensions in [0.0, 1.0].
func ValidateCommentBox(anchorX, anchorY, anchorW, anchorH *float64) error {
	if err := ValidateCommentAnchor(anchorX, anchorY); err != nil {
		return err
	}
	if anchorW != nil {
		if math.IsNaN(*anchorW) || math.IsInf(*anchorW, 0) || *anchorW < 0.0 || *anchorW > 1.0 {
			return NewError(ErrInvalidRequest, "anchor_w must be within [0.0, 1.0]")
		}
	}
	if anchorH != nil {
		if math.IsNaN(*anchorH) || math.IsInf(*anchorH, 0) || *anchorH < 0.0 || *anchorH > 1.0 {
			return NewError(ErrInvalidRequest, "anchor_h must be within [0.0, 1.0]")
		}
	}
	return nil
}

// ValidateDemandStatus checks whether status is one of draft, review, approved, archived.
func ValidateDemandStatus(status DemandStatus) error {
	switch status {
	case DemandDraft, DemandReview, DemandApproved, DemandArchived:
		return nil
	default:
		return NewError(ErrInvalidRequest, fmt.Sprintf("invalid demand_status %q", status))
	}
}

// ValidateCommentKind checks whether kind is one of spec, review.
func ValidateCommentKind(kind CommentKind) error {
	switch kind {
	case CommentKindSpec, CommentKindReview:
		return nil
	default:
		return NewError(ErrInvalidRequest, fmt.Sprintf("invalid comment kind %q", kind))
	}
}

// ValidateCommentCategory checks whether category is one of the canonical values.
func ValidateCommentCategory(cat CommentCategory) error {
	switch cat {
	case CommentCategoryGeneral, CommentCategoryBusinessRule, CommentCategoryInteraction,
		CommentCategoryAPI, CommentCategoryEdgeCase, CommentCategoryDesign, CommentCategoryQuestion:
		return nil
	default:
		return NewError(ErrInvalidRequest, fmt.Sprintf("invalid comment category %q", cat))
	}
}

// ValidateAuthorRole checks whether role is one of pm, dev, reviewer, ai.
func ValidateAuthorRole(role AuthorRole) error {
	switch role {
	case AuthorRolePM, AuthorRoleDev, AuthorRoleReviewer, AuthorRoleAI:
		return nil
	default:
		return NewError(ErrInvalidRequest, fmt.Sprintf("invalid author_role %q", role))
	}
}

// ValidateWebhookProvider checks whether provider is one of generic, feishu, wecom, dingtalk.
func ValidateWebhookProvider(provider WebhookProvider) error {
	switch provider {
	case WebhookGeneric, WebhookFeishu, WebhookWeCom, WebhookDingTalk:
		return nil
	default:
		return NewError(ErrInvalidRequest, fmt.Sprintf("invalid webhook provider %q", provider))
	}
}

// ValidateWebhookURL validates that a webhook target URL is an http or https URL with a host.
func ValidateWebhookURL(rawURL string) error {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return NewError(ErrInvalidRequest, "webhook url cannot be empty")
	}
	u, err := url.Parse(s)
	if err != nil {
		return NewError(ErrInvalidRequest, "invalid webhook url")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return NewError(ErrInvalidRequest, "webhook url scheme must be http or https")
	}
	if u.Host == "" {
		return NewError(ErrInvalidRequest, "webhook url must include a host")
	}
	return nil
}

// NormalizeTags trims whitespace, drops empty entries, and deduplicates tags preserving first-seen order.
func NormalizeTags(tags []string) []string {
	if len(tags) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}
