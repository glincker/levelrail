package accesspolicy

import (
	"net/netip"
	"testing"
)

func TestFingerprintCoarse(t *testing.T) {
	t.Parallel()
	const c126 = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.1 Safari/537.36"
	const c127 = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/127.0.9 Safari/537.36"
	const ff = "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0"
	a := NewFingerprint(c126, netip.MustParseAddr("203.0.113.10"))
	if a.Network != "203.0.113.0/24" || a.Family != "chrome" || a.Major != "126" {
		t.Fatalf("fingerprint = %+v", a)
	}
	if v6 := NewFingerprint(c126, netip.MustParseAddr("2001:db8:1:2::9")); v6.Network != "2001:db8:1::/48" {
		t.Fatalf("v6 prefix = %q", v6.Network)
	}
	cases := []struct {
		name string
		now  Fingerprint
		want string
	}{
		{"same", NewFingerprint(c126, netip.MustParseAddr("203.0.113.99")), BindingSame},
		{"version bump", NewFingerprint(c127, netip.MustParseAddr("203.0.113.10")), BindingSame},
		{"network", NewFingerprint(c126, netip.MustParseAddr("198.51.100.1")), BindingNetworkChanged},
		{"family", NewFingerprint(ff, netip.MustParseAddr("203.0.113.10")), BindingBrowserChanged},
		{"both", NewFingerprint(ff, netip.MustParseAddr("198.51.100.1")), BindingBothChanged},
	}
	for _, tc := range cases {
		if got := a.Compare(tc.now); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCompareLegacyUnknownHalfIsNotBound(t *testing.T) {
	legacy := NewFingerprint("", netip.Addr{})
	now := NewFingerprint("Mozilla/5.0 Chrome/126.0", netip.MustParseAddr("203.0.113.9"))
	if got := legacy.Compare(now); got != BindingSame {
		t.Fatalf("legacy session flagged: %q", got)
	}
}
