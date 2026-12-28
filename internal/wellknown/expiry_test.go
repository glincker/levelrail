package wellknown

import (
	"testing"
	"time"
)

func TestExpiryStatus(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	for expires, want := range map[string]string{
		"2027-01-01T00:00:00Z": "",
		"2026-04-09T12:00:00Z": StatusExpiring,
		"2026-03-11T00:00:00Z": StatusExpiring,
		"2026-03-10T12:00:00Z": StatusExpired,
		"2026-01-01T00:00:00Z": StatusExpired,
		"not a date":           "",
	} {
		got, _ := ExpiryStatus("Contact: mailto:a@example.com\nExpires: "+expires+"\n", now, 30*24*time.Hour)
		if got != want {
			t.Errorf("ExpiryStatus(%q) = %q, want %q", expires, got, want)
		}
	}
}
