package localmode

import (
	"strings"
	"testing"
)

func TestExplainPull(t *testing.T) {
	for msg, want := range map[string]string{
		`error getting credentials - err: exec: "docker-credential-desktop": not found`: "sign-in helper",
		`Get "https://ghcr.io/v2/": tls: failed to verify certificate: x509: unknown`:   "certificate",
		`toomanyrequests: You have reached your pull rate limit`:                        "limits",
		`dial tcp: lookup ghcr.io: no such host`:                                        "look up",
		`write /var/lib/docker/x: no space left on device`:                              "disk is full",
		`Error: initializing source: reading manifest 9.9.9: manifest unknown`:          "not published",
	} {
		if got := ExplainPull(msg); !strings.Contains(got, want) || !strings.HasSuffix(got, msg) {
			t.Errorf("ExplainPull(%q) = %q", msg, got)
		}
	}
	if got := ExplainPull("something new"); got != "something new" {
		t.Errorf("unknown message changed: %q", got)
	}
}
