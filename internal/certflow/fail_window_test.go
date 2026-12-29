package certflow

import (
	"testing"
	"time"
)

func TestFailWindow(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	tests := []struct {
		name     string
		ratio    string
		lifetime time.Duration
		want     time.Duration
	}{
		{"90 days keeps the fixed window", "", 90 * day, 14 * day},
		{"45 days scales down", "", 45 * day, 9 * day},
		{"160 hours scales down", "", 160 * time.Hour, 32 * time.Hour},
		{"ratio from env", "0.5", 160 * time.Hour, 80 * time.Hour},
		{"invalid ratio keeps the default", "2", 160 * time.Hour, 32 * time.Hour},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvFailDays, "")
			t.Setenv(EnvFailLifetimeRatio, tc.ratio)
			if got := FailWindow(now, now.Add(tc.lifetime)); got != tc.want {
				t.Errorf("FailWindow = %s, want %s", got, tc.want)
			}
		})
	}
}
