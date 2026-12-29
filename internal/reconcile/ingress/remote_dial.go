package ingress

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/loadbalancer"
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
		c.remoteDials.forget(svc.Name)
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
		c.remoteDials.forget(svc.Name)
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
	withheldDial := ""
	state, inspectErr := rt.InspectByName(ctx, target)
	if inspectErr != nil {
		c.logger.WarnContext(ctx, "ingress: inspecting remote service container failed, keeping the last known backend",
			slog.String("service", svc.Name), slog.String("container", target), slog.String("error", inspectErr.Error()))
	} else if primary, ok := primaryOf(state, svc.Port); ok {
		d, reason := meshDial(primary, path.Address)
		if reason != "" {
			c.remoteDials.forget(svc.Name)
			return "", reason, false
		}
		if targetReady {
			if !c.nameWithheld(ctx, rt, svc, state) {
				return c.rememberRemoteDial(svc, d), "", true
			}
			withheldDial = d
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
	if withheldDial != "" {
		return c.rememberRemoteDial(svc, withheldDial), "", true
	}
	// The node answered and nothing runs, so an old address may now be another app's.
	c.remoteDials.forget(svc.Name)
	return "", "", false
}

// RemoteDials holds each app's last backend, remote and local apart; share one
// across passes, because a Controller is rebuilt on every pass.
type RemoteDials struct {
	m     sync.Map
	local sync.Map
	pools sync.Map
	// streams is keyed "service/containerPort".
	streams sync.Map
	maxAge  func() time.Duration
}

// NewRemoteDials returns an empty RemoteDials; maxAge limits how long an
// address is reused, and nil means no limit.
func NewRemoteDials(maxAge func() time.Duration) *RemoteDials { return &RemoteDials{maxAge: maxAge} }

// remoteDial records which container an address belonged to, so a redeploy,
// restart or port change never reuses it.
type remoteDial struct {
	node, target, addr string
	port               int
	at                 time.Time
	pool               []loadbalancer.UpstreamObservation
}

func containerTarget(svc store.DesiredService) string {
	return application.ContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce)
}

// WithRemoteDials keeps remote backends in d instead of this Controller alone.
func WithRemoteDials(d *RemoteDials) Option {
	return func(c *Controller) { c.remoteDials = d }
}

func (d *RemoteDials) forget(name string) { d.m.Delete(name) }

func (d *RemoteDials) forgetLocal(name string) { d.local.Delete(name) }

func (d *RemoteDials) forgetPool(name string) { d.pools.Delete(name) }

// keep drops deleted, suspended and moved apps, whose old port may be reused.
func (d *RemoteDials) keep(services []store.DesiredService) {
	nodes := make(map[string]string, len(services))
	for _, svc := range services {
		if !svc.Suspended {
			nodes[svc.Name] = svc.NodeID
		}
	}
	for _, m := range []*sync.Map{&d.m, &d.local, &d.pools, &d.streams} {
		m.Range(func(k, v any) bool {
			key, _ := k.(string)
			name, _, _ := strings.Cut(key, "/")
			// A local app's node is empty, so a missing name must not read as a match.
			node, listed := nodes[name]
			if got, ok := v.(remoteDial); !ok || !listed || node != got.node {
				m.Delete(k)
			}
			return true
		})
	}
}

func (c *Controller) rememberRemoteDial(svc store.DesiredService, dial string) string {
	c.remoteDials.m.Store(svc.Name, remoteDial{node: svc.NodeID, target: containerTarget(svc), port: svc.Port, addr: dial, at: time.Now()})
	return dial
}

// lastRemoteDial keeps a route serving while its node is slow to answer.
func (c *Controller) lastRemoteDial(svc store.DesiredService) (dial, why string, ok bool) {
	dial, ok = c.remoteDials.saved(&c.remoteDials.m, svc)
	return dial, "", ok
}

func (c *Controller) rememberLocalDial(svc store.DesiredService, dial string) string {
	c.remoteDials.local.Store(svc.Name, remoteDial{node: svc.NodeID, target: containerTarget(svc), port: svc.Port, addr: dial, at: time.Now()})
	return dial
}

// lastLocalDial keeps a local route serving while the container engine is slow to answer.
func (c *Controller) lastLocalDial(svc store.DesiredService) (string, bool) {
	return c.remoteDials.saved(&c.remoteDials.local, svc)
}

func streamKey(svc store.DesiredService, containerPort int) string {
	return svc.Name + "/" + strconv.Itoa(containerPort)
}

func (c *Controller) rememberStreamDial(svc store.DesiredService, containerPort int, dial string) string {
	c.remoteDials.streams.Store(streamKey(svc, containerPort), remoteDial{node: svc.NodeID, target: containerTarget(svc), port: svc.Port, addr: dial, at: time.Now()})
	return dial
}

func (c *Controller) lastStreamDial(svc store.DesiredService, containerPort int) (string, bool) {
	got, ok := c.remoteDials.entryAt(&c.remoteDials.streams, streamKey(svc, containerPort), svc)
	return got.addr, ok
}

// saved returns svc's address only while it still belongs to the same container, node and port.
func (d *RemoteDials) saved(m *sync.Map, svc store.DesiredService) (string, bool) {
	got, ok := d.entry(m, svc)
	return got.addr, ok
}

func (d *RemoteDials) entry(m *sync.Map, svc store.DesiredService) (remoteDial, bool) {
	return d.entryAt(m, svc.Name, svc)
}

func (d *RemoteDials) entryAt(m *sync.Map, key string, svc store.DesiredService) (remoteDial, bool) {
	v, _ := m.Load(key)
	got, found := v.(remoteDial)
	if !found || got.node != svc.NodeID || got.target != containerTarget(svc) || got.port != svc.Port {
		return remoteDial{}, false
	}
	if age := d.maxAge; age != nil && time.Since(got.at) > age() {
		return remoteDial{}, false
	}
	return got, true
}

func (c *Controller) rememberPool(svc store.DesiredService, ups []loadbalancer.UpstreamObservation) {
	c.remoteDials.pools.Store(svc.Name, remoteDial{node: svc.NodeID, target: containerTarget(svc), port: svc.Port, at: time.Now(), pool: slices.Clone(ups)})
}

// lastPool keeps a balanced app serving while its engine or node agent cannot be asked; traffic needs neither.
func (c *Controller) lastPool(svc store.DesiredService) []loadbalancer.UpstreamObservation {
	got, ok := c.remoteDials.entry(&c.remoteDials.pools, svc)
	if !ok {
		return nil
	}
	note := "node agent is not answering, using the last known address"
	if svc.NodeID == "" {
		note = "container engine is not answering, using the last known address"
	}
	out := slices.Clone(got.pool)
	for i := range out {
		out[i].Note = note
	}
	return out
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
