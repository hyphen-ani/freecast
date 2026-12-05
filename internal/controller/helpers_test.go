package controller

import (
	"strings"
	"testing"
	"time"
)

func TestEventNameStaysWithinLimit(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	if got := eventName("web", now); got != "web-20261201-120000" {
		t.Errorf("eventName = %q", got)
	}

	long := strings.Repeat("a", 250) + "-.-"
	got := eventName(long, now)
	if len(got) > 253 {
		t.Errorf("len = %d, want at most 253", len(got))
	}
	if !strings.HasSuffix(got, "-20261201-120000") {
		t.Errorf("name %q lost its timestamp", got)
	}
	if strings.Contains(got, ".-2026") || strings.Contains(got, "--2026") {
		t.Errorf("name %q has a dangling separator before the timestamp", got)
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("short", 10); got != "short" {
		t.Errorf("truncate = %q", got)
	}
	got := truncate(strings.Repeat("x", 2000), 1024)
	if len(got) != 1024 || !strings.HasSuffix(got, "...") {
		t.Errorf("len %d, suffix %q; want 1024 ending in ...", len(got), got[len(got)-3:])
	}
}

func TestReplicasOrOne(t *testing.T) {
	three := int32(3)
	if replicasOrOne(nil) != 1 || replicasOrOne(&three) != 3 {
		t.Error("replicasOrOne should default to 1 and otherwise pass through")
	}
}
