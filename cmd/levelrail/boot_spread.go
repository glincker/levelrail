package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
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
// placement, so a control plane restart cannot forget a node that was down. It reads the table
// once per pass and keeps that snapshot current as the pass writes.
type spreadCleanup struct {
	db     *store.DB
	logger *slog.Logger
	retry  time.Duration

	mu   sync.Mutex
	rows map[string]store.SpreadCleanupNode // keyed by service and node
}

func spreadRowKey(svc, node string) string { return svc + "\x00" + node }

// newSpreadCleanup expires rows past the max age, then loads every row once. services names the
// current plans: a node a service still places replicas on is never expired.
func newSpreadCleanup(ctx context.Context, deps dynamicSourceDeps, services []store.DesiredService) *spreadCleanup {
	c := &spreadCleanup{db: deps.db, logger: deps.logger, rows: map[string]store.SpreadCleanupNode{}}
	if s := deps.settingsService(); s != nil {
		c.retry = s.Duration(ctx, api.KeyPlacementReplicaSpreadCleanupRetry)
		if maxAge := s.Duration(ctx, api.KeyPlacementReplicaSpreadCleanupMaxAge); maxAge > 0 {
			c.expire(ctx, maxAge, services)
		}
	}
	rows, err := deps.db.ListSpreadCleanupNodes(ctx, "")
	if err != nil {
		c.warn("spread: cleanup rows unreadable", err, "", "")
		return c
	}
	for _, r := range rows {
		c.rows[spreadRowKey(r.ServiceName, r.NodeID)] = r
	}
	return c
}

func (c *spreadCleanup) warn(msg string, err error, svc, node string) {
	if c.logger != nil {
		c.logger.Warn(msg, slog.String("service", svc), slog.String("node_id", node), slog.String("error", err.Error()))
	}
}

// expire drops stale rows; no event is raised yet, so it only logs a warning.
func (c *spreadCleanup) expire(ctx context.Context, maxAge time.Duration, services []store.DesiredService) {
	planned := map[string]bool{}
	for _, svc := range services {
		planned[spreadRowKey(svc.Name, svc.NodeID)] = true
		for _, n := range svc.ReplicaNodes {
			planned[spreadRowKey(svc.Name, n)] = true
		}
	}
	gone, err := c.db.ExpireSpreadCleanupNodes(ctx, time.Now().Add(-maxAge), func(svc, node string) bool {
		return planned[spreadRowKey(svc, node)]
	})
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

// track stores the row before any deploy to the node and refreshes its age.
func (c *spreadCleanup) track(ctx context.Context, svc, node string) error {
	if err := c.db.TrackSpreadCleanupNode(ctx, svc, node); err != nil {
		c.warn("spread: cleanup row not stored", err, svc, node)
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	k := spreadRowKey(svc, node)
	c.rows[k] = store.SpreadCleanupNode{ServiceName: svc, NodeID: node, AddedAt: time.Now(), AttemptedAt: time.Time{}}
	return nil
}

// recordAttempt keeps the node for a retry after a cleanup that did not finish.
func (c *spreadCleanup) recordAttempt(ctx context.Context, svc, node string) {
	if err := c.db.RecordSpreadCleanupAttempt(ctx, svc, node); err != nil {
		c.warn("spread: cleanup attempt not stored", err, svc, node)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	k := spreadRowKey(svc, node)
	row, ok := c.rows[k]
	if !ok {
		row = store.SpreadCleanupNode{ServiceName: svc, NodeID: node, AddedAt: time.Now()}
	}
	row.AttemptedAt = time.Now()
	c.rows[k] = row
}

// remove forgets a node. It always deletes: an overlapping pass or a failed load can leave rows the snapshot never saw.
func (c *spreadCleanup) remove(ctx context.Context, svc, node string) {
	c.mu.Lock()
	delete(c.rows, spreadRowKey(svc, node))
	c.mu.Unlock()
	if err := c.db.DeleteSpreadCleanupNode(ctx, svc, node); err != nil {
		c.warn("spread: cleanup row not removed", err, svc, node)
	}
}

// list returns every known node of a service, sorted.
func (c *spreadCleanup) list(svc string) []string {
	return c.nodes(svc, 0)
}

// pending returns the nodes whose last cleanup attempt, or first add when none ran, is older than the retry wait.
func (c *spreadCleanup) pending(svc string) []string {
	return c.nodes(svc, c.retry)
}

// nextDue is the wait until the earliest row still inside the retry window is due, 0 when none waits.
func (c *spreadCleanup) nextDue(svc string) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	var best time.Duration
	for _, r := range c.rows {
		if r.ServiceName != svc {
			continue
		}
		last := r.AttemptedAt
		if last.IsZero() {
			last = r.AddedAt
		}
		if wait := time.Until(last.Add(c.retry)); wait > 0 && (best == 0 || wait < best) {
			best = wait
		}
	}
	return best
}

func (c *spreadCleanup) nodes(svc string, minAge time.Duration) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	cutoff := time.Now().Add(-minAge)
	var out []string
	for _, r := range c.rows {
		if r.ServiceName != svc {
			continue
		}
		last := r.AttemptedAt
		if last.IsZero() {
			last = r.AddedAt
		}
		if minAge <= 0 || !last.After(cutoff) {
			out = append(out, r.NodeID)
		}
	}
	slices.Sort(out)
	return out
}

// spreadWanted is true when a service must go through the spread controller: it already has a
// spread to unwind, or the live setting is on and it has more than one replica.
func spreadWanted(ctx context.Context, deps dynamicSourceDeps, svc store.DesiredService, cl *spreadCleanup) bool {
	// A canary clone is a separate hidden app with its own weight routing, so it stays on one node.
	if store.IsCanaryService(svc.Name) {
		return len(cl.list(svc.Name)) > 0
	}
	if len(svc.ReplicaNodes) > 0 || svc.Workload == spec.WorkloadPerNode {
		return true
	}
	if s := deps.settingsService(); s != nil && svc.Replicas > 1 && s.Bool(ctx, api.KeyPlacementReplicaSpread) {
		return true
	}
	return len(cl.list(svc.Name)) > 0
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

func (n noopSub) Reconcile(ctx context.Context) (reconcile.Result, error) {
	n.cleanup.remove(ctx, n.svc, n.node)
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
		c.cleanup.recordAttempt(ctx, c.svc, c.node)
		return c.inner.Reconcile(ctx)
	}
	res, err := c.inner.Reconcile(ctx)
	if err != nil {
		// A docker error on a reachable node must not forget the replica it failed to remove.
		c.cleanup.recordAttempt(ctx, c.svc, c.node)
		return res, err
	}
	c.cleanup.remove(ctx, c.svc, c.node)
	return res, nil
}

func (c cleanupSub) Teardown(ctx context.Context) error { return c.inner.Teardown(ctx) }

// spreadControllerFor builds the wrapper for one spread service, one sub controller per node.
func spreadControllerFor(ctx context.Context, deps dynamicSourceDeps, svc store.DesiredService, appOpts []application.Option, snap *application.PassSnapshot, plan spreadPlanner, cl *spreadCleanup) reconcile.Controller {
	sd := spreadDepsFor(ctx, deps, svc, appOpts, snap, plan, cl)
	ctl := reconcile.Controller(application.NewSpreadController(svc.Name, sd))
	if svc.NodeID != "" {
		ctl = application.WithPendingAttemptResolution(ctl, svc.Name, deps.db)
	}
	return ctl
}

// spreadDepsFor wires the wrapper's store, planner and per-node builder.
func spreadDepsFor(ctx context.Context, deps dynamicSourceDeps, svc store.DesiredService, appOpts []application.Option, snap *application.PassSnapshot, plan spreadPlanner, cleanup *spreadCleanup) application.SpreadDeps {
	active := &activeNodes{}
	sd := application.SpreadDeps{
		Store: deps.db,
		Plan:  plan,
		Commit: func(ctx context.Context, name string, nodes []string) error {
			return deps.db.UpdateServiceReplicaNodes(ctx, name, nodes)
		},
		SetReplicas: deps.db.UpdateServiceReplicas,
		Pending:     func() []string { return cleanup.pending(svc.Name) },
		NextRetry:   func() time.Duration { return cleanup.nextDue(svc.Name) },
		Hooks:       spreadHookState(),
		Cutover:     spreadCutoverState(),
		Inspect:     spreadInspectState(),
		Nodes:       deps.spreadNodes,
		NodeWait: func(ctx context.Context) time.Duration {
			if s := deps.settingsService(); s != nil {
				return s.Duration(ctx, runtimesettings.KeyPlacementReplicaSpreadNodeWait)
			}
			return 0
		},
		InspectFailThreshold: func(ctx context.Context) int {
			if s := deps.settingsService(); s != nil {
				return s.Int(ctx, runtimesettings.KeyReconcileInspectFailThreshold)
			}
			return 0
		},
		KnownNode: func(node string) bool {
			if node == "" {
				return true
			}
			_, err := deps.db.GetNode(ctx, node)
			return !errors.Is(err, store.ErrNodeNotFound)
		},
		Track:   func(node string) error { return cleanup.track(ctx, svc.Name, node) },
		Untrack: func(node string) { cleanup.remove(ctx, svc.Name, node) },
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
			opts = append(opts, application.WithSpreadCapture(rec))
			var sub application.SpreadSub = application.New(svc.Name, deps.db, rt, opts...)
			if isCleanup {
				sub = cleanupSub{cleanup: cleanup, inner: sub, svc: svc.Name, node: node}
			}
			return sub
		},
	}
	sd.Rollouts = rolloutRecorderFor(deps.db, deps.previewNotifier)
	if deps.telemetryDB != nil {
		sd.Recorder = deps.telemetryDB
	}
	return sd
}

// spreadPrefetch maps each node to the replica containers it should already hold.
func spreadPrefetch(deps dynamicSourceDeps, svc store.DesiredService, targets map[string]*prefetchNode, homeRT docker.Runtime, homeID string) {
	all := replicaTargets(svc)
	if len(svc.ReplicaNodes) != len(all) {
		if homeRT == nil {
			return
		}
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

var (
	spreadCutoverOnce sync.Once
	spreadCutoverInst *application.SpreadCutoverState
)

// spreadCutoverState is shared so an unproven release change survives the per-pass controller rebuild.
func spreadCutoverState() *application.SpreadCutoverState {
	spreadCutoverOnce.Do(func() { spreadCutoverInst = application.NewSpreadCutoverState() })
	return spreadCutoverInst
}
