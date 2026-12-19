package selfupgrade

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/version"
)

func TestDowngradeMessage(t *testing.T) {
	tests := []struct {
		name string
		in   GuardInput
		want []string
		not  []string
	}{
		{
			name: "names the release that last ran",
			in: GuardInput{BinaryVersion: "v0.3.0", BinarySchema: 120, DBSchema: 125, DBVersion: "v0.4.1",
				Program: "levelrail", InstallerCommand: "curl -fsSL https://example.test/install.sh | sudo"},
			want: []string{"v0.3.0, schema 120", "schema 125", "last run by v0.4.1", "forward-only", "data is intact",
				"curl -fsSL https://example.test/install.sh | sudo LEVELRAIL_VERSION=v0.4.1 sh -s upgrade", "sudo levelrail restore-snapshot --list", "sudo levelrail restore-snapshot <name>", "changed since the upgrade is lost"},
		},
		{
			name: "unknown last version points at the newest release",
			in:   GuardInput{BinaryVersion: "v0.3.0", BinarySchema: 120, DBSchema: 125, Program: "levelrail", InstallerCommand: "curl | sudo"},
			want: []string{"the newest release", "curl | sudo sh -s upgrade"},
			not:  []string{"LEVELRAIL_VERSION="},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := DowngradeMessage(tt.in)
			for _, w := range tt.want {
				if !strings.Contains(msg, w) {
					t.Errorf("message lacks %q:\n%s", w, msg)
				}
			}
			for _, n := range tt.not {
				if strings.Contains(msg, n) {
					t.Errorf("message has %q:\n%s", n, msg)
				}
			}
		})
	}
}

func TestGuardPathMessage(t *testing.T) {
	stop := version.UpgradePath{Status: version.PathNeedsStop, MinFrom: "v1.0.0", Stops: []string{"v1.6.0"}, NextStop: "v1.6.0", Chain: []string{"v1.6.0", "v1.8.0"}}
	msg := PathMessage(PathInput{From: "v1.2.0", To: "v1.8.0", Path: stop, Program: "levelrail", InstallerCommand: "curl | sudo", SelfUpgrade: true})
	for _, w := range []string{"install v1.6.0 first", "LEVELRAIL_VERSION=v1.6.0 sh -s upgrade", "self-upgrade --to v1.6.0", "Offline host", "--allow-unsupported-path"} {
		if !strings.Contains(msg, w) {
			t.Errorf("message lacks %q:\n%s", w, msg)
		}
	}
	old := version.UpgradePath{Status: version.PathUnsupported, MinFrom: "v1.0.0", Stops: []string{"v1.6.0"}}
	msg = PathMessage(PathInput{From: "v0.5.0", To: "v1.8.0", Path: old, Program: "levelrail", InstallerCommand: "curl | sudo"})
	if !strings.Contains(msg, "too old") || strings.Contains(msg, "--allow-unsupported-path") {
		t.Errorf("unexpected message:\n%s", msg)
	}
	if !PathBlocked(stop) || !PathBlocked(old) || PathBlocked(version.UpgradePath{Status: version.PathDirect}) {
		t.Error("PathBlocked wrong")
	}
	// Unparseable versions must be an error so callers fail open.
	if _, err := CheckPath("dev", "v1.8.0"); err == nil {
		t.Error("expected error for dev version")
	}
}
