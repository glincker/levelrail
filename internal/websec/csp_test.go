package websec

import (
	"strings"
	"testing"
)

func TestPoliciesDifferOnlyInImageSources(t *testing.T) {
	api := strings.Replace(APICSP, "https://www.gravatar.com", "https:", 1)
	if api != DashboardCSP {
		t.Fatalf("policies drifted:\n%s\n%s", APICSP, DashboardCSP)
	}
}
