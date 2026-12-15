package api

import (
	"testing"
	"time"
)

func TestParseSecretExpiry(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	if at, err := parseSecretExpiry("", now); err != nil || at != nil {
		t.Fatalf("empty clears: %v %v", at, err)
	}
	at, err := parseSecretExpiry("2026-12-20", now)
	if err != nil || at.Format(time.RFC3339) != "2026-12-20T23:59:59Z" {
		t.Fatalf("date = %v %v", at, err)
	}
	for _, bad := range []string{"2026-12-01", "tomorrow", "2026-12-13T09:00:00Z"} {
		if _, err := parseSecretExpiry(bad, now); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}
