package cloudflaretunnel

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tunnelpeer"
)

type peerStore struct{ enabled bool }

func (s peerStore) GetCloudflareTunnelSettings(context.Context) (store.CloudflareTunnelSettings, error) {
	return store.CloudflareTunnelSettings{Enabled: s.enabled}, nil
}

type peerRuntime struct {
	docker.Runtime
	state *docker.ContainerState
}

func (r peerRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return r.state, nil
}

func TestConnectorAddrs(t *testing.T) {
	ours := map[string]string{roleLabelKey: roleLabelValue}
	edge := []docker.ContainerNetwork{{Name: NetworkName(""), IPAddress: "10.88.0.2"}}
	bridge := docker.ContainerNetwork{Name: "bridge", IPAddress: "172.17.0.5"}
	for _, tc := range []struct {
		name    string
		enabled bool
		state   docker.ContainerState
		want    int
	}{
		{"running", true, docker.ContainerState{Running: true, Labels: ours, Networks: edge}, 1},
		{"tunnel off", false, docker.ContainerState{Running: true, Labels: ours, Networks: edge}, 0},
		{"stopped", true, docker.ContainerState{Labels: ours, Networks: edge}, 0},
		{"not ours", true, docker.ContainerState{Running: true, Networks: edge}, 0},
		{"default bridge only", true, docker.ContainerState{Running: true, Labels: ours, Networks: []docker.ContainerNetwork{bridge}}, 0},
		{"also on the default bridge", true, docker.ContainerState{Running: true, Labels: ours, Networks: append([]docker.ContainerNetwork{bridge}, edge...)}, 0},
		{"host network", true, docker.ContainerState{Running: true, Labels: ours, Networks: []docker.ContainerNetwork{{Name: "host"}}}, 0},
	} {
		c := New(peerStore{tc.enabled}, nil, peerRuntime{state: &tc.state})
		got, err := c.connectorAddrs(context.Background())
		if err != nil || len(got) != tc.want {
			t.Errorf("%s: got %v, %v; want %d addresses", tc.name, got, err, tc.want)
		}
	}
}

func TestReconcileMovesConnectorToItsNetwork(t *testing.T) {
	t.Cleanup(tunnelpeer.Disable)
	rt := newFakeRuntime()
	rt.seed(imageRef(), true)
	rt.containers["acme-cloudflared"].Networks = []docker.ContainerNetwork{{Name: "bridge", IPAddress: "172.17.0.5"}}
	c := New(&fakeStore{settings: store.CloudflareTunnelSettings{Enabled: true}},
		&fakeTokens{value: "tok", set: true}, rt, WithContainerPrefix("acme"))
	for range 2 {
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	spec := rt.lastCreateSpec
	if rt.createCalls != 1 || spec.NetworkMode != "acme-cloudflared-edge" || !spec.ReservedNetwork {
		t.Errorf("creates=%d mode=%q reserved=%v", rt.createCalls, spec.NetworkMode, spec.ReservedNetwork)
	}
	if len(spec.ExtraHosts) != 1 || spec.ExtraHosts[0] != hostGatewayEntry {
		t.Errorf("extra hosts = %v", spec.ExtraHosts)
	}
	visitor := func(peer string) bool {
		_, ok := tunnelpeer.Visitor(context.Background(), peer+":1", []string{"203.0.113.9"})
		return ok
	}
	if !visitor("10.88.0.2") || visitor("172.17.0.5") {
		t.Error("only the address on the connector network may be trusted")
	}
}
