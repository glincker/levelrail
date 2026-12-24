package ingress

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/loadbalancer"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// LoadBalancerSource lists every service's raw JSON load balancer config.
type LoadBalancerSource interface {
	ListServiceLoadBalancers(ctx context.Context) (map[string]string, error)
}

// LBAdminStateSource lists operator-set upstream admin states as
// service -> replica index -> state. A LoadBalancerSource may implement it.
type LBAdminStateSource interface {
	ListLBUpstreamAdminStates(ctx context.Context) (map[string]map[int]string, error)
}

// NodeUpstreamResolver returns the runtime for a remote node and the host
// the control plane dials to reach its published ports.
type NodeUpstreamResolver interface {
	UpstreamHost(ctx context.Context, nodeID string) (docker.Runtime, string, error)
}

const localUpstreamHost = "127.0.0.1"

// WithLoadBalancers turns on per-service load balancing. reg receives every
// applied observation and may be shared with the API.
func WithLoadBalancers(src LoadBalancerSource, reg *loadbalancer.Registry) Option {
	return func(c *Controller) {
		c.lbSource = src
		if reg != nil {
			c.lbRegistry = reg
		}
	}
}

// WithNodeUpstreams lets balancers include replicas that run on remote nodes.
func WithNodeUpstreams(r NodeUpstreamResolver) Option {
	return func(c *Controller) { c.nodeUpstreams = r }
}

// WithImplicitLoadBalancing balances every service with more than one
// replica and no explicit load balancer across all its replicas, with
// passive health checks and retries. Without it such a service routes to
// replica 0 only and the other replicas sit idle.
func WithImplicitLoadBalancing(on bool) Option {
	return func(c *Controller) { c.implicitLB = on }
}

// implicitBalancerConfig is the pool a multi-replica service gets when no
// balancer is configured: round robin, a replica that fails a request is
// skipped for 30s, and a failed request is retried on another replica.
func implicitBalancerConfig() loadbalancer.Config {
	return loadbalancer.Config{
		PassiveHealth: &loadbalancer.PassiveHealth{FailDuration: "30s", MaxFails: 1},
		Retries:       &loadbalancer.Retries{Count: 2, TryDuration: "5s", TryInterval: "250ms"},
	}
}

func (c *Controller) withImplicitBalancers(services []store.DesiredService, configured map[string]loadbalancer.Config) map[string]loadbalancer.Config {
	var out map[string]loadbalancer.Config
	for _, svc := range services {
		// A spread service always needs the pool, or its remote replicas would never get traffic.
		if _, ok := configured[svc.Name]; ok || svc.Replicas <= 1 || (!c.implicitLB && len(svc.ReplicaNodes) == 0) {
			continue
		}
		if out == nil {
			out = make(map[string]loadbalancer.Config, len(configured)+1)
			for k, v := range configured {
				out[k] = v
			}
		}
		out[svc.Name] = implicitBalancerConfig()
	}
	if out == nil {
		return configured
	}
	return out
}

func (c *Controller) loadBalancerConfigs(ctx context.Context) (map[string]loadbalancer.Config, error) {
	if c.lbSource == nil {
		return nil, nil
	}
	raw, err := c.lbSource.ListServiceLoadBalancers(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]loadbalancer.Config, len(raw))
	for name, doc := range raw {
		var cfg loadbalancer.Config
		if err := json.Unmarshal([]byte(doc), &cfg); err != nil {
			c.logger.WarnContext(ctx, "ingress: skipping unparseable load balancer config", slog.String("service", name), slog.String("error", err.Error()))
			continue
		}
		if err := cfg.Validate(); err != nil {
			c.logger.WarnContext(ctx, "ingress: skipping invalid load balancer config", slog.String("service", name), slog.String("error", err.Error()))
			continue
		}
		out[name] = cfg
	}
	return out, nil
}

func (c *Controller) lbAdminStates(ctx context.Context) (map[string]map[int]string, error) {
	src, ok := c.lbSource.(LBAdminStateSource)
	if !ok {
		return nil, nil
	}
	return src.ListLBUpstreamAdminStates(ctx)
}

// lbPlan is one service's balancer for this pass.
type lbPlan struct {
	route *ingress.LBRoute
	obs   loadbalancer.Observation
}

// planLoadBalancer discovers upstreams for svc and builds its route. The
// route is nil when no upstream is usable.
func (c *Controller) planLoadBalancer(ctx context.Context, svc store.DesiredService, cfg loadbalancer.Config, admin map[int]string, now time.Time) lbPlan {
	ups := c.discoverUpstreams(ctx, svc)
	var pool []loadbalancer.Upstream
	draining, heldOut := false, 0
	for i := range ups {
		if !ups[i].Draining {
			ups[i].AdminState = admin[ups[i].Replica]
		}
		switch {
		case ups[i].Running && !ups[i].InPool():
			heldOut++
		case ups[i].InPool():
			pool = append(pool, ups[i].Upstream)
			draining = draining || ups[i].Draining
		}
	}

	ids := make([]string, len(pool))
	for i, u := range pool {
		ids[i] = u.ID
	}
	firstSeen := c.lbRegistry.FirstSeen(svc.Name, ids, now)
	weights := loadbalancer.EffectiveWeights(cfg, pool, firstSeen, now)
	if cfg.EffectiveAlgorithm() == loadbalancer.AlgoWeighted {
		byID := make(map[string]int, len(pool))
		for i, u := range pool {
			byID[u.ID] = weights[i]
		}
		for i := range ups {
			ups[i].Weight = byID[ups[i].ID]
		}
	}

	want := svc.Replicas
	if want <= 0 {
		want = store.DefaultReplicas
	}
	obs := loadbalancer.Observation{Service: svc.Name, Config: cfg, Upstreams: ups, ObservedAt: now}
	switch {
	case len(pool) == 0:
		obs.Reason, obs.Message = "NoUpstreams", "no running replica with a reachable published port"
		if heldOut > 0 {
			obs.Message = fmt.Sprintf("%d running replica(s) are drained or disabled by an operator and none is left in the pool", heldOut)
		}
	case draining:
		obs.Reason, obs.Message = "ServingPreviousRelease", fmt.Sprintf("serving %d container(s) of the previous release until the new one is running", len(pool))
	case len(pool) < want:
		obs.Reason, obs.Message = "UpstreamsDegraded", fmt.Sprintf("%d of %d replicas are in the pool", len(pool), want)
		if heldOut > 0 {
			obs.Message += fmt.Sprintf(" (%d drained or disabled by an operator)", heldOut)
		}
	default:
		obs.Reason, obs.Message, obs.Ready = "Balancing", fmt.Sprintf("balancing across %d upstream(s)", len(pool)), true
	}
	return lbPlan{route: ingress.NewLBRoute(cfg, pool, weights), obs: obs}
}

func (c *Controller) discoverUpstreams(ctx context.Context, svc store.DesiredService) []loadbalancer.UpstreamObservation {
	rt, host := c.runtime, localUpstreamHost
	if svc.NodeID != "" {
		if c.nodeUpstreams == nil {
			return nil
		}
		remote, h, err := c.nodeUpstreams.UpstreamHost(ctx, svc.NodeID)
		if err != nil {
			c.logger.WarnContext(ctx, "ingress: resolving node for load balancer upstreams failed", slog.String("service", svc.Name), slog.String("node", svc.NodeID), slog.String("error", err.Error()))
			return c.lastPool(svc)
		}
		rt, host = remote, h
	}

	replicas := svc.Replicas
	if replicas <= 0 {
		replicas = store.DefaultReplicas
	}
	current := make(map[string]bool, replicas)
	var out []loadbalancer.UpstreamObservation
	unanswered := false
	withheld := map[int]loadbalancer.UpstreamObservation{}
	for i := 0; i < replicas; i++ {
		name := application.ReplicaContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce, i)
		current[name] = true
		node := replicaNode(svc, i)
		u := loadbalancer.UpstreamObservation{Upstream: loadbalancer.Upstream{ID: loadbalancer.UpstreamID(svc.Name, i), Replica: i, NodeID: node}}
		repRT, repHost, note := rt, host, ""
		if node != svc.NodeID {
			repRT, repHost, note = c.replicaHost(ctx, svc.Name, node)
		}
		if repRT == nil {
			u.Note = note
			out = append(out, u)
			continue
		}
		state, err := repRT.InspectByName(ctx, name)
		switch {
		case err != nil:
			c.logger.WarnContext(ctx, "ingress: inspecting replica for load balancer failed", slog.String("service", svc.Name), slog.String("container", name), slog.String("error", err.Error()))
			u.Note = "inspect failed"
			unanswered = true
		case state == nil:
			u.Note = "not created yet"
		default:
			u.Dial, u.Running, u.Note = upstreamDial(state, svc.Port, repHost, repHost != localUpstreamHost)
			// A replica spread onto another node joins the pool only once its healthcheck passes.
			if u.Running && node != svc.NodeID && state.Health != "" && state.Health != "healthy" {
				u.Dial, u.Running, u.Note = "", false, "replica is not healthy yet"
			}
			if u.Running && c.nameWithheld(ctx, repRT, svc, state) {
				withheld[i] = u
				u.Dial, u.Running, u.Note = "", false, "waiting for its network names"
			}
		}
		out = append(out, u)
	}

	if !anyRunning(out) {
		out = append(out, c.previousReleaseUpstreams(ctx, rt, host, svc, current, len(out))...)
		if !anyRunning(out) {
			for i, u := range withheld {
				out[i] = u
			}
		}
	}
	switch {
	case svc.NodeID == "":
	case anyRunning(out):
		c.rememberPool(svc, out)
	case unanswered:
		if last := c.lastPool(svc); last != nil {
			return last
		}
	default:
		// The node answered and nothing runs, so the old ports may now be another app's.
		c.remoteDials.pools.Delete(svc.Name)
	}
	return out
}

// replicaNode is the node that runs replica i. A service without a spread plan keeps every replica on NodeID.
func replicaNode(svc store.DesiredService, i int) string {
	if i < len(svc.ReplicaNodes) {
		return svc.ReplicaNodes[i]
	}
	return svc.NodeID
}

// replicaHost resolves the runtime and dial host of a replica's node. A nil runtime means the node is
// unreachable (lost or no resolver), so its replicas leave the pool until it returns.
func (c *Controller) replicaHost(ctx context.Context, service, node string) (docker.Runtime, string, string) {
	if node == "" {
		return c.runtime, localUpstreamHost, ""
	}
	if c.nodeUpstreams == nil {
		return nil, "", "node is not reachable"
	}
	rt, host, err := c.nodeUpstreams.UpstreamHost(ctx, node)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: resolving replica node failed, leaving its replicas out of the pool", slog.String("service", service), slog.String("node", node), slog.String("error", err.Error()))
		return nil, "", "node is not reachable"
	}
	return rt, host, ""
}

func anyRunning(ups []loadbalancer.UpstreamObservation) bool {
	for _, u := range ups {
		if u.Running {
			return true
		}
	}
	return false
}

func upstreamDial(state *docker.ContainerState, port int, host string, remote bool) (dial string, running bool, note string) {
	if !state.Running {
		return "", false, "container not running"
	}
	p, ok := docker.PrimaryPort(state.Ports, port)
	if !ok {
		return "", false, "no published tcp port"
	}
	if remote && isLoopback(p.HostIP) {
		return "", false, "published on loopback, set bind_address to public to balance across nodes"
	}
	return net.JoinHostPort(host, strconv.Itoa(p.HostPort)), true, ""
}

func isLoopback(ip string) bool {
	parsed := net.ParseIP(ip)
	return parsed != nil && parsed.IsLoopback()
}

func (c *Controller) previousReleaseUpstreams(ctx context.Context, rt docker.Runtime, host string, svc store.DesiredService, current map[string]bool, firstIndex int) []loadbalancer.UpstreamObservation {
	states, err := rt.ListByPrefix(ctx, svc.Name+"-")
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: listing previous release containers failed", slog.String("service", svc.Name), slog.String("error", err.Error()))
		return nil
	}
	// Only the held release (last ready one) keeps serving, not every old one.
	older := make([]docker.ContainerState, 0, len(states))
	for _, st := range states {
		if !current[st.Name] {
			older = append(older, st)
		}
	}
	ranked := c.rankReleases(ctx, svc.Name, "", older)
	var out []loadbalancer.UpstreamObservation
	if len(ranked) == 0 {
		return nil
	}
	held := application.ReleaseKey(svc.Name, ranked[0].Name)
	sort.Slice(ranked, func(i, j int) bool { return ranked[i].Name < ranked[j].Name })
	for _, st := range ranked {
		if application.ReleaseKey(svc.Name, st.Name) != held {
			continue
		}
		dial, running, _ := upstreamDial(&st, svc.Port, host, host != localUpstreamHost)
		if !running {
			continue
		}
		idx := firstIndex + len(out)
		out = append(out, loadbalancer.UpstreamObservation{
			Upstream: loadbalancer.Upstream{ID: loadbalancer.UpstreamID(svc.Name, idx), Dial: dial, Replica: idx, NodeID: svc.NodeID},
			Running:  true, Draining: true, Note: "previous release",
		})
	}
	return out
}

func (p lbPlan) severity() int {
	switch {
	case p.route == nil:
		return 3
	case p.obs.Reason == "UpstreamsDegraded":
		return 2
	case !p.obs.Ready:
		return 1
	}
	return 0
}

// lbCondition summarises every balanced service in one condition, or nil
// when none is configured. The most severe service decides the reason.
func lbCondition(plans []lbPlan) *reconcile.Condition {
	if len(plans) == 0 {
		return nil
	}
	worst := plans[0]
	for _, p := range plans[1:] {
		if p.severity() > worst.severity() {
			worst = p
		}
	}
	if worst.severity() > 0 {
		return &reconcile.Condition{Type: "LoadBalancer", Status: reconcile.ConditionFalse, Reason: worst.obs.Reason, Message: worst.obs.Service + ": " + worst.obs.Message}
	}
	return &reconcile.Condition{Type: "LoadBalancer", Status: reconcile.ConditionTrue, Reason: "Balancing", Message: fmt.Sprintf("%d service(s) balanced", len(plans))}
}

func (c *Controller) recordLoadBalancers(plans []lbPlan, configured map[string]loadbalancer.Config) {
	keep := make(map[string]bool, len(configured))
	for name := range configured {
		keep[name] = true
	}
	c.lbRegistry.Retain(keep)
	for _, p := range plans {
		c.lbRegistry.Record(p.obs)
	}
}
