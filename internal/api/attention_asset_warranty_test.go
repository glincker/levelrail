package api

import (
	"testing"
	"time"
)

func TestWarrantyStatus(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	for until, want := range map[string]string{
		"":           "",
		"2026-03-09": warrantyEnded,
		"2026-03-10": warrantyEnding,
		"2026-04-01": warrantyEnding,
		"2027-01-01": "",
	} {
		if got := warrantyStatus(until, now, 30*24*time.Hour); got != want {
			t.Errorf("warrantyStatus(%q) = %q, want %q", until, got, want)
		}
	}
}
