package nodepreflight

import (
	"strings"
	"testing"
	"time"
)

// A Windows node is supported with limits (ADR 093): it must not fail the
// architecture check, and its fixes must be commands that work on Windows.
func TestWindowsNodeChecks(t *testing.T) {
	cfg := ConfigFromEnv(func(string) (string, bool) { return "", false })
	now := time.Unix(1_000_000, 0)
	f := Facts{OS: "windows", Arch: "amd64", AgentTime: now.Add(-20 * time.Second), MeshPortBindable: false,
		DockerError: "open //./pipe/docker_engine: The system cannot find the file specified."}
	byID := map[string]Check{}
	for _, c := range Evaluate(f, now, cfg) {
		byID[c.ID] = c
	}
	tests := []struct {
		id, status, mention string
	}{
		{CheckArchitecture, StatusWarn, "supported with limits"},
		{CheckDocker, StatusFail, "Docker Desktop"},
		{CheckWireGuard, StatusUnknown, "not available on Windows"},
		{CheckFirewall, StatusUnknown, "Windows Defender Firewall"},
		{CheckMeshPort, StatusWarn, "netstat"},
		{CheckClock, StatusWarn, "w32tm"},
	}
	for _, tt := range tests {
		c := byID[tt.id]
		text := c.Detail + " " + c.Fix + " " + c.FixCommand
		if c.Status != tt.status || !strings.Contains(text, tt.mention) {
			t.Errorf("%s = %s %q, want %s mentioning %q", tt.id, c.Status, text, tt.status, tt.mention)
		}
		for _, linuxOnly := range []string{"sudo", "modprobe", "systemctl", "/var/run/docker.sock"} {
			if strings.Contains(c.FixCommand, linuxOnly) {
				t.Errorf("%s fix command %q is Linux only", tt.id, c.FixCommand)
			}
		}
	}

	f.OS, f.Arch = "darwin", "arm64"
	if c := Evaluate(f, now, cfg)[2]; c.ID != CheckArchitecture || c.Status != StatusFail {
		t.Errorf("macOS node architecture = %+v, want fail", c)
	}
}
