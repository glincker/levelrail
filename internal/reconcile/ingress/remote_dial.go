package ingress

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strconv"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// WithMeshPaths lets the controller route to services placed on remote
// nodes through the WireGuard mesh. Needs WithNodeUpstreams for the remote
// node's runtime. Without it, remote services stay unrouted.
func WithMeshPaths(r meshpath.Resolver) Option {
	return func(c *Controller) { c.meshPaths = r }
}

// dialForRemoteService resolves the mesh dial address for a service placed
// on another node. A non-empty why means an operator must act and is
// reported in the CrossNodeIngress condition; empty why is a transient
// "no ready backend yet", the same silent skip as a local mid-deploy.
func (c *Controller) dialForRemoteService(ctx context.Context, svc store.DesiredService, targetReady bool) (dial, why string, ok bool) {
	if c.meshPaths == nil {
		if d, used := c.agentTunnelDial(ctx, svc, targetReady); used {
			return d, "", d != ""
		}
		return "", c.tunnelBlockWhy(svc.NodeID, "mesh networking is off on this control plane: set APP_MESH_ENABLED=1 and restart it", true), false
	}
	path, err := c.meshPaths.Path(ctx, svc.NodeID)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: resolving mesh path failed, keeping the last known backend",
			slog.String("service", svc.Name), slog.String("node", svc.NodeID), slog.String("error", err.Error()))
		return c.lastRemoteDial(svc)
	}
	if !path.Usable {
		if d, used := c.agentTunnelDial(ctx, svc, targetReady); used {
			return d, "", d != ""
		}
		return "", c.tunnelBlockWhy(svc.NodeID, path.Reason, path.NoMesh), false
	}
	if c.nodeUpstreams == nil {
		return "", "", false
	}
	rt, _, err := c.nodeUpstreams.UpstreamHost(ctx, svc.NodeID)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: resolving remote node runtime failed, keeping the last known backend",
			slog.String("service", svc.Name), slog.String("node", svc.NodeID), slog.String("error", err.Error()))
		return c.lastRemoteDial(svc)
	}

	target := application.ContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce)
	state, inspectErr := rt.InspectByName(ctx, target)
	if inspectErr != nil {
		c.logger.WarnContext(ctx, "ingress: inspecting remote service container failed, keeping the last known backend",
			slog.String("service", svc.Name), slog.String("container", target), slog.String("error", inspectErr.Error()))
	} else if primary, ok := primaryOf(state, svc.Port); ok {
		d, reason := meshDial(primary, path.Address)
		if reason != "" {
			return "", reason, false
		}
		if targetReady {
			return c.rememberRemoteDial(svc, d), "", true
		}
	}

	containers, err := rt.ListByPrefix(ctx, svc.Name+"-")
	if err != nil {
		return c.lastRemoteDial(svc)
	}
	if best := newestRunningPorted(containers, target, svc.Port); best != nil {
		primary, _ := docker.PrimaryPort(best.Ports, svc.Port)
		if d, reason := meshDial(primary, path.Address); reason == "" {
			return c.rememberRemoteDial(svc, d), "", true
		}
	}
	// The node answered and nothing runs, so an old address may now be another app's.
	return "", "", false
}

// remoteDialKey keeps remote backends apart from local ones and per node, so
// an app that moved never inherits the address it had on its old node.
func remoteDialKey(svc store.DesiredService) string {
	return "remote\x00" + svc.NodeID + "\x00" + svc.Name
}

func (c *Controller) rememberRemoteDial(svc store.DesiredService, dial string) string {
	c.lastDial.Store(remoteDialKey(svc), dial)
	return dial
}

// lastRemoteDial keeps a route serving while its node is slow to answer, as
// dialForService does for local apps; a removed app has no desired row, so
// its entry is never read again.
func (c *Controller) lastRemoteDial(svc store.DesiredService) (dial, why string, ok bool) {
	if v, found := c.lastDial.Load(remoteDialKey(svc)); found {
		return v.(string), "", true //nolint:errcheck,forcetypeassert // only strings are stored
	}
	return "", "", false
}

// meshDial returns host:port on the node's mesh address, or a reason when
// the port is not published where the mesh can reach it. Loopback binds
// are recreated by the application controller once the path is up.
func meshDial(p docker.PortBinding, meshAddr string) (dial, why string) {
	ip := net.ParseIP(p.HostIP)
	switch {
	case ip != nil && ip.IsLoopback():
		return "", "the container publishes its port on loopback only, the app controller republishes it on the mesh address on its next pass"
	case ip != nil && !ip.IsUnspecified() && p.HostIP != meshAddr:
		return "", fmt.Sprintf("the container publishes its port on %s, which is not the node's mesh address %s: set bind_address to private or public", p.HostIP, meshAddr)
	}
	return net.JoinHostPort(meshAddr, strconv.Itoa(p.HostPort)), ""
}

func newestRunningPorted(containers []docker.ContainerState, exclude string, port int) *docker.ContainerState {
	var best *docker.ContainerState
	for i := range containers {
		cs := &containers[i]
		if _, ported := docker.PrimaryPort(cs.Ports, port); cs.Name == exclude || !cs.Running || !ported {
			continue
		}
		if best == nil || cs.Created.After(best.Created) {
			best = cs
		}
	}
	return best
}

func primaryOf(state *docker.ContainerState, port int) (docker.PortBinding, bool) {
	if state == nil || !state.Running {
		return docker.PortBinding{}, false
	}
	return docker.PrimaryPort(state.Ports, port)
}
