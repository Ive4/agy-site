package redact

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

func TestRedactStringAndHeaders(t *testing.T) {
	input := `Authorization: Bearer dsk_7f9a2c8e1b4d0f3a6c9e2b5d8f1a4c7e0b3d6f9a Cookie: devsite_session=secret123; devsite_access_prj_1=dsa_payload.sig {"password":"my-secret-pass","plain_token":"dsk_abc123456"}`
	out := String(input)

	for _, leaked := range []string{"7f9a2c8e1b4d0f3a6c9e2b5d8f1a4c7e0b3d6f9a", "secret123", "dsa_payload.sig", "my-secret-pass", "dsk_abc123456"} {
		if strings.Contains(out, leaked) {
			t.Errorf("leaked secret %q in redacted string: %s", leaked, out)
		}
	}
	if !strings.Contains(out, RedactedValue) {
		t.Errorf("expected redacted marker in output: %s", out)
	}

	h := http.Header{}
	h.Set("Authorization", "Bearer dsk_1234567890abcdef")
	h.Set("Cookie", "devsite_session=abc")
	h.Set("X-DevSite-Access-Token", "dsa_1234567890.abcdef")
	h.Set("Content-Type", "application/json")
	rh := Headers(h)
	if rh.Get("Authorization") != RedactedValue || rh.Get("Cookie") != RedactedValue || rh.Get("X-DevSite-Access-Token") != RedactedValue {
		t.Errorf("sensitive headers not redacted: %+v", rh)
	}
	if rh.Get("Content-Type") != "application/json" {
		t.Errorf("non-sensitive header altered: %q", rh.Get("Content-Type"))
	}
}

func TestSlogRedactingHandler(t *testing.T) {
	var buf bytes.Buffer
	base := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	logger := slog.New(NewHandler(base)).With("token", "dsk_topsecret123456")

	logger.Info("request failed with Bearer dsk_1122334455667788",
		slog.String("password", "hunter2"),
		slog.String("url", "https://example.com?token=mysecret"),
		slog.Group("req", slog.String("authorization", "Bearer supersecret"), slog.String("method", "POST")),
	)

	logged := buf.String()
	for _, secret := range []string{"dsk_topsecret123456", "dsk_1122334455667788", "hunter2", "mysecret", "supersecret"} {
		if strings.Contains(logged, secret) {
			t.Errorf("slog output leaked %q: %s", secret, logged)
		}
	}
	if !strings.Contains(logged, `"method":"POST"`) {
		t.Errorf("expected non-sensitive group attribute preserved: %s", logged)
	}
}
