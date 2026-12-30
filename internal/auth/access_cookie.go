package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

const (
	AccessTokenPrefix     = "dsa_"
	AccessHeaderName      = "X-DevSite-Access-Token"
	AccessCookiePrefix    = "devsite_access_"
	DefaultAccessTokenTTL = 12 * time.Hour
)

// AccessClaims binds a signed visitor access token cryptographically to a project (and optional share link) + expiry.
type AccessClaims struct {
	ProjectID string `json:"project_id"`
	ShareID   string `json:"share_id,omitempty"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// AccessCookieName returns the project-scoped cookie name `devsite_access_<projectId>`.
func AccessCookieName(projectID string) string {
	return AccessCookiePrefix + projectID
}

// AccessSigner signs and verifies HMAC-SHA256 visitor access tokens for password-protected prototypes.
type AccessSigner struct {
	secret  []byte
	nowFunc func() time.Time
}

// NewAccessSigner creates an AccessSigner with secret (or generates a random 32-byte key if empty).
func NewAccessSigner(secret []byte) *AccessSigner {
	key := make([]byte, len(secret))
	copy(key, secret)
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			panic("auth: failed to generate access signing secret: " + err.Error())
		}
	}
	return &AccessSigner{
		secret:  key,
		nowFunc: func() time.Time { return time.Now().UTC() },
	}
}

// Sign issues a `dsa_<base64url(claims)>.<base64url(hmac)>` access token.
// If maxExpiry is non-nil and earlier than now+ttl, expiration is capped at *maxExpiry.
func (s *AccessSigner) Sign(projectID, shareID string, ttl time.Duration, maxExpiry *time.Time) (string, time.Time, error) {
	if projectID == "" {
		return "", time.Time{}, domain.NewError(domain.ErrInvalidRequest, "project_id is required")
	}
	if ttl <= 0 {
		ttl = DefaultAccessTokenTTL
	}
	now := s.nowFunc().UTC()
	exp := now.Add(ttl)
	if maxExpiry != nil && maxExpiry.UTC().Before(exp) {
		exp = maxExpiry.UTC()
	}

	claims := AccessClaims{
		ProjectID: projectID,
		ShareID:   shareID,
		IssuedAt:  now.Unix(),
		ExpiresAt: exp.Unix(),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadBytes)
	sigB64 := s.sign(payloadB64)
	return AccessTokenPrefix + payloadB64 + "." + sigB64, exp, nil
}

// Verify verifies token signature, expiry, and binding to expectedProjectID (and expectedShareID if non-empty).
// When expectedShareID is non-empty, a token bound to that exact shareID OR a project-level token (empty ShareID) is accepted.
// A token bound to a specific shareID is rejected if verified against a different shareID.
func (s *AccessSigner) Verify(token, expectedProjectID, expectedShareID string) (*AccessClaims, error) {
	raw := strings.TrimSpace(token)
	if !strings.HasPrefix(raw, AccessTokenPrefix) {
		return nil, domain.NewError(domain.ErrAccessPasswordRequired, "invalid access token prefix")
	}
	body := strings.TrimPrefix(raw, AccessTokenPrefix)
	parts := strings.Split(body, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, domain.NewError(domain.ErrAccessPasswordRequired, "malformed access token")
	}

	expectedSig := s.sign(parts[0])
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return nil, domain.NewError(domain.ErrAccessPasswordRequired, "invalid access token signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, domain.NewError(domain.ErrAccessPasswordRequired, "malformed access token payload")
	}
	var claims AccessClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, domain.NewError(domain.ErrAccessPasswordRequired, "malformed access token claims")
	}

	nowUnix := s.nowFunc().UTC().Unix()
	if claims.ExpiresAt <= nowUnix {
		return nil, domain.NewError(domain.ErrTokenExpired, "access token has expired")
	}
	if expectedProjectID != "" && claims.ProjectID != expectedProjectID {
		return nil, domain.NewError(domain.ErrAccessPasswordRequired, "access token does not match target project")
	}
	if expectedShareID != "" && claims.ShareID != "" && claims.ShareID != expectedShareID {
		return nil, domain.NewError(domain.ErrAccessPasswordRequired, "access token does not match target share link")
	}
	return &claims, nil
}

// ExtractAccessToken retrieves an access token from `X-DevSite-Access-Token` header first,
// falling back to the `devsite_access_<projectId>` cookie.
func ExtractAccessToken(r *http.Request, projectID string) (string, bool) {
	if hdr := strings.TrimSpace(r.Header.Get(AccessHeaderName)); hdr != "" {
		return hdr, true
	}
	if projectID != "" {
		if c, err := r.Cookie(AccessCookieName(projectID)); err == nil && strings.TrimSpace(c.Value) != "" {
			return strings.TrimSpace(c.Value), true
		}
	}
	return "", false
}

// VerifyRequest extracts and verifies visitor access credentials from an HTTP request.
func (s *AccessSigner) VerifyRequest(r *http.Request, projectID, shareID string) (*AccessClaims, error) {
	tok, ok := ExtractAccessToken(r, projectID)
	if !ok {
		return nil, domain.NewError(domain.ErrAccessPasswordRequired, "access password verification required")
	}
	return s.Verify(tok, projectID, shareID)
}

// BuildAccessCookie constructs `devsite_access_<projectId>` with Path=/, HttpOnly, SameSite=Lax, and configurable Secure.
func BuildAccessCookie(projectID, token string, expiresAt time.Time, secure bool) *http.Cookie {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	return &http.Cookie{
		Name:     AccessCookieName(projectID),
		Value:    token,
		Path:     "/",
		Expires:  expiresAt.UTC(),
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func (s *AccessSigner) sign(payload string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte("devsite:visitor_access:"))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
