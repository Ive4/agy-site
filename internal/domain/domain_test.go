package domain

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestValidateSlug(t *testing.T) {
	valid := []string{"abc", "checkout-redesign", "a1b", "proto-2026-v2", strings.Repeat("a", 64)}
	for _, s := range valid {
		if err := ValidateSlug(s); err != nil {
			t.Errorf("ValidateSlug(%q) unexpected error: %v", s, err)
		}
	}

	invalid := []string{"", "a", "ab", "-abc", "abc-", "ABC", "a_b", "a/b", "admin", "api", "raw", "s", "l", strings.Repeat("a", 65)}
	for _, s := range invalid {
		err := ValidateSlug(s)
		if !IsCode(err, ErrInvalidSlug) {
			t.Errorf("ValidateSlug(%q) = %v, want ERR_INVALID_SLUG", s, err)
		}
	}
}

func TestValidateRelPath(t *testing.T) {
	valid := []string{"index.html", "assets/app.js", "a/b/c/style.css", "中文页面/index.html"}
	for _, p := range valid {
		if err := ValidateRelPath(p); err != nil {
			t.Errorf("ValidateRelPath(%q) unexpected error: %v", p, err)
		}
	}

	deep := strings.Repeat("a/", MaxPathDepth) + "index.html"
	invalid := []string{"", "/index.html", "index.html/", `assets\app.js`, "../secret", "a/../b", "./index.html", "a//b", "C:foo", "c:/foo", "bad\x00path", "bad\npath", deep}
	for _, p := range invalid {
		err := ValidateRelPath(p)
		if !IsCode(err, ErrInvalidPath) {
			t.Errorf("ValidateRelPath(%q) = %v, want ERR_INVALID_PATH", p, err)
		}
	}
}

func TestParseTTL(t *testing.T) {
	now := time.Date(2026, 5, 1, 8, 30, 0, 0, time.UTC)

	if exp, err := ParseTTL("", now); err != nil || exp != nil {
		t.Fatalf("ParseTTL empty = (%v, %v), want (nil, nil)", exp, err)
	}
	if exp, err := ParseTTL("never", now); err != nil || exp != nil {
		t.Fatalf("ParseTTL never = (%v, %v), want (nil, nil)", exp, err)
	}

	cases := []struct {
		in   string
		want time.Time
	}{
		{"7d", now.Add(7 * 24 * time.Hour)},
		{"24h", now.Add(24 * time.Hour)},
		{"1h", now.Add(time.Hour)},
		{"30m", now.Add(30 * time.Minute)},
		{"2026-06-01T00:00:00Z", time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		got, err := ParseTTL(tc.in, now)
		if err != nil {
			t.Errorf("ParseTTL(%q) error: %v", tc.in, err)
			continue
		}
		if got == nil || !got.Equal(tc.want) {
			t.Errorf("ParseTTL(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}

	for _, bad := range []string{"0d", "-5h", "0s", "abc", "7w"} {
		if _, err := ParseTTL(bad, now); !IsCode(err, ErrInvalidRequest) {
			t.Errorf("ParseTTL(%q) = %v, want ERR_INVALID_REQUEST", bad, err)
		}
	}
}

func TestValidateCommentAndScopesAndModes(t *testing.T) {
	x, y := 0.0, 1.0
	if err := ValidateComment("林评审", "按钮位置需要调整", &x, &y); err != nil {
		t.Fatalf("ValidateComment valid failed: %v", err)
	}
	if err := ValidateComment("a", "ok", nil, nil); err != nil {
		t.Fatalf("ValidateComment nil anchors failed: %v", err)
	}

	badX := 1.01
	if err := ValidateComment("a", "ok", &badX, &y); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected error for anchor_x > 1.0, got %v", err)
	}
	nan := math.NaN()
	if err := ValidateComment("a", "ok", &nan, &y); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected error for NaN anchor_x, got %v", err)
	}
	if err := ValidateComment("", "ok", nil, nil); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected error for empty author, got %v", err)
	}
	if err := ValidateComment("a", strings.Repeat("x", MaxCommentRunes+1), nil, nil); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected error for oversized body, got %v", err)
	}

	if err := ValidateAccessMode(AccessPassword); err != nil {
		t.Errorf("ValidateAccessMode failed: %v", err)
	}
	if err := ValidateAccessMode("unknown"); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected invalid access mode error")
	}

	if err := ValidateSourceType(SourceSPAStatic); err != nil {
		t.Errorf("ValidateSourceType failed: %v", err)
	}
	if err := ValidateSourceType("bad"); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected invalid source type error")
	}

	scopes, err := ParseScopes("read, publish, comment, read")
	if err != nil {
		t.Fatalf("ParseScopes failed: %v", err)
	}
	if got := FormatScopes(scopes); got != "read,publish,comment" {
		t.Errorf("FormatScopes = %q, want read,publish,comment", got)
	}
	if _, err := ParseScopes("read,superadmin"); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected invalid scope error, got %v", err)
	}
}

func TestAppErrorAndJSONRedaction(t *testing.T) {
	err := NewError(ErrVersionActiveConflict, "").WithDetail("version_num", 3)
	if err.HTTPStatus != http.StatusConflict {
		t.Errorf("HTTPStatus = %d, want 409", err.HTTPStatus)
	}
	if !IsCode(err, ErrVersionActiveConflict) {
		t.Errorf("IsCode failed")
	}
	if HTTPStatusForCode(ErrForbiddenFile) != http.StatusUnprocessableEntity {
		t.Errorf("ERR_FORBIDDEN_FILE status = %d, want 422", HTTPStatusForCode(ErrForbiddenFile))
	}
	if HTTPStatusForCode(ErrSymlinkEscape) != http.StatusUnprocessableEntity {
		t.Errorf("ERR_SYMLINK_ESCAPE status = %d, want 422", HTTPStatusForCode(ErrSymlinkEscape))
	}
	if !RetryableForCode(ErrBlobHashMismatch) {
		t.Errorf("ERR_BLOB_HASH_MISMATCH should be retryable")
	}

	wrapped := AsAppError(errors.New("db crashed"))
	if wrapped.Code != ErrInternal || wrapped.HTTPStatus != http.StatusInternalServerError {
		t.Errorf("AsAppError unknown = %+v", wrapped)
	}

	// Ensure PasswordHash and TokenHash are never JSON-serialized.
	p := Project{ID: "prj_1", Slug: "demo", PasswordHash: "secret-hash"}
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "secret-hash") {
		t.Errorf("Project marshaled PasswordHash: %s", b)
	}
	tok := APIToken{ID: "tok_1", TokenHash: "secret-token-hash"}
	b, _ = json.Marshal(tok)
	if strings.Contains(string(b), "secret-token-hash") {
		t.Errorf("APIToken marshaled TokenHash: %s", b)
	}
}

func TestComputeManifestSHA256(t *testing.T) {
	h1 := strings.Repeat("a", 64)
	h2 := strings.Repeat("b", 64)

	got1, err := ComputeManifestSHA256([]ManifestEntry{
		{RelPath: "index.html", SHA256: h1, SizeBytes: 100},
		{RelPath: "assets/app.js", SHA256: h2, SizeBytes: 200},
	})
	if err != nil {
		t.Fatalf("ComputeManifestSHA256 failed: %v", err)
	}
	// Reversed order must yield identical canonical hash.
	got2, err := ComputeManifestSHA256([]ManifestEntry{
		{RelPath: "assets/app.js", SHA256: h2, SizeBytes: 200},
		{RelPath: "index.html", SHA256: h1, SizeBytes: 100},
	})
	if err != nil {
		t.Fatalf("ComputeManifestSHA256 reversed failed: %v", err)
	}
	if got1 != got2 || len(got1) != 64 {
		t.Fatalf("manifest hashes differ or bad length: %q vs %q", got1, got2)
	}
	// Duplicate rel_path rejected.
	if _, err := ComputeManifestSHA256([]ManifestEntry{
		{RelPath: "index.html", SHA256: h1, SizeBytes: 100},
		{RelPath: "index.html", SHA256: h2, SizeBytes: 200},
	}); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected duplicate path error, got %v", err)
	}
}

func TestV2CollabEnumsAndValidators(t *testing.T) {
	for _, s := range []DemandStatus{DemandDraft, DemandReview, DemandApproved, DemandArchived} {
		if err := ValidateDemandStatus(s); err != nil {
			t.Errorf("ValidateDemandStatus(%q) failed: %v", s, err)
		}
	}
	if err := ValidateDemandStatus("shipped"); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected invalid demand_status error, got %v", err)
	}

	for _, k := range []CommentKind{CommentKindSpec, CommentKindReview} {
		if err := ValidateCommentKind(k); err != nil {
			t.Errorf("ValidateCommentKind(%q) failed: %v", k, err)
		}
	}
	if err := ValidateCommentKind("note"); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected invalid comment kind error")
	}

	for _, c := range []CommentCategory{
		CommentCategoryGeneral, CommentCategoryBusinessRule, CommentCategoryInteraction,
		CommentCategoryAPI, CommentCategoryEdgeCase, CommentCategoryDesign, CommentCategoryQuestion,
	} {
		if err := ValidateCommentCategory(c); err != nil {
			t.Errorf("ValidateCommentCategory(%q) failed: %v", c, err)
		}
	}
	if err := ValidateCommentCategory("perf"); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected invalid comment category error")
	}

	for _, r := range []AuthorRole{AuthorRolePM, AuthorRoleDev, AuthorRoleReviewer, AuthorRoleAI} {
		if err := ValidateAuthorRole(r); err != nil {
			t.Errorf("ValidateAuthorRole(%q) failed: %v", r, err)
		}
	}
	if err := ValidateAuthorRole("guest"); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected invalid author_role error")
	}

	for _, p := range []WebhookProvider{WebhookGeneric, WebhookFeishu, WebhookWeCom, WebhookDingTalk} {
		if err := ValidateWebhookProvider(p); err != nil {
			t.Errorf("ValidateWebhookProvider(%q) failed: %v", p, err)
		}
	}
	if err := ValidateWebhookProvider("slack"); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected invalid webhook provider error")
	}

	if err := ValidateWebhookURL("https://hooks.example.com/notify"); err != nil {
		t.Errorf("ValidateWebhookURL https failed: %v", err)
	}
	if err := ValidateWebhookURL("http://localhost:8080/hook"); err != nil {
		t.Errorf("ValidateWebhookURL http failed: %v", err)
	}
	for _, bad := range []string{"", "ftp://example.com/h", "https://", "not-a-url"} {
		if err := ValidateWebhookURL(bad); !IsCode(err, ErrInvalidRequest) {
			t.Errorf("ValidateWebhookURL(%q) = %v, want ERR_INVALID_REQUEST", bad, err)
		}
	}

	x, y, w, h := 0.1, 0.2, 0.3, 0.4
	if err := ValidateCommentBox(&x, &y, &w, &h); err != nil {
		t.Errorf("ValidateCommentBox valid failed: %v", err)
	}
	badW := 1.5
	if err := ValidateCommentBox(&x, &y, &badW, &h); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected invalid anchor_w error, got %v", err)
	}
	negH := -0.1
	if err := ValidateCommentBox(&x, &y, &w, &negH); !IsCode(err, ErrInvalidRequest) {
		t.Errorf("expected invalid anchor_h error, got %v", err)
	}

	tags := NormalizeTags([]string{"  checkout ", "", "B2B", "checkout", "mobile"})
	if len(tags) != 3 || tags[0] != "checkout" || tags[1] != "B2B" || tags[2] != "mobile" {
		t.Errorf("NormalizeTags = %v, want [checkout B2B mobile]", tags)
	}

	wh := Webhook{ID: "wh_1", Name: "Hook", Secret: "top-secret-hmac"}
	b, _ := json.Marshal(wh)
	if strings.Contains(string(b), "top-secret-hmac") {
		t.Errorf("Webhook marshaled Secret: %s", b)
	}

	if HTTPStatusForCode(ErrPageSpecNotFound) != http.StatusNotFound || HTTPStatusForCode(ErrWebhookNotFound) != http.StatusNotFound {
		t.Errorf("expected 404 for ErrPageSpecNotFound and ErrWebhookNotFound")
	}
}
