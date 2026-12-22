package placement

import (
	"strings"
	"testing"
)

func TestArchFilter(t *testing.T) {
	for _, tt := range []struct {
		name, node string
		image      []string
		pass       bool
	}{
		{"arm only image on amd64", "x86_64", []string{"arm64"}, false},
		{"multi arch image", "arm64", []string{"amd64", "arm64"}, true},
		{"kernel name", "aarch64", []string{"arm64"}, true},
		{"unknown node", "", []string{"arm64"}, true},
		{"unknown image", "amd64", nil, true},
	} {
		c := Candidate{ID: "n", Schedulable: true, Online: true, Arch: tt.node}
		e := Evaluate(c, Request{ImageArchs: tt.image})
		if e.Eligible != tt.pass {
			t.Errorf("%s: eligible %v, reason %q", tt.name, e.Eligible, e.Reason)
		}
		if !tt.pass && (!strings.Contains(e.Reason, "amd64") || !strings.Contains(e.Reason, "arm64")) {
			t.Errorf("%s: reason %q must name both CPU types", tt.name, e.Reason)
		}
	}
}
