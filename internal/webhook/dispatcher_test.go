package webhook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

type stubLister struct {
	hooks []domain.Webhook
}

func (s stubLister) ListEnabledWebhooksForEvent(_ context.Context, _ string) ([]domain.Webhook, error) {
	return s.hooks, nil
}

func TestFormatPayloadProvidersAndHMAC(t *testing.T) {
	payload := EventPayload{
		Event:        EventVersionPublished,
		ProjectSlug:  "checkout",
		ProjectName:  "Checkout",
		DemandStatus: "review",
		VersionNum:   2,
		PreviewURL:   "https://proto.example.com/s/checkout/",
		Actor:        "pm",
		Summary:      "Published v2",
		Detail:       "Added promo box",
		Timestamp:    time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	}

	// Feishu
	body, _, err := FormatPayload(domain.Webhook{Provider: domain.WebhookFeishu}, payload)
	if err != nil {
		t.Fatal(err)
	}
	var feishu map[string]any
	_ = json.Unmarshal(body, &feishu)
	if feishu["msg_type"] != "text" {
		t.Errorf("feishu msg_type = %v", feishu["msg_type"])
	}

	// WeCom
	body, _, err = FormatPayload(domain.Webhook{Provider: domain.WebhookWeCom}, payload)
	if err != nil {
		t.Fatal(err)
	}
	var wecom map[string]any
	_ = json.Unmarshal(body, &wecom)
	if wecom["msg_type"] != "markdown" {
		t.Errorf("wecom msg_type = %v", wecom["msg_type"])
	}

	// DingTalk
	body, _, err = FormatPayload(domain.Webhook{Provider: domain.WebhookDingTalk}, payload)
	if err != nil {
		t.Fatal(err)
	}
	var dt map[string]any
	_ = json.Unmarshal(body, &dt)
	md, _ := dt["markdown"].(map[string]any)
	if dt["msg_type"] != "markdown" || md["title"] != "Published v2" {
		t.Errorf("dingtalk payload = %+v", dt)
	}

	// Generic with HMAC signature
	secret := "super-secret"
	body, headers, err := FormatPayload(domain.Webhook{Provider: domain.WebhookGeneric, Secret: secret}, payload)
	if err != nil {
		t.Fatal(err)
	}
	wantSig := "sha256=" + ComputeSignature(body, secret)
	if headers["X-DevSite-Signature"] != wantSig {
		t.Errorf("signature = %q, want %q", headers["X-DevSite-Signature"], wantSig)
	}
}

func TestDispatcherAsyncAndSendTestAndRedaction(t *testing.T) {
	var hits atomic.Int32
	var lastSig atomic.Value

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		lastSig.Store(r.Header.Get("X-DevSite-Signature"))
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	lister := stubLister{
		hooks: []domain.Webhook{
			{ID: "wh_1", Name: "Gen", URL: srv.URL, Provider: domain.WebhookGeneric, Secret: "hmac-secret", Enabled: true},
		},
	}

	d := NewDispatcher(lister, WithTimeout(2*time.Second))
	d.Dispatch(context.Background(), EventCommentCreated, EventPayload{
		ProjectSlug: "demo",
		ProjectName: "Demo",
		Summary:     "New spec pin",
	})
	d.Close()

	if hits.Load() != 1 {
		t.Fatalf("expected 1 async delivery, got %d", hits.Load())
	}
	if sig, _ := lastSig.Load().(string); !strings.HasPrefix(sig, "sha256=") {
		t.Errorf("expected HMAC header, got %q", sig)
	}

	// SendTest synchronous error redacts query tokens & secret.
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()

	err := d.SendTest(context.Background(), domain.Webhook{
		ID: "wh_err", URL: errSrv.URL + "/hook?token=secret-token-xyz", Provider: domain.WebhookGeneric, Secret: "my-secret",
	})
	if err == nil {
		t.Fatal("expected SendTest error on HTTP 500")
	}
	if strings.Contains(err.Error(), "secret-token-xyz") || strings.Contains(err.Error(), "my-secret") {
		t.Errorf("secret leaked in error message: %v", err)
	}
	if !strings.Contains(err.Error(), "<redacted>") {
		t.Errorf("expected query redacted marker in error: %v", err)
	}

	// Timeout test.
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(250 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()

	fastDisp := NewDispatcher(lister, WithTimeout(50*time.Millisecond))
	defer fastDisp.Close()
	toutURL := slowSrv.URL + "/send?access_token=dingtalk-secret-tok&key=wecom-key-999"
	toutErr := fastDisp.SendTest(context.Background(), domain.Webhook{
		URL: toutURL, Provider: domain.WebhookGeneric, Secret: "hmac-secret-abc",
	})
	if toutErr == nil {
		t.Fatal("expected timeout error from slow server")
	}
	for _, leak := range []string{"dingtalk-secret-tok", "wecom-key-999", "hmac-secret-abc"} {
		if strings.Contains(toutErr.Error(), leak) {
			t.Errorf("timeout error leaked %q: %v", leak, toutErr)
		}
	}
	if !strings.Contains(toutErr.Error(), "<redacted>") {
		t.Errorf("expected redacted query marker in timeout error: %v", toutErr)
	}

	// Userinfo redaction on network error.
	userErr := fastDisp.SendTest(context.Background(), domain.Webhook{
		URL: "http://botuser:botpass@127.0.0.1:1/hook?token=urltok123", Provider: domain.WebhookGeneric,
	})
	if userErr == nil {
		t.Fatal("expected error dialing closed port")
	}
	for _, leak := range []string{"botuser", "botpass", "urltok123"} {
		if strings.Contains(userErr.Error(), leak) {
			t.Errorf("network error leaked %q: %v", leak, userErr)
		}
	}
}
