package domainreach

import "testing"

func TestDetect(t *testing.T) {
	cases := []struct {
		name string
		in   Facts
		mode Mode
		sug  Mode
	}{
		{"blocked wins", Facts{Blocked: ReasonCustomCert, Override: Tunnel}, NotApplicable, ""},
		{"override wins", Facts{Override: DNS01, ConnectorRouted: true}, DNS01, ""},
		{"tunnel is sticky", Facts{Previous: Tunnel}, Tunnel, ""},
		{"route without cert", Facts{ConnectorRouted: true}, Tunnel, ""},
		{"route with public cert only suggests", Facts{ConnectorRouted: true, PublicCert: true}, Direct, Tunnel},
		{"no evidence", Facts{}, Undetermined, ""},
		{"nat with managed zone", Facts{BehindNAT: true, ZoneManaged: true}, DNS01, ""},
		{"ports unreachable with managed zone", Facts{PortsUnreachable: true, ZoneManaged: true}, DNS01, ""},
		{"nat without zone", Facts{BehindNAT: true}, Undetermined, ""},
		{"zone without nat", Facts{ZoneManaged: true}, Undetermined, ""},
		{"nat keeps working certificate", Facts{BehindNAT: true, ZoneManaged: true, PublicCert: true}, Direct, ""},
		{"failed dns01 falls back", Facts{Previous: DNS01, DNS01Failed: true, BehindNAT: true, ZoneManaged: true}, Direct, ""},
		{"failed renewal keeps dns01", Facts{Previous: DNS01, DNS01Failed: true, PublicCert: true}, DNS01, ""},
		{"failed dns01 is not picked again", Facts{Previous: Direct, PreviousReason: ReasonDNS01Failed, BehindNAT: true, ZoneManaged: true}, Direct, ""},
		{"dns01 is sticky after issuance", Facts{Previous: DNS01, PublicCert: true}, DNS01, ""},
	}
	for _, c := range cases {
		if got := Detect(c.in); got.Mode != c.mode || got.Suggestion != c.sug {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
	if !Covers([]string{"*.example.com"}, "App.example.com") || Covers([]string{"*.example.com"}, "a.b.example.com") {
		t.Error("wildcard coverage is one label")
	}
}
