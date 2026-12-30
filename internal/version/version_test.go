package version

import (
	"strings"
	"testing"
)

func TestBuildInfo(t *testing.T) {
	info := Info()
	if info.Version != Version || info.Commit != Commit || info.Date != Date {
		t.Fatalf("Info() mismatch: %+v", info)
	}
	s := String()
	if !strings.Contains(s, Version) || !strings.Contains(s, Commit) {
		t.Errorf("String() = %q, missing version/commit", s)
	}
}
