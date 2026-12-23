package registrypin

import (
	"strings"
	"testing"
)

const testDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestPinAgent(t *testing.T) {
	t.Setenv(AgentDigestEnv, testDigest)
	cases := map[string]string{
		"ghcr.io/glincker/agent:1.2.3":             "ghcr.io/glincker/agent:1.2.3@" + testDigest,
		"m.example.io/ghcr.io/glincker/agent:edge": "m.example.io/ghcr.io/glincker/agent:edge@" + testDigest,
		"registry.example.com/me/agent:1.2.3":      "registry.example.com/me/agent:1.2.3",
		"ghcr.io/glincker/agent@" + testDigest:     "ghcr.io/glincker/agent@" + testDigest,
	}
	for in, want := range cases {
		if got := PinAgent(in, "agent"); got != want {
			t.Errorf("PinAgent(%q) = %q, want %q", in, got, want)
		}
	}
	t.Setenv(AgentDigestEnv, "sha256:short")
	if got := PinAgent("ghcr.io/glincker/agent:1.2.3", "agent"); got != "ghcr.io/glincker/agent:1.2.3" {
		t.Errorf("malformed digest must fall back to the tag, got %q", got)
	}
}

func TestRefKeepsTagWithoutVerifiedDigest(t *testing.T) {
	if got := Ref("alpine:3.20", ""); got != "alpine:3.20" {
		t.Errorf("Ref with no digest = %q", got)
	}
	if got := Ref("alpine:3.20", testDigest); got != "alpine:3.20@"+testDigest {
		t.Errorf("Ref with digest = %q", got)
	}
}

func TestHelperRefsArePinned(t *testing.T) {
	if u := UnpinnedHelpers(); len(u) != 0 {
		t.Fatalf("helper images without a digest: %v", u)
	}
	for _, ref := range []string{Alpine, Registry, Netshoot} {
		if !strings.Contains(ref, ":") || !strings.Contains(ref, "@sha256:") {
			t.Errorf("helper ref %q must be image:tag@sha256:digest", ref)
		}
	}
}
