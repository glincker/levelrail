package cloudflaretunnel

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestHealthKeepsRefusedTokenUntilConfigChanges(t *testing.T) {
	rt := &fakeRuntime{containers: map[string]*docker.ContainerState{}, notReady: true,
		logs: `ERR Register tunnel error from server side error="Unauthorized: Tunnel credentials rejected"`}
	c := New(&fakeStore{}, nil, rt)
	state := &docker.ContainerState{Name: "refused-cloudflared", Running: true, Labels: map[string]string{configLabelKey: "a"}}
	reason := func() string { return c.health(context.Background(), state, true).Conditions[0].Reason }

	if got := reason(); got != "BadToken" {
		t.Fatalf("reason = %q, want BadToken on the first pass", got)
	}
	rt.logs = "INF Retrying connection"
	if got := reason(); got != "BadToken" {
		t.Fatalf("reason = %q, want the refusal to stick", got)
	}
	state.Labels[configLabelKey] = "b"
	if got := reason(); got != ReasonConnecting {
		t.Fatalf("reason = %q, want Connecting for a new config", got)
	}
}
