package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// The states a server is shown in, from the create at the provider to the confirmed delete.
const (
	lifecycleCreating     = "creating"
	lifecycleEnrolling    = "enrolling"
	lifecycleReady        = "ready"
	lifecycleOffline      = "offline"
	lifecycleCordoned     = "cordoned"
	lifecycleDraining     = "draining"
	lifecycleDrained      = "drained"
	lifecycleDeleting     = "deleting"
	lifecycleDeleteFailed = "delete_failed"
	lifecycleFailed       = "failed"
	lifecycleDeleted      = "deleted"
)

// serverLifecycle is the one state view of a server, the same in the API, the CLI and the dashboard.
type serverLifecycle struct {
	// State is creating, enrolling, ready, offline, cordoned, draining, drained, deleting, delete_failed, failed or deleted.
	State string     `json:"state"`
	Since *time.Time `json:"since,omitempty"`
	// ProviderAnswer is the last thing the provider said about a delete that is not finished.
	ProviderAnswer string `json:"provider_answer,omitempty"`
	Reason         string `json:"reason,omitempty"`
	// NextStep is the CLI command that tries a failed delete again.
	NextStep string `json:"next_step,omitempty"`
	// ProvisionID names the cloud server record behind a delete.
	ProvisionID string `json:"provision_id,omitempty"`
}

func lifecycleTime(t time.Time) *time.Time {
	// ref: 0db8c312ce4e
	if t.IsZero() {
		return nil
	}
	return &t
}

// provisionLifecycle derives the state from the stored row alone, so it is the same after a restart.
func provisionLifecycle(p store.NodeProvision) *serverLifecycle {
	kept := keptNote(p.FailureReason)
	leaked := provisionServerLeaked(p)
	out := &serverLifecycle{ProvisionID: p.ID, Since: lifecycleTime(p.UpdatedAt)}
	switch {
	case p.Status == store.NodeProvisionStatusDestroyed:
		out.State = lifecycleDeleted
	case (p.Status == store.NodeProvisionStatusDestroying && (kept == "" || kept == serverKeptRemoving)) || (leaked && kept == serverKeptRemoving):
		out.State = lifecycleDeleting
		out.ProviderAnswer = "the provider has not confirmed the delete yet"
		if !p.DeleteAcceptedAt.IsZero() {
			out.Since = lifecycleTime(p.DeleteAcceptedAt)
			out.ProviderAnswer = serverKeptRemoving
		}
	// No delete was tried on a runner that is kept for its workloads, so it is still ready.
	case p.Status == store.NodeProvisionStatusReady && (kept == serverKeptWorkloads || kept == serverKeptUnchecked):
		out.State = lifecycleReady
	case kept != "" || leaked:
		out.State = lifecycleDeleteFailed
		if out.Reason = kept; kept == "" {
			out.Reason = p.FailureReason
		}
		out.NextStep = "nodes provisions destroy " + p.ID
	case p.Status == store.NodeProvisionStatusFailed:
		out.State, out.Reason = lifecycleFailed, p.FailureReason
	case p.Status == store.NodeProvisionStatusReady:
		out.State = lifecycleReady
	case p.Status == store.NodeProvisionStatusCreating || p.Status == store.NodeProvisionStatusBooting:
		out.State, out.Reason, out.Since = lifecycleCreating, p.FailureReason, lifecycleTime(p.CreatedAt)
	default:
		out.State, out.Reason, out.Since = lifecycleEnrolling, p.FailureReason, lifecycleTime(p.CreatedAt)
	}
	return out
}

// serverDeletes maps a node id to the unfinished or failed delete of its cloud server.
func (rt *Router) serverDeletes(ctx context.Context, nodes []store.Node) map[string]*serverLifecycle {
	out := map[string]*serverLifecycle{}
	if rt.nodeProvisions == nil {
		return out
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		rt.logger.Warn("api: node lifecycle: list node provisions failed", slog.String("error", err.Error()))
		return out
	}
	free := make([]store.Node, 0, len(nodes))
	claimed := map[string]bool{}
	for _, p := range rows {
		claimed[p.NodeID] = true
	}
	for _, n := range nodes {
		if !claimed[n.ID] {
			free = append(free, n)
		}
	}
	for _, p := range rows {
		l := provisionLifecycle(p)
		if l.State != lifecycleDeleting && l.State != lifecycleDeleteFailed {
			continue
		}
		id := p.NodeID
		if id == "" {
			// A failed row loses its node, which may still have enrolled under the same name.
			n, _ := findProvisionedNode(free, p.Name, p.CreatedAt)
			id = n.ID
		}
		if id != "" {
			out[id] = l
		}
	}
	return out
}

// nodeLifecycle puts an unfinished delete first, then the drain, then whether the agent reports in.
func (rt *Router) nodeLifecycle(ctx context.Context, n store.Node, resources int, deletes map[string]*serverLifecycle) *serverLifecycle {
	if l := deletes[n.ID]; l != nil {
		return l
	}
	switch {
	case n.Status == store.NodeStatusPending:
		return &serverLifecycle{State: lifecycleEnrolling, Since: lifecycleTime(n.CreatedAt)}
	case !n.Schedulable:
		return rt.closedNodeLifecycle(ctx, n.ID, resources)
	case n.Status == store.NodeStatusOffline:
		return &serverLifecycle{State: lifecycleOffline, Since: n.LastSeenAt}
	}
	return &serverLifecycle{State: lifecycleReady}
}

// closedNodeLifecycle calls a node drained only when its last drain finished and nothing is placed on it now.
func (rt *Router) closedNodeLifecycle(ctx context.Context, nodeID string, resources int) *serverLifecycle {
	closed := &serverLifecycle{State: lifecycleCordoned}
	if rt.multiNode == nil {
		return closed
	}
	drains, err := rt.multiNode.store.ListNodeDrains(ctx, nodeID, 1)
	if err != nil {
		rt.logger.Warn("api: node lifecycle: list drains failed", slog.String("node_id", nodeID), slog.String("error", err.Error()))
		return closed
	}
	if len(drains) == 0 {
		return closed
	}
	at := drains[0].FinishedAt
	switch {
	case drains[0].Status == store.NodeMoveStatusRunning:
		closed.State, at = lifecycleDraining, drains[0].StartedAt
	case drains[0].Status == store.NodeMoveStatusSucceeded && resources == 0:
		closed.State = lifecycleDrained
	default:
		return closed
	}
	if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
		closed.Since = &t
	}
	return closed
}

// oneNodeLifecycle is nodeLifecycle for a single node, with its own reads.
func (rt *Router) oneNodeLifecycle(ctx context.Context, n store.Node) *serverLifecycle {
	resources := 0
	if cs, ok := rt.nodes.(nodeResourceCountStore); ok {
		counts, err := cs.NodeResourceCounts(ctx)
		if err != nil {
			// Unknown is never reported as empty.
			resources = 1
		}
		resources += counts[n.ID]
		if n.ID == rt.localNodeID {
			resources += counts[""]
		}
	}
	return rt.nodeLifecycle(ctx, n, resources, rt.serverDeletes(ctx, []store.Node{n}))
}

var errNodeServerDeleting = errors.New("the server of this node is being deleted, so it cannot be put back in service")

// openUnlessDeleting opens the node and returns the provisions it looked at. The caller holds the transition lock, so no
// destroy starts between the check and the change.
func (rt *Router) openUnlessDeleting(ctx context.Context, nodeID string) ([]store.NodeProvision, error) {
	if rt.nodeProvisions == nil {
		return nil, rt.nodes.SetNodeSchedulable(ctx, nodeID, true)
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list node provisions: %w", err)
	}
	for _, p := range rows {
		if p.Status != store.NodeProvisionStatusDestroying && (p.DeleteAcceptedAt.IsZero() || !provisionServerLeaked(p)) {
			continue
		}
		id, err := rt.provisionNodeID(ctx, p)
		if err != nil {
			return nil, err
		}
		if id == nodeID {
			return nil, errNodeServerDeleting
		}
	}
	return rows, rt.nodes.SetNodeSchedulable(ctx, nodeID, true)
}

// ReopenNode is for controllers that lift their own cordon. A node whose server is being deleted stays closed, which
// settles the matter for them: it is not an error to retry.
func (rt *Router) ReopenNode(ctx context.Context, nodeID string) error {
	nodeProvisionTransitionMu.Lock()
	defer nodeProvisionTransitionMu.Unlock()
	_, err := rt.openUnlessDeleting(ctx, nodeID)
	if errors.Is(err, errNodeServerDeleting) {
		rt.logger.Info("api: node stays closed, its server is being deleted", slog.String("node_id", nodeID))
		return nil
	}
	return err
}

// openNodeForApps is the operator's uncordon.
func (rt *Router) openNodeForApps(ctx context.Context, nodeID string) error {
	nodeProvisionTransitionMu.Lock()
	defer nodeProvisionTransitionMu.Unlock()
	rows, err := rt.openUnlessDeleting(ctx, nodeID)
	if err != nil {
		return err
	}
	for _, p := range rows {
		if p.NodeID != nodeID || p.Status != store.NodeProvisionStatusReady || keptNote(p.FailureReason) == "" {
			continue
		}
		// The operator keeps the server, so a delete that failed before is no longer pending.
		if err := rt.nodeProvisions.UpdateNodeProvisionStatus(ctx, p.ID, p.Status, "", p.IPAddress, p.NodeID, withoutKeptNote(p.FailureReason), time.Now()); err != nil {
			rt.logger.Warn("api: uncordon: clear failed delete note failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
		}
	}
	return nil
}
