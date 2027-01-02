package application

import (
	"context"
	"slices"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// healthPorts lists the container ports desired's probes dial that nothing else
// publishes. A service with no port of its own publishes none, so a health port
// can never become the port traffic is routed to.
func healthPorts(desired *store.DesiredService) []int {
	// ref: 89762e2ff8c0
	if desired.Port == 0 || desired.Health == nil {
		return nil
	}
	var out []int
	for _, p := range []*store.ServiceProbe{desired.Health.Readiness, desired.Health.Liveness, desired.Health.Startup} {
		if p == nil || !p.NeedsPort() || p.Port == 0 || p.Port == desired.Port || slices.Contains(out, p.Port) {
			continue
		}
		published := slices.ContainsFunc(desired.PublishedPorts, func(pp store.PublishedPort) bool {
			return pp.ContainerPort == p.Port && pp.EffectiveProtocol() == store.PortProtocolTCP
		})
		if !published {
			out = append(out, p.Port)
		}
	}
	return out
}

// AppBinding is the first published binding that is not there only for a health
// check, for callers that report or dial the app itself.
func AppBinding(ports []docker.PortBinding, desired *store.DesiredService) (docker.PortBinding, bool) {
	health := healthPorts(desired)
	for _, p := range ports {
		if !slices.Contains(health, p.ContainerPort) {
			return p, true
		}
	}
	return docker.PortBinding{}, false
}

// healthPortBindings publishes each health port on an ephemeral loopback port,
// whatever the app's own exposure: only the platform dials it.
func healthPortBindings(desired *store.DesiredService) []docker.PortBinding {
	var out []docker.PortBinding
	for _, port := range healthPorts(desired) {
		out = append(out, docker.PortBinding{ContainerPort: port, HostIP: "127.0.0.1"})
	}
	return out
}

// healthPortUnpublished reports a health port the container was created without.
func healthPortUnpublished(ports []docker.PortBinding, desired *store.DesiredService) bool {
	return slices.ContainsFunc(healthPorts(desired), func(port int) bool {
		_, ok := docker.PrimaryPort(ports, port)
		return !ok
	})
}

// applyHealthMeshBind moves the health bindings of a remote service to its mesh
// address, the only way the control plane reaches them.
func (c *Controller) applyHealthMeshBind(ctx context.Context, desired *store.DesiredService, spec *docker.ContainerSpec) {
	ports := healthPorts(desired)
	if len(ports) == 0 {
		return
	}
	ip, ok := c.meshAddress(ctx, desired)
	if !ok {
		return
	}
	for i, b := range spec.Ports {
		if bindingProtocol(b) == store.PortProtocolTCP && slices.Contains(ports, b.ContainerPort) {
			spec.Ports[i].HostIP = ip
		}
	}
}

// healthMeshBindStale is meshBindStale for the health bindings.
func (c *Controller) healthMeshBindStale(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) bool {
	ports := healthPorts(desired)
	if len(ports) == 0 {
		return false
	}
	ip, ok := c.meshAddress(ctx, desired)
	if !ok {
		return false
	}
	return slices.ContainsFunc(state.Ports, func(b docker.PortBinding) bool {
		return bindingProtocol(b) == store.PortProtocolTCP && slices.Contains(ports, b.ContainerPort) && b.HostIP != ip
	})
}
