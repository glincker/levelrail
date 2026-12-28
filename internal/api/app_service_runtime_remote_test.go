package api

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestServiceRuntimeResponseNotApplied(t *testing.T) {
	rt := &Router{localNodeID: "hub"}
	opts := &spec.RuntimeOptions{StopSignal: "SIGINT", TTY: true, CPUShares: 512, PidsLimit: 10}
	for _, tc := range []struct {
		node string
		want []string
	}{
		{"", nil},
		{"hub", nil},
		{"worker", []string{"cpu_shares", "stop_signal", "tty"}},
	} {
		got := rt.serviceRuntimeResponse(&store.DesiredService{NodeID: tc.node, Runtime: opts}, "web", "web").NotApplied
		if !slices.Equal(got, tc.want) {
			t.Errorf("node %q: not_applied = %v, want %v", tc.node, got, tc.want)
		}
	}
}
