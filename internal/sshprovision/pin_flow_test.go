package sshprovision

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/registrypin"
)

// The pin must reach the unit file written on the host, not only agentImage.
func TestProvisionWritesPinnedAgentImage(t *testing.T) {
	digest := "sha256:" + strings.Repeat("c", 64)
	t.Setenv(registrypin.AgentDigestEnv, digest)
	addr, host := newFakeHost(t, "s3cret", nil)
	h, p := hostPort(t, addr)

	params := testParams()
	params.AgentImage = "ghcr.io/glincker/acme-agent:edge"
	_, err := New("acme-agent", "Acme").Provision(context.Background(), Credentials{
		Host: h, Port: p, Username: "root", Auth: AuthPassword, Password: "s3cret",
		HostKeyFingerprint: host.fingerprint,
	}, params, func(Event) {})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if want := "docker pull ghcr.io/glincker/acme-agent@" + digest; !strings.Contains(host.unitFileContent(), want) {
		t.Fatalf("unit file does not pull by digest %q: %q", want, host.unitFileContent())
	}
}
