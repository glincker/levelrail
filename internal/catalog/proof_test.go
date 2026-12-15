package catalog

import (
	"testing"
	"time"
)

func TestProofAt_FreshnessAndBadgeRule(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	window := 30 * 24 * time.Hour
	cases := []struct {
		name    string
		rec     VerifiedRecord
		matches bool
		window  time.Duration
		want    string
	}{
		{"fresh pass", VerifiedRecord{PassedAt: "2026-12-01"}, true, window, ProofProven},
		{"edge of window", VerifiedRecord{PassedAt: "2026-11-13"}, true, window, ProofProven},
		{"old pass", VerifiedRecord{PassedAt: "2026-10-01"}, true, window, ProofStale},
		{"legacy record without date", VerifiedRecord{}, true, window, ProofStale},
		{"tag changed since pass", VerifiedRecord{PassedAt: "2026-12-10"}, false, window, ProofNone},
		{"latest run failed", VerifiedRecord{PassedAt: "2026-12-10", LastResult: ProofFail}, true, window, ProofFailed},
		{"zero window proves nothing", VerifiedRecord{PassedAt: "2026-12-13"}, true, 0, ProofStale},
	}
	for _, c := range cases {
		if got := ProofAt(c.rec, c.matches, now, c.window).Status; got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
