package provision

import (
	"strings"
	"testing"
)

func TestRenderCloudInit(t *testing.T) {
	out, err := RenderCloudInit(CloudInitParams{
		ControlPlaneAddr: "cp.example.com:9443",
		JoinToken:        "njt-secret",
		CAFingerprint:    "abc123",
		NodeName:         "web-1",
		AgentName:        "acme-agent",
		DisplayName:      "Acme",
		AgentVersion:     "v1.2.3",
	})
	if err != nil {
		t.Fatalf("RenderCloudInit: %v", err)
	}
	for _, want := range []string{
		"#cloud-config",
		"APP_CONTROL_PLANE_ADDR=cp.example.com:9443",
		"APP_JOIN_TOKEN=njt-secret",
		"APP_CA_FINGERPRINT=abc123",
		"APP_NODE_NAME=web-1",
		"ghcr.io/glincker/acme-agent:1.2.3",
		"acme-agent.service",
		"chown root:root /var/lib/acme-agent-data",
		"chmod 700 /var/lib/acme-agent-data",
		"--user 0:0",
		"--security-opt no-new-privileges",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered cloud-init missing %q", want)
		}
	}
}

func TestRenderCloudInit_FallsBackToEdgeWithNoVersion(t *testing.T) {
	out, err := RenderCloudInit(CloudInitParams{
		ControlPlaneAddr: "cp.example.com:9443",
		JoinToken:        "tok",
		CAFingerprint:    "abc123",
		NodeName:         "web-1",
		AgentName:        "acme-agent",
		DisplayName:      "Acme",
	})
	if err != nil {
		t.Fatalf("RenderCloudInit: %v", err)
	}
	if !strings.Contains(out, "ghcr.io/glincker/acme-agent:edge") {
		t.Errorf("expected the edge tag, got:\n%s", out)
	}
}

func TestRenderCloudInit_FallsBackToEdgeForDevBuilds(t *testing.T) {
	out, err := RenderCloudInit(CloudInitParams{
		ControlPlaneAddr: "cp.example.com:9443",
		JoinToken:        "tok",
		CAFingerprint:    "abc123",
		NodeName:         "web-1",
		AgentName:        "acme-agent",
		DisplayName:      "Acme",
		AgentVersion:     "dev",
	})
	if err != nil {
		t.Fatalf("RenderCloudInit: %v", err)
	}
	if !strings.Contains(out, "ghcr.io/glincker/acme-agent:edge") {
		t.Errorf("expected the edge tag for a dev build, got:\n%s", out)
	}
}

func TestRenderCloudInit_CustomAgentImage(t *testing.T) {
	out, err := RenderCloudInit(CloudInitParams{
		ControlPlaneAddr: "cp.example.com:9443",
		JoinToken:        "tok",
		CAFingerprint:    "abc123",
		NodeName:         "web-1",
		AgentName:        "acme-agent",
		DisplayName:      "Acme",
		AgentImage:       "registry.internal/mirror/acme-agent:v9",
	})
	if err != nil {
		t.Fatalf("RenderCloudInit: %v", err)
	}
	if !strings.Contains(out, "registry.internal/mirror/acme-agent:v9") {
		t.Errorf("expected the custom image, got:\n%s", out)
	}
}

func TestRenderCloudInit_RejectsMissingFields(t *testing.T) {
	cases := []CloudInitParams{
		{JoinToken: "tok", NodeName: "n", AgentName: "a", DisplayName: "A"},
		{ControlPlaneAddr: "a", NodeName: "n", AgentName: "a", DisplayName: "A"},
		{ControlPlaneAddr: "a", JoinToken: "tok", AgentName: "a", DisplayName: "A"},
		{ControlPlaneAddr: "a", JoinToken: "tok", NodeName: "n", DisplayName: "A"},
		{ControlPlaneAddr: "a", JoinToken: "tok", NodeName: "n", AgentName: "a"},
	}
	for i, p := range cases {
		if _, err := RenderCloudInit(p); err == nil {
			t.Errorf("case %d: expected an error for %+v", i, p)
		}
	}
}

func TestRenderCloudInit_RejectsNewlineInjection(t *testing.T) {
	_, err := RenderCloudInit(CloudInitParams{
		ControlPlaneAddr: "cp.example.com:9443",
		JoinToken:        "tok\nmalicious: true",
		CAFingerprint:    "abc123",
		NodeName:         "n",
	})
	if err == nil {
		t.Fatal("expected an error for a newline in a field")
	}
}

func TestRenderCloudInit_MeshFlags(t *testing.T) {
	base := CloudInitParams{ControlPlaneAddr: "cp:9443", JoinToken: "tok", CAFingerprint: "abc123", NodeName: "n1", AgentName: "acme-agent", DisplayName: "Acme"}
	tests := []struct {
		name string
		mesh bool
		want bool
	}{
		{"mesh off keeps the agent unprivileged", false, false},
		{"mesh on adds tun device, NET_ADMIN and env", true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := base
			p.MeshEnabled = tc.mesh
			out, err := RenderCloudInit(p)
			if err != nil {
				t.Fatal(err)
			}
			for _, frag := range []string{"--cap-add NET_ADMIN", "--device /dev/net/tun", "APP_MESH_ENABLED=1"} {
				if got := strings.Contains(out, frag); got != tc.want {
					t.Errorf("contains %q = %v, want %v", frag, got, tc.want)
				}
			}
		})
	}
}

func TestRenderCloudInit_RequiresCAFingerprint(t *testing.T) {
	_, err := RenderCloudInit(CloudInitParams{ControlPlaneAddr: "cp:9443", JoinToken: "tok", NodeName: "n", AgentName: "a", DisplayName: "A"})
	if err == nil {
		t.Fatal("a missing CA fingerprint must be refused")
	}
}

// The mount must depend on the file existing, since systemd cannot test it in ExecStart.
func TestRenderCloudInitMountsOSReleaseOnlyWhenPresent(t *testing.T) {
	out, err := RenderCloudInit(CloudInitParams{ControlPlaneAddr: "cp:9443", JoinToken: "tok", CAFingerprint: "abc123", NodeName: "n1", AgentName: "acme-agent", DisplayName: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"test ! -f /etc/os-release || echo 'OS_RELEASE_MOUNT=-v /etc/os-release:/host/etc/os-release:ro'", " $OS_RELEASE_MOUNT "} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
