package runtimesettings

import "testing"

func TestSessionLimitSeedsAndWeakening(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{"0": "2160h0m0s", "1m": "5m0s", "30m": "30m0s", "9000h": "2160h0m0s", "soon": "soon"} {
		if got, err := idleSeed(raw); err != nil || got != want {
			t.Errorf("idle seed %q = %q %v, want %q", raw, got, err, want)
		}
	}
	for _, d := range Definitions() {
		if d.Key != KeySessionsMaxLifetime {
			continue
		}
		if !weaker(d, "24h0m0s", "48h0m0s") || weaker(d, "24h0m0s", "8h0m0s") {
			t.Error("a longer session lifetime must count as weaker, a shorter one must not")
		}
	}
}
