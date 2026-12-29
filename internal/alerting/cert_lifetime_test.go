package alerting

import (
	"testing"
	"time"
)

func TestShortLivedCertThresholds(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	const lifetime = 160 * time.Hour
	tests := []struct {
		name        string
		left        time.Duration
		wantAlert   bool
		wantStalled bool
	}{
		{"fresh", 150 * time.Hour, false, false},
		{"renewal just due", 52 * time.Hour, false, false},
		{"renewal late", 30 * time.Hour, true, true},
		{"expired", -time.Hour, true, true},
	}
	policy := CertPolicyFromEnv(func(string) string { return "" })
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status := certStatusExpiringSoon
			if tc.left <= 0 {
				status = certStatusExpired
			}
			info := CertInfo{Domain: "a.example.com", Status: status, NotBefore: now.Add(tc.left - lifetime), NotAfter: now.Add(tc.left)}
			if _, alert := policy.assess(info, now, 6*time.Hour, false); alert != tc.wantAlert {
				t.Errorf("alert = %v, want %v", alert, tc.wantAlert)
			}
			obs := []CertExpiryObservation{{Domain: info.Domain, Status: certStatusExpiringSoon, EpisodeNotAfter: info.NotAfter, EpisodeStartedAt: now.Add(-24 * time.Hour)}}
			got := CertRenewalStates([]CertInfo{info}, obs, 6*time.Hour, now)[info.Domain]
			if (got == CertRenewalStalled) != tc.wantStalled {
				t.Errorf("renewal = %q, want stalled %v", got, tc.wantStalled)
			}
		})
	}
}
