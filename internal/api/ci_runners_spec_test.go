package api

import (
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ghrunner"
)

func TestCIRunnerSpecGrantsNothing(t *testing.T) {
	s := ciRunnerSpec("n", "holder", "cfg", ghrunner.Limits{Image: "i", CPUs: 2, MemoryMB: 1024, PIDs: 100, Timeout: time.Minute})
	if len(s.Volumes) != 0 || len(s.BindMounts) != 0 || len(s.CapAdd) != 0 {
		t.Fatalf("spec grants access: %+v", s)
	}
	if s.PidsLimit == 0 || s.Resources == nil || s.Resources.SwapMemoryBytes != s.Resources.MemoryBytes || s.Command[2] != "60" {
		t.Fatalf("spec is unbounded: %+v", s)
	}
}

func TestCIEgressHolderBlocksNodeAndPrivateNetworks(t *testing.T) {
	s := ciRunnerSpec("n", "holder", "cfg", ghrunner.Limits{Timeout: time.Minute})
	if s.NetworkMode != "container:holder" || s.Network != nil {
		t.Fatalf("runner is not inside the holder's network: %+v", s)
	}
	h := ciEgressHolder("h", "job-net", []string{"203.0.113.7:9000", "2001:db8::1", ""}, time.Minute)
	if h.Env["CI_BLOCK"] != "203.0.113.7" || h.Network.Name != "job-net" {
		t.Fatalf("holder: %+v", h)
	}
	for _, want := range []string{"set -e", "169.254.0.0/16", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "$CI_BLOCK", "ip6tables -P OUTPUT DROP", "touch " + ghrunner.EgressReadyMarker} {
		if !strings.Contains(h.Command[0], want) {
			t.Errorf("script lacks %q", want)
		}
	}
}
