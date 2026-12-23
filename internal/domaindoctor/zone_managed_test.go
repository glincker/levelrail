package domaindoctor

import (
	"strings"
	"testing"
)

func TestRecordFixOnlyOffersCreateWhenZoneManaged(t *testing.T) {
	missing := fakeDNS{answers: []ResolverAnswer{{Resolver: "this server", Error: "not found"}, {Resolver: "1.1.1.1", Error: "not found"}}}
	cases := []struct {
		name      string
		unmanaged bool
		wantOwned bool
	}{
		{"owned zone", false, true},
		{"unowned zone or lookup error", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := baseFacts()
			f.DNSProvider, f.DNSZone, f.DNSZoneUnmanaged = "cloudflare", "example.com.", tc.unmanaged
			fix := check(t, runWith(t, f, missing), IDDNSResolves).Fix
			if fix == nil || fix.Action == nil {
				t.Fatalf("fix = %+v", fix)
			}
			if fix.ZoneManaged != tc.wantOwned {
				t.Fatalf("ZoneManaged = %v", fix.ZoneManaged)
			}
			if tc.wantOwned != (fix.Action.Kind == ActionRequest) || tc.wantOwned != strings.Contains(fix.Summary, "connected Cloudflare account") {
				t.Fatalf("fix = %+v", fix)
			}
		})
	}
}
