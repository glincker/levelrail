package ingress

import (
	"strings"
	"testing"
)

func TestCorazaWAFExclusionsFollowTheRuleSet(t *testing.T) {
	if d := NewCorazaWAFHandler(true).Directives; strings.Contains(d, "SecRuleRemoveById") {
		t.Errorf("no exclusions, got %q", d)
	}
	d := NewCorazaWAFHandler(true, 920350, 942100).Directives
	at := strings.Index(d, "SecRuleRemoveById 920350 942100")
	if at < 0 || at < strings.Index(d, "@owasp_crs") {
		t.Errorf("directives = %q", d)
	}
}
