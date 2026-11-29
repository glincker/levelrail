package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// spreadPlanner picks the node of each replica; nil nodes keep every replica on the home node.
type spreadPlanner func(ctx context.Context, svc *store.DesiredService) ([]string, string)

// routerSpreadPlanner adapts the API router's planner without moving it out of internal/api.
func routerSpreadPlanner(rt *api.Router) spreadPlanner {
	return func(ctx context.Context, svc *store.DesiredService) ([]string, string) {
		p := rt.PlanReplicaSpread(ctx, *svc)
		return p.Nodes, p.Refusal
	}
}

// spreadCleanup is the store-backed list of nodes that may hold a replica outside the committed
// placement, so a control plane restart cannot forget a node that was down.
type spreadCleanup struct {
	db       *store.DB
	settings func() *runtimesettings.Service
	logger   *slog.Logger
}

func newSpreadCleanup(deps dynamicSourceDeps) *spreadCleanup {
	return &spreadCleanup{db: deps.db, settings: deps.settingsService, logger: deps.logger}
}

func (c *spreadCleanup) warn(msg string, err error, svc, node string) {
	if c.logger != nil {
		c.logger.Warn(msg, slog.String("service", svc), slog.String("node_id", node), slog.String("error", err.Error()))
	}
}

// add writes the row; callers run it before any deploy to the node.
func (c *spreadCleanup) add(svc, node string) {
	if err := c.db.AddSpreadCleanupNode(context.Background(), svc, node); err != nil {
		c.warn("spread: cleanup row not stored", err, svc, node)
	}
}

func (c *spreadCleanup) remove(svc, node string) {
	if err := c.db.DeleteSpreadCleanupNode(context.Background(), svc, node); err != nil {
		c.warn("spread: cleanup row not removed", err, svc, node)
	}
}

// list returns every stored node of a service, sorted by the store.
func (c *spreadCleanup) list(svc string) []string {
	return c.nodes(svc, 0)
}

// pending returns the nodes whose row is older than the retry setting, after dropping rows past the max age.
func (c *spreadCleanup) pending(ctx context.Context, svc string) []string {
	var retry time.Duration
	if s := c.settings(); s != nil {
		retry = s.Duration(ctx, api.KeyPlacementReplicaSpreadCleanupRetry)
		if maxAge := s.Duration(ctx, api.KeyPlacementReplicaSpreadCleanupMaxAge); maxAge > 0 {
			c.expire(ctx, maxAge)
		}
	}
	return c.nodes(svc, retry)
}

// expire drops stale rows; the expiry event comes in a later slice, so it only logs.
func (c *spreadCleanup) expire(ctx context.Context, maxAge time.Duration) {
	gone, err := c.db.ExpireSpreadCleanupNodes(ctx, time.Now().Add(-maxAge))
	if err != nil {
		c.warn("spread: cleanup expiry failed", err, "", "")
		return
	}
	for _, g := range gone {
		if c.logger != nil {
			c.logger.Warn("spread: cleanup row dropped after max age, a replica may remain on the node",
				slog.String("service", g.ServiceName), slog.String("node_id", g.NodeID))
		}
	}
}

func (c *spreadCleanup) nodes(svc string, minAge time.Duration) []string {
	rows, err := c.db.ListSpreadCleanupNodes(context.Background(), svc)
	if err != nil {
		c.warn("spread: cleanup rows unreadable", err, svc, "")
		return nil
	}
	cutoff := time.Now().Add(-minAge)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if minAge <= 0 || !r.AddedAt.After(cutoff) {
			out = append(out, r.NodeID)
		}
	}
	return out
}

// spreadWanted is true when a service must go through the spread controller: it already has a
// spread to unwind, or the live setting is on and it has more than one replica.
func spreadWanted(ctx context.Context, deps dynamicSourceDeps, svc store.DesiredService) bool {
	if len(svc.ReplicaNodes) > 0 || len(newSpreadCleanup(deps).list(svc.Name)) > 0 {
		return true
	}
	s := deps.settingsService()
	return s != nil && svc.Replicas > 1 && s.Bool(ctx, api.KeyPlacementReplicaSpread)
}

// activeNodes is the set of runtimes serving a live replica in the current pass.
type activeNodes struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (a *activeNodes) reset(ids []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ids = map[string]bool{}
	for _, id := range ids {
		a.ids[id] = true
	}
}

func (a *activeNodes) has(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ids[id]
}

// offlineSub stands in for a node that has no live transport this pass.
type offlineSub struct{ inner reconcile.Controller }

func (o offlineSub) Reconcile(ctx context.Context) (reconcile.Result, error) {
	return o.inner.Reconcile(ctx)
}
func (offlineSub) Teardown(context.Context) error { return nil }

// noopSub skips a cleanup that would hit a runtime still serving a live replica, and
// forgets the node since the runtime it names is not stale.
type noopSub struct {
	cleanup   *spreadCleanup
	svc, node string
}

func (n noopSub) Reconcile(context.Context) (reconcile.Result, error) {
	n.cleanup.remove(n.svc, n.node)
	return reconcile.Result{}, nil
}
func (noopSub) Teardown(context.Context) error { return nil }

// cleanupSub records an unreachable node for retry and forgets it once a cleanup pass succeeds.
type cleanupSub struct {
	cleanup     *spreadCleanup
	inner       application.SpreadSub
	svc, node   string
	unreachable bool
}

func (c cleanupSub) Reconcile(ctx context.Context) (reconcile.Result, error) {
	if c.unreachable {
		c.cleanup.add(c.svc, c.node)
		return c.inner.Reconcile(ctx)
	}
	res, err := c.inner.Reconcile(ctx)
	if err == nil {
		c.cleanup.remove(c.svc, c.node)
	}
	return res, err
}

func (c cleanupSub) Teardown(ctx context.Context) error { return c.inner.Teardown(ctx) }

// spreadControllerFor builds the wrapper for one spread service, one sub controller per node.
func spreadControllerFor(ctx context.Context, deps dynamicSourceDeps, svc store.DesiredService, appOpts []application.Option, snap *application.PassSnapshot, plan spreadPlanner) reconcile.Controller {
	sd := spreadDepsFor(ctx, deps, svc, appOpts, snap, plan)
	ctl := reconcile.Controller(application.NewSpreadController(svc.Name, sd))
	if svc.NodeID != "" {
		ctl = application.WithPendingAttemptResolution(ctl, svc.Name, deps.db)
	}
	return ctl
}

// spreadDepsFor wires the wrapper's store, planner and per-node builder.
func spreadDepsFor(ctx context.Context, deps dynamicSourceDeps, svc store.DesiredService, appOpts []application.Option, snap *application.PassSnapshot, plan spreadPlanner) application.SpreadDeps {
	active := &activeNodes{}
	cleanup := newSpreadCleanup(deps)
	sd := application.SpreadDeps{
		Store: deps.db,
		Plan:  plan,
		Commit: func(ctx context.Context, name string, nodes []string) error {
			return deps.db.UpdateServiceReplicaNodes(ctx, name, nodes)
		},
		Pending: func() []string { return cleanup.pending(ctx, svc.Name) },
		Track:   func(node string) { cleanup.add(svc.Name, node) },
		Untrack: func(node string) { cleanup.remove(svc.Name, node) },
		Begin: func(planNodes []string) {
			ids := make([]string, 0, len(planNodes))
			for _, n := range planNodes {
				ids = append(ids, runtimeNodeID(deps, n))
			}
			active.reset(ids)
		},
		Build: func(node string, indexes []int, rec application.DeployRecorder) application.SpreadSub {
			nodeID := runtimeNodeID(deps, node)
			isCleanup := indexes != nil && len(indexes) == 0
			if isCleanup && active.has(nodeID) {
				// The same runtime serves a live replica, so removing "stale" ones here would kill it.
				return noopSub{cleanup: cleanup, svc: svc.Name, node: node}
			}
			rt, err := resolveNodeTransport(deps.runtime, deps.agentRegistry, nodeID)
			if err != nil {
				deps.logger.Warn("spread: node transport unavailable this pass",
					slog.String("service", svc.Name), slog.String("node_id", node), slog.String("error", err.Error()))
				away := svc
				away.NodeID = node
				off := offlineSub{inner: nodeOfflineControllerFor(ctx, deps, away)}
				if isCleanup {
					return cleanupSub{cleanup: cleanup, inner: off, svc: svc.Name, node: node, unreachable: true}
				}
				return off
			}
			opts := append(appOpts[:len(appOpts):len(appOpts)],
				application.WithPassSnapshot(snap, nodeID), application.WithImageIDCache(deps.imageIDs, nodeID),
				application.WithNodeRecovering(nodeRecentlyRecovered(ctx, deps, node)))
			if indexes != nil {
				opts = append(opts, application.WithReplicaIndexes(indexes))
			}
			opts = append(opts, application.WithDeployRecorder(rec))
			var sub application.SpreadSub = application.New(svc.Name, deps.db, rt, opts...)
			if isCleanup {
				sub = cleanupSub{cleanup: cleanup, inner: sub, svc: svc.Name, node: node}
			}
			return sub
		},
	}
	if deps.telemetryDB != nil {
		sd.Recorder = deps.telemetryDB
	}
	return sd
}

// spreadPrefetch maps each node to the replica containers it should already hold.
func spreadPrefetch(deps dynamicSourceDeps, svc store.DesiredService, targets map[string]*prefetchNode, homeRT docker.Runtime, homeID string) {
	all := replicaTargets(svc)
	if len(svc.ReplicaNodes) != len(all) {
		n := targets[homeID]
		if n == nil {
			n = &prefetchNode{rt: homeRT}
			targets[homeID] = n
		}
		n.names = append(n.names, all...)
		return
	}
	for i, node := range svc.ReplicaNodes {
		id := runtimeNodeID(deps, node)
		n := targets[id]
		if n == nil {
			rt, err := resolveNodeTransport(deps.runtime, deps.agentRegistry, id)
			if err != nil {
				continue
			}
			n = &prefetchNode{rt: rt}
			targets[id] = n
		}
		n.names = append(n.names, all[i])
	}
}
