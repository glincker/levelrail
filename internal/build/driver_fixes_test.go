package build

import (
	"strings"
	"testing"
)

func TestStepCounterCountsHitCacheState(t *testing.T) {
	var s stepCounter
	s.observe(ProgressEvent{Step: "Install", Completed: true, CacheState: CacheStateHit})
	s.observe(ProgressEvent{Step: "Build", Completed: true, CacheState: CacheStateMiss})
	if s.cached != 1 || s.total() != 2 {
		t.Fatalf("cached %d total %d", s.cached, s.total())
	}
}

func TestStepCounterBuildKitCachedFlagUnchanged(t *testing.T) {
	var s stepCounter
	s.observe(ProgressEvent{Step: "a", Completed: true, Cached: true})
	s.observe(ProgressEvent{Step: "b", Completed: true})
	if s.cached != 1 || s.total() != 2 {
		t.Fatalf("cached %d total %d", s.cached, s.total())
	}
}

func TestNoNodeReasonSaysControlPlaneIsTheBuildHost(t *testing.T) {
	d := ChooseBuildNode(nil, Query{}, Policy{})
	if !strings.Contains(d.Reason, "control plane is the build host") || strings.Contains(d.Reason, "no build node is registered") {
		t.Fatalf("reason %q", d.Reason)
	}
}
