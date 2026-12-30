package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
)

// HashAPIToken returns the lowercase hex SHA-256 digest of a raw API token.
func HashAPIToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

// GenerateAPIToken creates a new `dsk_*` token, its safe UI prefix, and its SHA-256 hash.
func GenerateAPIToken() (rawToken, prefix, tokenHash string) {
	rawToken, prefix = idgen.NewAPIToken()
	tokenHash = HashAPIToken(rawToken)
	return rawToken, prefix, tokenHash
}

// TokenPrefix safely extracts the display prefix of a `dsk_*` token.
func TokenPrefix(rawToken string) string {
	if len(rawToken) <= 10 {
		return rawToken
	}
	return rawToken[:10]
}

// VerifyTokenHash checks whether rawToken hashes to expectedHash using constant-time comparison.
func VerifyTokenHash(rawToken, expectedHash string) bool {
	if rawToken == "" || expectedHash == "" {
		return false
	}
	actual := HashAPIToken(rawToken)
	return subtle.ConstantTimeCompare([]byte(actual), []byte(strings.ToLower(expectedHash))) == 1
}

// HasScope reports whether scopes grants required (ScopeAdmin implicitly grants all scopes).
func HasScope(scopes []domain.TokenScope, required domain.TokenScope) bool {
	for _, s := range scopes {
		if s == domain.ScopeAdmin || s == required {
			return true
		}
	}
	return false
}

// HasAnyScope reports whether scopes grants at least one of the required scopes.
func HasAnyScope(scopes []domain.TokenScope, required ...domain.TokenScope) bool {
	for _, req := range required {
		if HasScope(scopes, req) {
			return true
		}
	}
	return false
}

// ExtractBearerToken parses an HTTP Authorization header of the form "Bearer <token>".
func ExtractBearerToken(authHeader string) (string, bool) {
	parts := strings.Fields(strings.TrimSpace(authHeader))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}
