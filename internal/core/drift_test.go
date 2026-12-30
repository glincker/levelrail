package core

import "testing"

func TestDriftDecider(t *testing.T) {
	for _, c := range []struct {
		class, reason string
		want          bool
	}{
		{DriftClassRuntime, "env_pending", true},
		{DriftClassRoute, "route_stale", true},
		{DriftClassRoute, "route_error", false},
		{DriftClassUnknown, "check_failed", false},
		{"other", "env_pending", false},
	} {
		if got := Drifts().OfferFix(c.class, c.reason); got != c.want {
			t.Errorf("OfferFix(%q, %q) = %v, want %v", c.class, c.reason, got, c.want)
		}
	}
}
