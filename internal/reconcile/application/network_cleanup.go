package application

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// AppLister is the narrow surface NetworkCleanupController needs from
// internal/store: every currently-desired app and service. *store.DB
// satisfies this structurally.
type AppLister interface {
	ListApps(ctx context.Context) ([]store.App, error)
	desiredServiceLister
}

// NetworkCleanupController reconciles the whole fleet's per-app Docker
// networks in a single pass, the same "all of them, not one resource at
// a time" shape internal/reconcile/ingress's own controller already.
type NetworkCleanupController struct {
	apps       AppLister
	runtime    docker.Runtime
	prefix     string
	instanceID string
	nodeID     string
	grace      time.Duration
	maxPerPass int
	maxLive    func(context.Context) int
	held       func() string
	logger     *slog.Logger
	now        func() time.Time
}

// ForNode names this controller after a remote node so one runs per node
// without sharing a reconcile status.
func (c *NetworkCleanupController) ForNode(nodeID string) *NetworkCleanupController {
	c.nodeID = nodeID
	return c
}

// WithMaxRemovals reads the per-pass removal cap live on every pass; a non-positive value keeps the seed.
func (c *NetworkCleanupController) WithMaxRemovals(f func(context.Context) int) *NetworkCleanupController {
	c.maxLive = f
	return c
}

// WithHold sets why no network may be removed for now; f returns "" when removal is allowed.
func (c *NetworkCleanupController) WithHold(f func() string) *NetworkCleanupController {
	c.held = f
	return c
}

func (c *NetworkCleanupController) isHeld() bool { return c.held != nil && c.held() != "" }

func (c *NetworkCleanupController) passLimit(ctx context.Context) int {
	if c.maxLive != nil {
		if n := c.maxLive(ctx); n > 0 {
			return n
		}
	}
	return c.maxPerPass
}

// NewNetworkCleanupController builds a NetworkCleanupController. prefix
// is the same value passed to every Controller's WithNetworkPrefix
// (typically brand.Brand.ShortName): both must agree, or this will
// never find the networks the per-service controllers actually create.
// instanceID is store.GetOrCreateInstanceID's result, the same value
// passed to every Controller's WithInstanceID; empty disables the
// instance-ownership check below, treating every matching-name network
// as this instance's own, this package's behavior before cross-instance
// safety existed.
func NewNetworkCleanupController(apps AppLister, runtime docker.Runtime, prefix, instanceID string) *NetworkCleanupController {
	return &NetworkCleanupController{apps: apps, runtime: runtime, prefix: prefix, instanceID: instanceID, grace: NetworkGraceFromEnv(),
		maxPerPass: NetworkGCMaxPerPassFromEnv(), logger: slog.Default(), now: time.Now}
}

// Name implements reconcile.Controller.
func (c *NetworkCleanupController) Name() string {
	if c.nodeID != "" {
		return "application/network-cleanup/" + c.nodeID
	}
	return "application/network-cleanup"
}

// Reconcile implements reconcile.Controller.
func (c *NetworkCleanupController) Reconcile(ctx context.Context) (reconcile.Result, error) {
	prefix := c.prefix
	if prefix == "" {
		prefix = defaultNetworkPrefix
	}
	networkPrefix := prefix + "-app-"

	if admin, ok := c.runtime.(docker.NetworkAdmin); ok {
		return c.reconcileWithAdmin(ctx, admin, prefix)
	}
	observed, err := c.runtime.ListNetworksByPrefix(ctx, networkPrefix)
	if err != nil {
		return notReady("ListNetworksFailed", err), fmt.Errorf("application/network-cleanup: list networks: %w", err)
	}
	if len(observed) == 0 {
		return ready("NothingToClean"), nil
	}
	apps, err := c.apps.ListApps(ctx)
	if err != nil {
		return notReady("ListAppsFailed", err), fmt.Errorf("application/network-cleanup: list apps: %w", err)
	}
	observed = c.ownNetworks(observed)
	if len(observed) == 0 {
		return ready("NothingToClean"), nil
	}
	wanted := make(map[string]bool, len(apps))
	for _, a := range apps {
		wanted[NetworkName(prefix, a.ID)] = true
	}

	var firstErr error
	removed, limit := 0, c.passLimit(ctx)
	for _, n := range observed {
		if wanted[n.Name] || c.isHeld() {
			continue
		}
		if removed >= limit {
			c.logger.Info("application: network GC pass limit reached", slog.String("node_id", c.nodeID), slog.Int("limit", limit))
			break
		}
		if err := c.runtime.RemoveNetwork(ctx, n.Name); err != nil {
			if docker.IsNetworkInUse(err) {
				c.logger.Warn("application: orphaned network kept, unmanaged container attached", slog.String("node_id", c.nodeID), slog.String("network", n.Name), slog.String("network_id", n.ID))
				continue
			}
			if firstErr == nil {
				firstErr = fmt.Errorf("remove orphaned network %q: %w", n.Name, err)
			}
			continue
		}
		removed++
		c.logger.Info("application: removed orphaned network", slog.String("node_id", c.nodeID), slog.String("network", n.Name), slog.String("network_id", n.ID))
	}
	if firstErr != nil {
		return reconcile.Result{Conditions: []reconcile.Condition{{
			Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue,
			Reason: "OrphanedNetworkCleanupFailed", Message: firstErr.Error(),
		}}}, fmt.Errorf("application/network-cleanup: %w", firstErr)
	}
	if removed > 0 {
		return ready("OrphanedNetworksRemoved"), nil
	}
	return ready("Converged"), nil
}

// ownNetworks keeps only networks labeled with this instance. Unlabeled ones (older
// agents, hand-made, or a sibling instance's on a shared daemon) are never collected.
func (c *NetworkCleanupController) ownNetworks(observed []docker.NetworkInfo) []docker.NetworkInfo {
	if c.instanceID == "" {
		return observed
	}
	out := make([]docker.NetworkInfo, 0, len(observed))
	for _, n := range observed {
		if n.Labels[appspec.InstanceLabelKey] == c.instanceID {
			out = append(out, n)
		}
	}
	return out
}

// reconcileWithAdmin is the grace-period, never-force GC used when the
// runtime can report attached containers (a local Docker client).
func (c *NetworkCleanupController) reconcileWithAdmin(ctx context.Context, admin docker.NetworkAdmin, prefix string) (reconcile.Result, error) {
	apps, err := c.apps.ListApps(ctx)
	if err != nil {
		return notReady("ListAppsFailed", err), fmt.Errorf("application/network-cleanup: list apps: %w", err)
	}
	services, err := c.apps.ListDesiredServices(ctx)
	if err != nil {
		return notReady("ListServicesFailed", err), fmt.Errorf("application/network-cleanup: list services: %w", err)
	}
	details, err := c.describeNetworks(ctx, admin, prefix, apps, services)
	if err != nil {
		return notReady("ListNetworksFailed", err), fmt.Errorf("application/network-cleanup: list networks: %w", err)
	}
	if len(details) == 0 {
		return ready("NothingToClean"), nil
	}
	kept, err := KeptUserNetworks(ctx, c.runtime, prefix, services, details)
	if err != nil {
		return notReady("ListContainersFailed", err), fmt.Errorf("application/network-cleanup: %w", err)
	}
	var firstErr error
	removed, limit := 0, c.passLimit(ctx)
	for _, v := range ClassifyNetworks(prefix, c.instanceID, details, apps, kept, c.now(), c.grace) {
		if !v.Removable || c.isHeld() {
			continue
		}
		if removed >= limit {
			c.logger.Info("application: network GC pass limit reached", slog.String("node_id", c.nodeID), slog.Int("limit", limit))
			break
		}
		ok, err := admin.RemoveNetworkIfEmpty(ctx, v.Name)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("remove orphaned network %q: %w", v.Name, err)
			}
			continue
		}
		if ok {
			removed++
			c.logger.Info("application: removed orphaned network", slog.String("node_id", c.nodeID), slog.String("network", v.Name), slog.String("network_id", v.ID))
		}
	}
	if firstErr != nil {
		return reconcile.Result{Conditions: []reconcile.Condition{{
			Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue,
			Reason: "OrphanedNetworkCleanupFailed", Message: firstErr.Error(),
		}}}, fmt.Errorf("application/network-cleanup: %w", firstErr)
	}
	if removed > 0 {
		return ready("OrphanedNetworksRemoved"), nil
	}
	return ready("Converged"), nil
}

// describeNetworks inspects only orphans of this instance: ClassifyNetworks reads
// the attached count solely to decide whether such a network is safe to remove.
func (c *NetworkCleanupController) describeNetworks(ctx context.Context, admin docker.NetworkAdmin, prefix string, apps []store.App, services []store.DesiredService) ([]docker.NetworkDetail, error) {
	sel, ok := admin.(docker.SelectiveNetworkDescriber)
	if !ok {
		return DescribeAppNetworks(ctx, admin, prefix)
	}
	exists := make(map[string]bool, len(apps))
	for _, a := range apps {
		exists[a.ID] = true
	}
	declared := declaredUserNetworks(prefix, services)
	orphan := func(name string, labels map[string]string) bool {
		if owner, composeNet, ours := networkOwnerApp(prefix, name, labels); !ours || (exists[owner] && (!composeNet || declared[name])) {
			return false
		}
		return c.instanceID == "" || labels[appspec.InstanceLabelKey] == c.instanceID
	}
	return describeOwnedNetworks(prefix, func(p string) ([]docker.NetworkDetail, error) {
		return sel.DescribeNetworksSelective(ctx, p, orphan)
	})
}
