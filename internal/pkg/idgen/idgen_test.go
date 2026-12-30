package idgen

import (
	"strings"
	"testing"
	"time"
)

func TestULIDMonotonicAndUnique(t *testing.T) {
	fixed := time.Date(2026, 5, 1, 8, 30, 0, 0, time.UTC)
	prev := newULIDAt(fixed)
	if len(prev) != 26 {
		t.Fatalf("ULID len = %d, want 26", len(prev))
	}
	for i := 0; i < 100; i++ {
		cur := newULIDAt(fixed)
		if cur <= prev {
			t.Fatalf("ULID not strictly monotonic at %d: %q <= %q", i, cur, prev)
		}
		prev = cur
	}

	id := NewID("prj")
	if !strings.HasPrefix(id, "prj_") || len(id) != 30 {
		t.Errorf("NewID(prj) = %q, unexpected format", id)
	}
}

func TestTokens(t *testing.T) {
	tok1 := NewShareToken()
	tok2 := NewShareToken()
	if len(tok1) != 16 || tok1 == tok2 {
		t.Errorf("unexpected share tokens: %q, %q", tok1, tok2)
	}

	raw, prefix := NewAPIToken()
	if !strings.HasPrefix(raw, "dsk_") || len(raw) != 44 {
		t.Errorf("raw API token unexpected: %q (len %d)", raw, len(raw))
	}
	if prefix != raw[:10] {
		t.Errorf("prefix = %q, want %q", prefix, raw[:10])
	}
}
