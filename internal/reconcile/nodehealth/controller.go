// Package nodehealth implements the node health check: the
// reconcile.Controller that converges a node's observed heartbeat
// (internal/store's last_seen_at, kept fresh by internal/agent.Server's.
package nodehealth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// ConditionType is the Type of the single condition this controller
// reports. Exported so internal/api's handleGetNodeHealth (and any
// future caller reading internal/store.GetConditions results) can name
// it without duplicating the string.
const ConditionType = "Heartbeat"

// Store is the narrow surface this controller needs from
// internal/store, so tests can fake it without a real database. *store.DB
// satisfies this structurally.
type Store interface {
	GetNode(ctx context.Context, id string) (*store.Node, error)
	UpdateNodeStatus(ctx context.Context, id string, status store.NodeStatus) error
}

// Controller converges one named node's observed heartbeat (read fresh
// from Store on every Reconcile, never cached) against its Status.
type Controller struct {
	nodeID  string
	store   Store
	timeout time.Duration
	now     func() time.Time
	// pendingExpiry removes a node that enrolled but never connected after this long; 0 disables it.
	pendingExpiry time.Duration
	slowness      func(string) (time.Time, bool, bool)
}

// pendingCleaner is the optional store surface needed to expire a never-connected node.
type pendingCleaner interface {
	DeleteNode(ctx context.Context, id string) error
	ListDesiredServicesByNode(ctx context.Context, nodeID string) ([]store.DesiredService, error)
	ListDesiredDatabasesByNode(ctx context.Context, nodeID string) ([]store.DesiredDatabase, error)
	LatestUnusedReenrollTokenExpiry(ctx context.Context, nodeID string) (time.Time, error)
}

// A signature drift would silently disable expiry, since it is found by type assertion.
var _ pendingCleaner = (*store.DB)(nil)

// WithPendingExpiry frees the name and placement of a node that never connected within d.
func WithPendingExpiry(d time.Duration) Option {
	return func(c *Controller) { c.pendingExpiry = d }
}

// Option configures optional Controller behavior.
type Option func(*Controller)

// WithClock overrides the controller's notion of "now", for
// deterministic tests. Without one configured, time.Now is used.
func WithClock(now func() time.Time) Option {
	return func(c *Controller) { c.now = now }
}

// New builds a Controller for nodeID. timeout is how long since
// LastSeenAt is treated as stale; callers read it from an env var, per
// the house rule against hardcoded thresholds, and this package
// itself has no opinion on a default.
func New(nodeID string, st Store, timeout time.Duration, opts ...Option) *Controller {
	c := &Controller{nodeID: nodeID, store: st, timeout: timeout, now: time.Now}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Name implements reconcile.Controller.
func (c *Controller) Name() string { return "node-health/" + c.nodeID }

// ResponsiveConditionType says whether a connected node answers lookups in time.
const ResponsiveConditionType = "Responsive"

// WithSlowness reports a node that heartbeats but stopped answering lookups.
// probe returns since when, whether it is slow, and whether the node has a session at all.
func WithSlowness(probe func(nodeID string) (since time.Time, slow, known bool)) Option {
	return func(c *Controller) { c.slowness = probe }
}

// Reconcile implements reconcile.Controller.
func (c *Controller) Reconcile(ctx context.Context) (reconcile.Result, error) {
	result, err := c.reconcileHeartbeat(ctx)
	if c.slowness == nil {
		return result, err
	}
	since, slow, known := c.slowness(c.nodeID)
	if !known {
		return result, err
	}
	cond := reconcile.Condition{Type: ResponsiveConditionType, Status: reconcile.ConditionTrue, Reason: "AnsweringInTime", Message: "node answers lookups in time"}
	if slow {
		cond.Status, cond.Reason = reconcile.ConditionFalse, "CallsTimingOut"
		cond.Message = "node is not answering lookups in time since " + since.UTC().Format(time.RFC3339) + ", check its load and container engine"
	}
	result.Conditions = append(result.Conditions, cond)
	return result, err
}

func (c *Controller) reconcileHeartbeat(ctx context.Context) (reconcile.Result, error) {
	node, err := c.store.GetNode(ctx, c.nodeID)
	if errors.Is(err, store.ErrNodeNotFound) {
		// Not a failure: this controller can be built for a node that
		// was deleted between the dynamicSource listing that produced
		// it and this call actually running, the same "not found is a
		// legitimate transient state, not an error" precedent
		// database.Controller's own NoDesiredState result already sets
		// for a deleted database.
		return unknownResult("NodeNotFound", "node no longer exists"), nil
	}
	if err != nil {
		return unknownResult("StoreError", err.Error()), fmt.Errorf("node-health/%s: get node: %w", c.nodeID, err)
	}

	if node.Status == store.NodeStatusPending {
		if res, handled, err := c.expirePending(ctx, node); handled {
			return res, err
		}
		return unknownResult("NeverConnected", "node enrolled but has not connected yet"), nil
	}

	now := c.now()
	since, everSeen := lastSeenAge(node, now)
	if node.Status == store.NodeStatusOffline && everSeen && since <= c.timeout && node.LastSeenAt.After(node.UpdatedAt) {
		// A heartbeat newer than the offline mark means the agent is alive. A graceful
		// disconnect never qualifies: its last heartbeat precedes the mark.
		if err := c.store.UpdateNodeStatus(ctx, c.nodeID, store.NodeStatusOnline); err != nil {
			return unknownResult("MarkOnlineFailed", err.Error()),
				fmt.Errorf("node-health/%s: mark online: %w", c.nodeID, err)
		}
		return trueResult("HeartbeatRecent", fmt.Sprintf("heartbeat received %s ago", since.Round(time.Second))), nil
	}
	if node.Status == store.NodeStatusOnline && (!everSeen || since > c.timeout) && c.awaitingFirstHeartbeat(node, now, everSeen) {
		// The connect path flips status synchronously but its first last_seen write is
		// buffered, so a pass in that gap must not read the old value as stale.
		return unknownResult("AwaitingHeartbeat", "node just connected, waiting for its first heartbeat"), nil
	}
	if !everSeen || since > c.timeout {
		msg := staleMessage(c.timeout, everSeen, since)

		// Only actually flip Status when it's still Online: an already-
		// Offline node (e.g. one that disconnected gracefully, which
		// Server.Session's own defer already marked Offline) has
		// nothing left to converge here, matching every other
		// controller's "cheap no-op when nothing changed" idempotency
		// requirement (the reconciler contract, this package's own doc comment).
		if node.Status == store.NodeStatusOnline {
			if err := c.store.UpdateNodeStatus(ctx, c.nodeID, store.NodeStatusOffline); err != nil {
				return unknownResult("MarkOfflineFailed", err.Error()),
					fmt.Errorf("node-health/%s: mark offline: %w", c.nodeID, err)
			}
		}
		return falseResult("HeartbeatStale", msg), nil
	}

	return trueResult("HeartbeatRecent", fmt.Sprintf("heartbeat received %s ago", since.Round(time.Second))), nil
}

// awaitingFirstHeartbeat is true while status flipped online less than timeout ago and no heartbeat newer than that flip is recorded.
func (c *Controller) awaitingFirstHeartbeat(node *store.Node, now time.Time, everSeen bool) bool {
	if node.UpdatedAt.IsZero() || now.Sub(node.UpdatedAt) >= c.timeout {
		return false
	}
	return !everSeen || node.LastSeenAt.Before(node.UpdatedAt)
}

// lastSeenAge returns how long ago node.LastSeenAt was, and whether it
// was ever set at all (a node can be Online in Status only through
// Server.Session, which always touches LastSeenAt before registering
// the connection, so a nil LastSeenAt on a non-Pending node is not
// expected in practice, but is handled as "stale" rather than assumed
// impossible, the same defensive posture notReady's own callers already
// take toward unexpected states elsewhere in this codebase).
func lastSeenAge(node *store.Node, now time.Time) (age time.Duration, everSeen bool) {
	if node.LastSeenAt == nil {
		return 0, false
	}
	return now.Sub(*node.LastSeenAt), true
}

func staleMessage(timeout time.Duration, everSeen bool, since time.Duration) string {
	if !everSeen {
		return fmt.Sprintf("no heartbeat ever recorded (timeout %s)", timeout)
	}
	return fmt.Sprintf("no heartbeat received for %s, over the %s timeout", since.Round(time.Second), timeout)
}

func trueResult(reason, message string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: ConditionType, Status: reconcile.ConditionTrue, Reason: reason, Message: message,
	}}}
}

func falseResult(reason, message string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: ConditionType, Status: reconcile.ConditionFalse, Reason: reason, Message: message,
	}}}
}

func unknownResult(reason, message string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: ConditionType, Status: reconcile.ConditionUnknown, Reason: reason, Message: message,
	}}}
}

// expirePending deletes a node that has sat pending without ever connecting past pendingExpiry, so its name is reusable and it stops counting in placement.
func (c *Controller) expirePending(ctx context.Context, node *store.Node) (reconcile.Result, bool, error) {
	cleaner, ok := c.store.(pendingCleaner)
	if !ok || c.pendingExpiry <= 0 || node.LastSeenAt != nil || c.now().Sub(node.CreatedAt) < c.pendingExpiry {
		return reconcile.Result{}, false, nil
	}
	// A join command handed out since creation gets the same window, so it is not dead on arrival.
	reenroll, err := cleaner.LatestUnusedReenrollTokenExpiry(ctx, node.ID)
	if err != nil {
		return unknownResult("StoreError", err.Error()), true, fmt.Errorf("node-health/%s: read re-enroll tokens: %w", c.nodeID, err)
	}
	since := node.CreatedAt
	if node.CertRenewedAt != nil && node.CertRenewedAt.After(since) {
		since = *node.CertRenewedAt
	}
	if reenroll.After(since) {
		since = reenroll
	}
	if c.now().Sub(since) < c.pendingExpiry {
		return reconcile.Result{}, false, nil
	}
	services, err := cleaner.ListDesiredServicesByNode(ctx, node.ID)
	if err != nil {
		return unknownResult("StoreError", err.Error()), true, fmt.Errorf("node-health/%s: list placed services: %w", c.nodeID, err)
	}
	databases, err := cleaner.ListDesiredDatabasesByNode(ctx, node.ID)
	if err != nil {
		return unknownResult("StoreError", err.Error()), true, fmt.Errorf("node-health/%s: list placed databases: %w", c.nodeID, err)
	}
	if len(services) > 0 || len(databases) > 0 {
		return reconcile.Result{}, false, nil
	}
	if err := cleaner.DeleteNode(ctx, node.ID); errors.Is(err, store.ErrNodeHoldsData) || errors.Is(err, store.ErrNodeHostsReplicas) || errors.Is(err, store.ErrNodeHasSpreadCleanup) {
		return reconcile.Result{}, false, nil
	} else if err != nil {
		return unknownResult("ExpireFailed", err.Error()), true, fmt.Errorf("node-health/%s: expire never-connected node: %w", c.nodeID, err)
	}
	return unknownResult("NeverConnectedExpired", "node never connected and was removed so its name can be reused"), true, nil
}
