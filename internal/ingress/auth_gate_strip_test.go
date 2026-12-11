package ingress

import (
	"regexp"
	"testing"
)

func TestStripGateCookies(t *testing.T) {
	ops := stripGateCookies().Request.Replace["Cookie"]
	for in, want := range map[string]string{
		"gate_session=a":                          "",
		"gate_guest=a":                            "",
		"__Host-gate_guest=a; sid=1":              "sid=1",
		"a=1; gate_guest=x; b=2":                  "a=1; b=2",
		"__Host-gate_session=a; sid=1":            "sid=1",
		"sid=1; __Host-gate_state=b":              "sid=1",
		"a=1; gate_session=x; gate_state=y; b=2":  "a=1; b=2",
		"gate_session=x;gate_session=y;a=1":       "a=1",
		"my_gate_session=1; gate_sessions=2; a=3": "my_gate_session=1; gate_sessions=2; a=3",
	} {
		got := in
		for _, op := range ops {
			got = regexp.MustCompile(op.SearchRegexp).ReplaceAllString(got, op.Replace)
		}
		if got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}
