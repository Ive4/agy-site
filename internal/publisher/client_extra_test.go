package publisher

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLoginAndMintTokenAndGetBlob(t *testing.T) {
	var sawOriginOnTokens bool
	var sawSessionCookie bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/login":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["password"] != "secret-admin" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "ERR_UNAUTHENTICATED", "message": "bad password"}})
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "devsite_session", Value: "sess_ok", Path: "/"})
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"authenticated": true})

		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tokens":
			if r.Header.Get("Origin") != "" {
				sawOriginOnTokens = true
			}
			if c, err := r.Cookie("devsite_session"); err == nil && c.Value == "sess_ok" {
				sawSessionCookie = true
			}
			if !sawSessionCookie {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"plain_token": "dsk_minted_test_12345"})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/blobs/abcdef":
			if r.Header.Get("Authorization") != "Bearer dsk_minted_test_12345" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<h1>Blob OK</h1>"))

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "")
	if _, err := c.LoginAndMintToken(context.Background(), "wrong", "agy"); err == nil {
		t.Fatalf("expected wrong password to fail")
	}
	tok, err := c.LoginAndMintToken(context.Background(), "secret-admin", "agy-plugin-test")
	if err != nil {
		t.Fatalf("LoginAndMintToken failed: %v", err)
	}
	if tok != "dsk_minted_test_12345" {
		t.Fatalf("unexpected minted token: %q", tok)
	}
	if !sawOriginOnTokens || !sawSessionCookie {
		t.Fatalf("expected Origin header and session cookie on /tokens (origin=%v cookie=%v)", sawOriginOnTokens, sawSessionCookie)
	}

	authedClient := NewClient(srv.URL, tok)
	body, ctype, err := authedClient.GetBlob(context.Background(), "abcdef")
	if err != nil {
		t.Fatalf("GetBlob failed: %v", err)
	}
	if string(body) != "<h1>Blob OK</h1>" || ctype != "text/html; charset=utf-8" {
		t.Fatalf("unexpected GetBlob response: body=%q ctype=%q", string(body), ctype)
	}
}
