package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const errCodeNodeOffline = "node_offline"

// queueWhileOffline reads the explicit opt-in for lifecycle requests that carry
// no body (restart, start, stop).
func queueWhileOffline(r *http.Request) bool {
	return r.URL.Query().Get("queue_while_offline") == "true"
}

// offlineNodeFor returns the node hosting svc when it is offline, nil when the app is local, the node
// no longer exists or the node is reachable. A node that cannot be read is an error, never "reachable".
func (rt *Router) offlineNodeFor(ctx context.Context, svc store.DesiredService) (*store.Node, error) {
	if rt.nodes == nil || svc.NodeID == "" {
		return nil, nil
	}
	n, err := rt.nodes.GetNode(ctx, svc.NodeID)
	if errors.Is(err, store.ErrNodeNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load server: %w", err)
	}
	if n == nil || n.Status != store.NodeStatusOffline {
		return nil, nil
	}
	return n, nil
}

// offlineOrUnknown picks the attempt row of a change already saved: only a readable, reachable node applies it now.
func (rt *Router) offlineOrUnknown(ctx context.Context, svc store.DesiredService) bool {
	n, err := rt.offlineNodeFor(ctx, svc)
	return err != nil || n != nil
}

func (rt *Router) writeNodeUnreadable(w http.ResponseWriter, name string, err error) {
	rt.logger.Error("api: check offline server failed", slog.String("name", name), slog.String("error", err.Error()))
	writeError(w, http.StatusServiceUnavailable, "the app's server could not be checked, so nothing was changed; retry shortly")
}

func offlineNodeSummary(n *store.Node) string {
	if n.LastSeenAt == nil {
		return fmt.Sprintf("node %s is offline", n.Name)
	}
	return fmt.Sprintf("node %s is offline (unseen for %s)", n.Name, time.Since(*n.LastSeenAt).Round(time.Second))
}

// refuseOfflineNode writes a 409 and reports true when svc's node is offline
// and the caller did not opt in to queueing, or a 503 when the node cannot be
// read. Nothing is changed in either case.
func (rt *Router) refuseOfflineNode(ctx context.Context, w http.ResponseWriter, svc store.DesiredService, queue bool) bool {
	n, err := rt.offlineNodeFor(ctx, svc)
	if err != nil {
		rt.writeNodeUnreadable(w, svc.Name, err)
		return true
	}
	if n == nil || queue {
		return false
	}
	writeCodedError(w, http.StatusConflict, errCodeNodeOffline,
		offlineNodeSummary(n)+", so this change would not be applied: bring the node back, or move the app with `apps set-node <app> <node-id>` / `nodes drain`. "+
			"To let it wait and apply when the node returns, retry with queue_while_offline (CLI --queue-while-offline).")
	return true
}

// recordPendingAttempt stores a change accepted for an offline node as pending,
// never as a succeeded rollout.
func (rt *Router) recordPendingAttempt(ctx context.Context, svc store.DesiredService, image, source string) string {
	id, err := store.NewDeployAttemptID()
	if err != nil {
		rt.logger.Error("api: record pending attempt: mint id failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
		return ""
	}
	reason := "queued while the node is offline; applies when it reconnects"
	if n, nerr := rt.offlineNodeFor(ctx, svc); nerr == nil && n != nil {
		reason = "queued while node " + n.Name + " is offline; applies when it reconnects"
	}
	attempt := store.DeployAttempt{
		ID: id, ServiceName: svc.Name, Image: image, Source: source,
		Status: store.DeployAttemptStatusPending, StartedAt: time.Now(),
		Snapshot: store.NewDeployAttemptSnapshot(svc), Reason: reason,
	}
	rt.inheritCommit(ctx, &attempt)
	if err := rt.deployAttempts.SaveDeployAttempt(ctx, attempt); err != nil {
		rt.logger.Error("api: record pending attempt failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
		return ""
	}
	return id
}
