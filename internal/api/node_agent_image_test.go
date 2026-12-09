package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/version"
)

func TestSSHProvisionAgentImageDropsV(t *testing.T) {
	old := version.Version
	t.Cleanup(func() { version.Version = old })
	version.Version = "v1.7.0"
	if got, want := sshProvisionAgentImage("levelrail-agent"), "ghcr.io/glincker/levelrail-agent:1.7.0"; got != want {
		t.Fatalf("image = %q, want %q", got, want)
	}
}
