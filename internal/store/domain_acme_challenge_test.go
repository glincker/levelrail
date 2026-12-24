package store

import (
	"context"
	"slices"
	"testing"
)

func TestDomainDNS01Revert(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	cases := []struct {
		name, override, detected string
		on                       bool
		wantOverride             string
	}{
		{"chosen", "dns01", "", true, "direct"},
		{"detected", "", "dns01", true, "direct"},
		{"direct over detected", "direct", "dns01", false, "direct"},
		{"tunnel is left alone", "tunnel", "", false, "tunnel"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := string("abcd"[i]) + ".example.com"
			if tc.detected != "" {
				if err := db.SaveDetectedReach(ctx, host, tc.detected, "test"); err != nil {
					t.Fatal(err)
				}
			}
			if tc.override != "" {
				if err := db.SetDomainReachOverride(ctx, host, tc.override); err != nil {
					t.Fatal(err)
				}
			}
			on, _, err := db.DomainDNS01(ctx, host)
			list, lerr := db.ListDNS01Domains(ctx)
			if err != nil || lerr != nil || on != tc.on || slices.Contains(list, host) != tc.on {
				t.Fatalf("on = %v, list = %v, errors = %v %v", on, list, err, lerr)
			}
			if err := db.SetDomainDNS01(ctx, host, false); err != nil {
				t.Fatal(err)
			}
			row, err := db.GetDomainReach(ctx, host)
			if on, _, _ := db.DomainDNS01(ctx, host); err != nil || on || row.Override != tc.wantOverride {
				t.Fatalf("after revert: on = %v, override = %q, error = %v", on, row.Override, err)
			}
		})
	}
}
