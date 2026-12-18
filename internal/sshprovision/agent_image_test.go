package sshprovision

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/registrypin"
)

func TestAgentImagePinsOnlyTheDefault(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	t.Setenv(registrypin.AgentDigestEnv, digest)
	if got := testNames.agentImage(""); got != testNames.defaultImage()+"@"+digest {
		t.Fatalf("default image = %q, want it pinned", got)
	}
	override := "ghcr.io/glincker/" + testNames.name + ":v1"
	if got := testNames.agentImage(override); got != override {
		t.Fatalf("override = %q, want it unchanged", got)
	}
}
