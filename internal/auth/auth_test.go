package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"golang.org/x/crypto/bcrypt"
)

func TestPasswordArgon2idAndBcryptCompat(t *testing.T) {
	hash, err := HashPassword("s3cur3-passphrase-2026")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("expected argon2id hash prefix, got %q", hash)
	}
	ok, err := VerifyPassword("s3cur3-passphrase-2026", hash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword valid = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = VerifyPassword("wrong-password", hash)
	if err != nil || ok {
		t.Fatalf("VerifyPassword wrong = (%v, %v), want (false, nil)", ok, err)
	}

	// Legacy bcrypt ($2a$) compatibility.
	bcryptBytes, err := bcrypt.GenerateFromPassword([]byte("legacy-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	ok, err = VerifyPassword("legacy-pass", string(bcryptBytes))
	if err != nil || !ok {
		t.Fatalf("VerifyPassword bcrypt valid = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = VerifyPassword("wrong", string(bcryptBytes))
	if err != nil || ok {
		t.Fatalf("VerifyPassword bcrypt wrong = (%v, %v), want (false, nil)", ok, err)
	}
}

func TestAPITokenAndScopes(t *testing.T) {
	raw, prefix, hash := GenerateAPIToken()
	if !strings.HasPrefix(raw, "dsk_") || len(hash) != 64 || prefix != raw[:10] {
		t.Fatalf("unexpected generated token: raw=%q prefix=%q hashLen=%d", raw, prefix, len(hash))
	}
	if !VerifyTokenHash(raw, hash) {
		t.Errorf("VerifyTokenHash failed for valid token")
	}
	if VerifyTokenHash(raw+"x", hash) {
		t.Errorf("VerifyTokenHash succeeded for tampered token")
	}

	if !HasScope([]domain.TokenScope{domain.ScopeRead, domain.ScopePublish}, domain.ScopePublish) {
		t.Errorf("expected HasScope true")
	}
	if HasScope([]domain.TokenScope{domain.ScopeRead}, domain.ScopePublish) {
		t.Errorf("expected HasScope false")
	}
	if !HasScope([]domain.TokenScope{domain.ScopeAdmin}, domain.ScopePublish) {
		t.Errorf("admin scope should grant all scopes")
	}

	tok, ok := ExtractBearerToken("Bearer " + raw)
	if !ok || tok != raw {
		t.Errorf("ExtractBearerToken = (%q, %v)", tok, ok)
	}
	if _, ok := ExtractBearerToken("Basic abc"); ok {
		t.Errorf("ExtractBearerToken should reject Basic auth")
	}
}

func TestSessionManagerLifecycle(t *testing.T) {
	now := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	mgr := NewSessionManager([]byte("fixed-secret-for-restart-resilience"))
	mgr.nowFunc = func() time.Time { return now }

	tok, exp, err := mgr.Issue("admin", time.Hour)
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !exp.Equal(now.Add(time.Hour)) {
		t.Errorf("exp = %v, want %v", exp, now.Add(time.Hour))
	}

	// Verify survives restart with same secret.
	mgr2 := NewSessionManager([]byte("fixed-secret-for-restart-resilience"))
	mgr2.nowFunc = func() time.Time { return now.Add(30 * time.Minute) }
	claims, err := mgr2.Verify(tok)
	if err != nil || claims.Actor != "admin" {
		t.Fatalf("Verify across restart failed: (%+v, %v)", claims, err)
	}

	// Cookie attributes: Path=/, HttpOnly, SameSite=Lax, empty Domain.
	cookie := BuildAdminSessionCookie(tok, exp, false)
	if cookie.Name != AdminSessionCookieName || cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Domain != "" || cookie.Secure {
		t.Errorf("unexpected cookie attributes: %+v", cookie)
	}

	// Revoke invalidates token immediately.
	mgr.Revoke(tok)
	if _, err := mgr.Verify(tok); !domain.IsCode(err, domain.ErrTokenRevoked) {
		t.Errorf("expected ERR_TOKEN_REVOKED after revoke, got %v", err)
	}

	// Expiration check.
	mgr2.nowFunc = func() time.Time { return now.Add(2 * time.Hour) }
	if _, err := mgr2.Verify(tok); !domain.IsCode(err, domain.ErrTokenExpired) {
		t.Errorf("expected ERR_TOKEN_EXPIRED, got %v", err)
	}
}

func TestAccessCookieAndHeaderBinding(t *testing.T) {
	now := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	signer := NewAccessSigner([]byte("access-hmac-secret"))
	signer.nowFunc = func() time.Time { return now }

	// Cap expiration at project expiry.
	projectExp := now.Add(2 * time.Hour)
	tok, exp, err := signer.Sign("prj_1", "shr_1", 12*time.Hour, &projectExp)
	if err != nil {
		t.Fatalf("Sign failed: %v", err)
	}
	if !strings.HasPrefix(tok, AccessTokenPrefix) || !exp.Equal(projectExp) {
		t.Fatalf("unexpected token or capped expiry: tok=%q exp=%v", tok, exp)
	}

	// Valid via Cookie.
	req := httptest.NewRequest(http.MethodGet, "/s/demo/", nil)
	cookie := BuildAccessCookie("prj_1", tok, exp, false)
	if cookie.Name != "devsite_access_prj_1" || cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Secure {
		t.Errorf("unexpected access cookie: %+v", cookie)
	}
	req.AddCookie(cookie)
	claims, err := signer.VerifyRequest(req, "prj_1", "shr_1")
	if err != nil || claims.ProjectID != "prj_1" || claims.ShareID != "shr_1" {
		t.Fatalf("VerifyRequest cookie failed: (%+v, %v)", claims, err)
	}

	// Cross-project reuse rejected!
	if _, err := signer.Verify(tok, "prj_other", ""); !domain.IsCode(err, domain.ErrAccessPasswordRequired) {
		t.Errorf("expected cross-project rejection, got %v", err)
	}
	// Cross-share reuse rejected!
	if _, err := signer.Verify(tok, "prj_1", "shr_other"); !domain.IsCode(err, domain.ErrAccessPasswordRequired) {
		t.Errorf("expected cross-share rejection, got %v", err)
	}

	// Valid via X-DevSite-Access-Token header.
	reqHdr := httptest.NewRequest(http.MethodGet, "/api/v1/projects/demo/comments", nil)
	reqHdr.Header.Set(AccessHeaderName, tok)
	if _, err := signer.VerifyRequest(reqHdr, "prj_1", "shr_1"); err != nil {
		t.Fatalf("VerifyRequest header failed: %v", err)
	}

	// Expired token rejected.
	signer.nowFunc = func() time.Time { return now.Add(3 * time.Hour) }
	if _, err := signer.Verify(tok, "prj_1", "shr_1"); !domain.IsCode(err, domain.ErrTokenExpired) {
		t.Errorf("expected ERR_TOKEN_EXPIRED, got %v", err)
	}
}
