package telemetry

import (
	"strings"
	"testing"
)

func TestRedactLineKeepsAuthProse(t *testing.T) {
	for _, s := range []string{"no basic auth credentials", "Basic authentication required"} {
		if got := RedactLine(s); got != s {
			t.Errorf("RedactLine(%q) = %q", s, got)
		}
	}
	if got := RedactLine("Basic dXNlcjpwYXNz"); strings.Contains(got, "dXNlcjpwYXNz") {
		t.Errorf("credential not masked: %q", got)
	}
}
