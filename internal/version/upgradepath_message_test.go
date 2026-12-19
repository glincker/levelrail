package version

import (
	"strings"
	"testing"
)

func TestGuardPathMessage(t *testing.T) {
	stop := UpgradePath{Status: PathNeedsStop, MinFrom: "v1.0.0", Stops: []string{"v1.6.0"}, NextStop: "v1.6.0", Chain: []string{"v1.6.0", "v1.8.0"}}
	msg := PathMessage(PathInput{From: "v1.2.0", To: "v1.8.0", Path: stop, Program: "levelrail", InstallerCommand: "curl | sudo", SelfUpgrade: true})
	for _, w := range []string{"install v1.6.0 first", "LEVELRAIL_VERSION=v1.6.0 sh -s upgrade", "self-upgrade --to v1.6.0", "Offline host"} {
		if !strings.Contains(msg, w) {
			t.Errorf("message lacks %q:\n%s", w, msg)
		}
	}
	old := UpgradePath{Status: PathUnsupported, MinFrom: "v1.0.0", Stops: []string{"v1.6.0"}}
	msg = PathMessage(PathInput{From: "v0.5.0", To: "v1.8.0", Path: old, Program: "levelrail", InstallerCommand: "curl | sudo"})
	if !strings.Contains(msg, "too old") || strings.Contains(msg, "allow-unsupported") {
		t.Errorf("unexpected message:\n%s", msg)
	}
	if !PathBlocked(stop) || !PathBlocked(old) || PathBlocked(UpgradePath{Status: PathDirect}) {
		t.Error("PathBlocked wrong")
	}
	// Unparseable versions must be an error so callers fail open.
	if _, err := CheckPath("dev", "v1.8.0"); err == nil {
		t.Error("expected error for dev version")
	}
}
