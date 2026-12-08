package ingress

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTLSPolicyJSON(t *testing.T) {
	cases := []struct {
		name, min, profile string
		wantMin            string
		wantCBC            bool
		none               bool
	}{
		{name: "unset", none: true},
		{name: "1.2 modern", min: "1.2", profile: TLSProfileModern, wantMin: "tls1.2"},
		{name: "1.2 compatible", min: "1.2", profile: TLSProfileCompatible, wantMin: "tls1.2", wantCBC: true},
		{name: "1.3 modern", min: "1.3", profile: TLSProfileModern, wantMin: "tls1.3"},
		{name: "1.3 compatible ignores suites", min: "1.3", profile: TLSProfileCompatible, wantMin: "tls1.3"},
		{name: "legacy 1.1 raised", min: "1.1", profile: TLSProfileModern, wantMin: "tls1.2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &Server{}
			s.TLSConnectionPolicies = Hardening{TLSMinVersion: c.min, TLSCipherProfile: c.profile}.tlsPolicies()
			raw, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			got := string(raw)
			if c.none {
				if strings.Contains(got, "tls_connection_policies") {
					t.Fatalf("unexpected policy: %s", got)
				}
				return
			}
			if !strings.Contains(got, `"protocol_min":"`+c.wantMin+`"`) {
				t.Fatalf("want %s in %s", c.wantMin, got)
			}
			if strings.Contains(got, "_CBC_SHA") != c.wantCBC {
				t.Fatalf("cbc suites mismatch (want %v): %s", c.wantCBC, got)
			}
		})
	}
}
