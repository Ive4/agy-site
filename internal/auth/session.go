package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
)

const (
	AdminSessionCookieName = "devsite_session"
	DefaultSessionTTL      = 7 * 24 * time.Hour
)

// SessionClaims represents verified admin session claims.
type SessionClaims struct {
	SessionID string `json:"sid"`
	Actor     string `json:"actor"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// SessionManager issues and verifies HMAC-SHA256 stateless admin session cookies
// with an in-memory revocation table so logout takes effect immediately.
type SessionManager struct {
	secret  []byte
	nowFunc func() time.Time

	mu      sync.RWMutex
	revoked map[string]int64 // sid -> exp unix timestamp
}

// NewSessionManager creates a SessionManager using secret.
// If secret is empty, a cryptographically random 32-byte key is generated.
func NewSessionManager(secret []byte) *SessionManager {
	key := make([]byte, len(secret))
	copy(key, secret)
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			panic("auth: failed to generate session secret: " + err.Error())
		}
	}
	return &SessionManager{
		secret:  key,
		nowFunc: func() time.Time { return time.Now().UTC() },
		revoked: make(map[string]int64),
	}
}

// Issue signs a new admin session token valid for ttl.
func (m *SessionManager) Issue(actor string, ttl time.Duration) (string, time.Time, error) {
	if actor == "" {
		actor = "admin"
	}
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	now := m.nowFunc().UTC()
	exp := now.Add(ttl)

	claims := SessionClaims{
		SessionID: idgen.NewID("sid"),
		Actor:     actor,
		IssuedAt:  now.Unix(),
		ExpiresAt: exp.Unix(),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadBytes)
	sigB64 := m.sign(payloadB64)
	return payloadB64 + "." + sigB64, exp, nil
}

// Verify validates a session token's HMAC signature, expiration, and revocation status.
func (m *SessionManager) Verify(token string) (*SessionClaims, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, domain.NewError(domain.ErrUnauthenticated, "invalid session token")
	}

	expectedSig := m.sign(parts[0])
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return nil, domain.NewError(domain.ErrUnauthenticated, "invalid session signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, domain.NewError(domain.ErrUnauthenticated, "malformed session payload")
	}
	var claims SessionClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, domain.NewError(domain.ErrUnauthenticated, "malformed session claims")
	}

	nowUnix := m.nowFunc().UTC().Unix()
	if claims.ExpiresAt <= nowUnix {
		return nil, domain.NewError(domain.ErrTokenExpired, "admin session expired")
	}

	m.mu.RLock()
	_, isRevoked := m.revoked[claims.SessionID]
	m.mu.RUnlock()
	if isRevoked {
		return nil, domain.NewError(domain.ErrTokenRevoked, "admin session revoked")
	}
	return &claims, nil
}

// VerifyRequest extracts and verifies devsite_session from an HTTP request.
func (m *SessionManager) VerifyRequest(r *http.Request) (*SessionClaims, error) {
	c, err := r.Cookie(AdminSessionCookieName)
	if err != nil || c.Value == "" {
		return nil, domain.NewError(domain.ErrUnauthenticated, "missing admin session cookie")
	}
	return m.Verify(c.Value)
}

// Revoke invalidates a session token immediately until its natural expiration.
func (m *SessionManager) Revoke(token string) {
	claims, err := m.Verify(token)
	if err != nil {
		return
	}
	nowUnix := m.nowFunc().UTC().Unix()
	m.mu.Lock()
	defer m.mu.Unlock()
	// Prune already-expired entries opportunistically.
	for sid, exp := range m.revoked {
		if exp <= nowUnix {
			delete(m.revoked, sid)
		}
	}
	m.revoked[claims.SessionID] = claims.ExpiresAt
}

// BuildCookie creates a host-only HttpOnly SameSite=Lax admin session cookie (never sets Domain).
func BuildAdminSessionCookie(token string, expiresAt time.Time, secure bool) *http.Cookie {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	return &http.Cookie{
		Name:     AdminSessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt.UTC(),
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

// BuildClearAdminSessionCookie builds an immediately expired admin session cookie for logout.
func BuildClearAdminSessionCookie(secure bool) *http.Cookie {
	return &http.Cookie{
		Name:     AdminSessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func (m *SessionManager) sign(payload string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte("devsite:admin_session:"))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
