package nodefailure

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// A Windows node is often a desktop that sleeps: its apps wait out the
// longer default, a Linux node's do not, and a per-node override wins over both.
func TestWindowsNodesGetTheLongerDefaultGrace(t *testing.T) {
	seen := time.Unix(1000, 0)
	tests := []struct {
		name           string
		os             string
		overrideSecs   int
		silent         time.Duration
		wantReschedule bool
	}{
		{name: "linux past default grace", os: "linux", silent: 10 * time.Minute, wantReschedule: true},
		{name: "windows inside windows grace", os: "windows", silent: 10 * time.Minute, wantReschedule: false},
		{name: "windows past windows grace", os: "windows", silent: 31 * time.Minute, wantReschedule: true},
		{name: "windows with a shorter per-node override", os: "windows", overrideSecs: 120, silent: 10 * time.Minute, wantReschedule: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, fs, fe, now := setup(seen, store.NodeFailureModeAuto)
			c.cfg.Grace, c.cfg.WindowsGrace = 5*time.Minute, 30*time.Minute
			fs.nodes["n1"].AgentOS = tt.os
			fs.policy.GraceSeconds = tt.overrideSecs
			*now = seen.Add(tt.silent)
			c.Tick(context.Background())
			if moved := fe.placed["web"] != "n1"; moved != tt.wantReschedule {
				t.Fatalf("stateless app moved = %v, want %v (placed on %q)", moved, tt.wantReschedule, fe.placed["web"])
			}
		})
	}
}

func TestConfigFromEnvWindowsGrace(t *testing.T) {
	env := map[string]string{"APP_NODE_FAILURE_GRACE_WINDOWS": "2h"}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	if got := ConfigFromEnv(lookup).WindowsGrace; got != 2*time.Hour {
		t.Fatalf("WindowsGrace = %s, want 2h", got)
	}
	if got := ConfigFromEnv(func(string) (string, bool) { return "", false }).WindowsGrace; got != 30*time.Minute {
		t.Fatalf("default WindowsGrace = %s, want 30m", got)
	}
}
