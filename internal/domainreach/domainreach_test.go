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
