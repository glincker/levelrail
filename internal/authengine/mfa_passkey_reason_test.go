package authengine

import "testing"

func TestDeriveRPAndPasskeyReason(t *testing.T) {
	for url, want := range map[string]struct {
		rp     string
		reason bool
	}{
		"https://203.0.113.7":         {"", true},
		"https://192.168.1.5:443":     {"", true},
		"https://[2001:db8::1]":       {"", true},
		"https://dash.levelrail.dev/": {"dash.levelrail.dev", false},
		"":                            {"", false},
	} {
		rp, _ := deriveRP(url)
		if rp != want.rp || (PasskeyUnavailableReason(url) != "") != want.reason {
			t.Errorf("%q: rp %q reason %q", url, rp, PasskeyUnavailableReason(url))
		}
	}
}
