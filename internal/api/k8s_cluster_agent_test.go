package api

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/agent"
)

type fakeRelay struct {
	connected map[string]bool
	opened    []string
}

func (f *fakeRelay) OpenK8sTunnel(_ context.Context, id string) (*agent.TunnelConn, error) {
	f.opened = append(f.opened, id)
	return nil, agent.ErrTunnelUnsupported
}
func (f *fakeRelay) NodeConnected(id string) bool     { return f.connected[id] }
func (f *fakeRelay) NodeCapabilities(string) []string { return nil }

func TestK8sRelayDialOnlyStoredNode(t *testing.T) {
	f := &fakeRelay{connected: map[string]bool{"node-a": true, "node-b": true}}
	if _, err := k8sRelayDial(f, "")(t.Context()); !errors.Is(err, errK8sAgentPending) {
		t.Fatalf("pending: %v", err)
	}
	if _, err := k8sRelayDial(f, "node-c")(t.Context()); !errors.Is(err, errK8sAgentOffline) {
		t.Fatalf("offline: %v", err)
	}
	_, _ = k8sRelayDial(f, "node-a")(t.Context())
	if len(f.opened) != 1 || f.opened[0] != "node-a" {
		t.Fatalf("opened %v, want only node-a", f.opened)
	}
}

func TestK8sRelayClass(t *testing.T) {
	cases := map[string]error{"ok": nil, "pending": errK8sAgentPending, "agent_offline": errK8sAgentOffline, "agent_unsupported": agent.ErrAgentLacksCapability}
	for want, err := range cases {
		if got := k8sRelayClass(err); got != want {
			t.Errorf("%v: got %s want %s", err, got, want)
		}
	}
}
