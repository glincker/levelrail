package compose

import (
	"strings"
	"testing"
)

const undeclaredNetworkFile = `
services:
  web:
    image: nginx:1.27
    networks:
      bakcend:
        aliases: [api]
`

func TestUndeclaredNetwork(t *testing.T) {
	for _, tc := range []struct {
		name     string
		tolerate bool
	}{{"new app is refused with the fix", false}, {"existing app warns and deploys", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := Parse([]byte(undeclaredNetworkFile))
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			f.TolerateUndeclaredNetworks = tc.tolerate
			services, _, err := ToDesiredServices("app", f)
			if !tc.tolerate {
				if err == nil || !strings.Contains(err.Error(), "not declared") || !strings.Contains(err.Error(), "networks:\n  bakcend: {}") {
					t.Fatalf("error = %v, want refusal naming the fix", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ToDesiredServices() error = %v", err)
			}
			if len(services) != 1 || (services[0].Runtime != nil && len(services[0].Runtime.Networks) != 0) {
				t.Fatalf("services = %+v, want one with the undeclared network ignored", services)
			}
			var warned bool
			for _, n := range f.Notices() {
				if n.Level == NoticeLevelWarning && strings.Contains(n.Message, "networks:\n  bakcend: {}") && strings.Contains(n.Message, "later release will refuse") {
					warned = true
				}
			}
			if !warned {
				t.Errorf("notices = %+v, want the undeclared network warning", f.Notices())
			}
		})
	}
}
