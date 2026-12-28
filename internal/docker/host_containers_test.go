package docker

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"

	"github.com/glincker/levelrail/internal/spec"
)

func TestHostFromInspectKeepsNoValues(t *testing.T) {
	resp := container.InspectResponse{
		ID: "abc", Name: "/web",
		HostConfig: &container.HostConfig{
			RestartPolicy: container.RestartPolicy{Name: "on-failure", MaximumRetryCount: 3},
			PortBindings:  network.PortMap{network.MustParsePort("80/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "18000"}}},
		},
		Config: &container.Config{
			Image: "nginx:1", Env: []string{"API_TOKEN=value-one", "MODE=value-two"}, Cmd: []string{"value-three"},
			ExposedPorts: network.PortSet{network.MustParsePort("80/tcp"): {}, network.MustParsePort("443/tcp"): {}},
			Labels:       map[string]string{composeProjectLabel: "shop", "custom": "value-four"},
		},
		Mounts: []container.MountPoint{{Type: mount.TypeVolume, Name: "data", Destination: "/data", RW: true}},
	}
	h := hostFromInspect(context.Background(), resp, "me", func(name, _ string) bool { return strings.Contains(name, "TOKEN") })
	if strings.Contains(fmt.Sprintf("%+v", h), "value-") {
		t.Fatalf("a value leaked: %+v", h)
	}
	if h.Name != "web" || h.ComposeProject != "shop" || h.RestartMaxRetries != 3 || h.ManagedBy != ManagedNo {
		t.Fatalf("unexpected: %+v", h)
	}
	if len(h.Ports) != 2 || h.Ports[0].HostPort != 18000 || h.Ports[1].HostPort != 0 {
		t.Fatalf("ports: %+v", h.Ports)
	}
	if len(h.Env) != 2 || !h.Env[0].Secret || h.Env[1].Secret {
		t.Fatalf("env: %+v", h.Env)
	}
}

func TestHostManagedBy(t *testing.T) {
	for want, labels := range map[string]map[string]string{
		ManagedThisInstance:  {spec.InstanceLabelKey: "me"},
		ManagedOtherInstance: {spec.InstanceLabelKey: "them"},
		ManagedPlatform:      {"levelrail.volume.app": "x"},
		ManagedNo:            {"com.docker.compose.project": "x"},
	} {
		if got := managedBy(labels, "me"); got != want {
			t.Errorf("managedBy(%v) = %q, want %q", labels, got, want)
		}
	}
}
