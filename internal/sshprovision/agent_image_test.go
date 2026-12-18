package sshprovision

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/registrypin"
)

func TestAgentImageKeepsForeignRefs(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	t.Setenv(registrypin.AgentDigestEnv, digest)
	if got := testNames.agentImage(""); got != testNames.defaultImage()+"@"+digest {
		t.Fatalf("default image = %q, want it pinned", got)
	}
	override := "registry.example.com/custom/agent:v1"
	if got := testNames.agentImage(override); got != override {
		t.Fatalf("override = %q, want it unchanged", got)
	}
}

func TestAgentImagePinsAPIChosenImage(t *testing.T) {
	// The API always passes the (possibly mirrored) default as AgentImage.
	chosen := testNames.defaultImage()
	t.Setenv(registrypin.AgentDigestEnv, "")
	if got := testNames.agentImage(chosen); got != chosen {
		t.Fatalf("no digest: image = %q, want the plain tag", got)
	}
	digest := "sha256:" + strings.Repeat("b", 64)
	t.Setenv(registrypin.AgentDigestEnv, digest)
	if got := testNames.agentImage(chosen); got != chosen+"@"+digest {
		t.Fatalf("with digest: image = %q, want it pinned", got)
	}
}
