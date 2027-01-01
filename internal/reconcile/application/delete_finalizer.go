package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// TeardownStore is the persistence DeleteFinalizer needs. *store.DB satisfies it.
type TeardownStore interface {
	ServiceStore
	AddPendingTeardown(ctx context.Context, name, nodeID string) error
	DeletePendingTeardown(ctx context.Context, name string) error
	RecordPendingTeardownFailure(ctx context.Context, name, cause string) error
	ListPendingTeardowns(ctx context.Context) ([]store.PendingTeardown, error)
	GetNode(ctx context.Context, id string) (*store.Node, error)
}

// RuntimeResolver maps a node ID to the runtime that reaches it.
type RuntimeResolver func(nodeID string) (docker.Runtime, error)

// DeleteFinalizer removes the containers of deleted or moved apps. A tombstone is
// written before desired state is deleted and cleared only after the
// containers are confirmed gone, so an unreachable node or a failed stop is
// retried on every reconcile pass instead of orphaning containers.
type DeleteFinalizer struct {
	store   TeardownStore
	resolve RuntimeResolver
	opts    []Option
	logger  *slog.Logger
}

// NewDeleteFinalizer builds a DeleteFinalizer. opts are applied to the
// throwaway Controller used for container matching (instance ID, prefix).
func NewDeleteFinalizer(s TeardownStore, resolve RuntimeResolver, logger *slog.Logger, opts ...Option) *DeleteFinalizer {
	if logger == nil {
		logger = slog.Default()
	}
	return &DeleteFinalizer{store: s, resolve: resolve, opts: opts, logger: logger}
}

// Name implements reconcile.Controller.
func (f *DeleteFinalizer) Name() string { return "application/delete-finalizer" }

// Begin writes the tombstone for name. Call before deleting desired state.
func (f *DeleteFinalizer) Begin(ctx context.Context, name, nodeID string) error {
	nodeID, err := f.withReplicaNodes(ctx, name, nodeID)
	if err != nil {
		return fmt.Errorf("record teardown for %q: %w", name, err)
	}
	if err := f.store.AddPendingTeardown(ctx, name, nodeID); err != nil {
		return fmt.Errorf("record teardown for %q: %w", name, err)
	}
	return nil
}

// Finalize tears name's containers down on nodeID and clears its tombstone.
// On failure the tombstone stays and the cause is recorded for retry.
func (f *DeleteFinalizer) Finalize(ctx context.Context, name, nodeID string) error {
	err := f.teardown(ctx, name, nodeID)
	if err != nil {
		if rerr := f.store.RecordPendingTeardownFailure(ctx, name, err.Error()); rerr != nil {
			f.logger.Error("application: record teardown failure", slog.String("error", rerr.Error()), slog.String("name", name))
		}
		return err
	}
	if err := f.store.DeletePendingTeardown(ctx, name); err != nil {
		return fmt.Errorf("clear teardown tombstone for %q: %w", name, err)
	}
	return nil
}

func (f *DeleteFinalizer) teardown(ctx context.Context, name, nodeID string) error {
	nodes := splitTeardownNodes(nodeID)
	// A tombstone written at delete time may list more nodes than the caller knows.
	// Unread means unknown nodes, so fail and keep the tombstone for retry.
	pending, err := f.store.ListPendingTeardowns(ctx)
	if err != nil {
		return fmt.Errorf("list pending teardowns for %q: %w", name, err)
	}
	for _, p := range pending {
		if p.Name != name {
			continue
		}
		for _, n := range splitTeardownNodes(p.NodeID) {
			if !slices.Contains(nodes, n) {
				nodes = append(nodes, n)
			}
		}
	}
	nodes, err = f.withoutLiveNodes(ctx, name, nodes, false)
	if err != nil {
		return err
	}
	var errs []error
	for _, node := range nodes {
		runtime, err := f.resolve(node)
		if err != nil {
			errs = append(errs, fmt.Errorf("resolve node %q runtime: %w", node, err))
			continue
		}
		if err := New(name, f.store, runtime, f.opts...).Teardown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("remove containers on node %q: %w", node, err))
		}
	}
	return errors.Join(errs...)
}

// teardownNodeSep joins the nodes of a spread app into the tombstone's single node column.
// Node ids never contain it, and a lone id parses back to itself.
const teardownNodeSep = ","

func splitTeardownNodes(joined string) []string {
	return strings.Split(joined, teardownNodeSep)
}

// withoutLiveNodes drops the nodes the app's current desired state still occupies (its home or a
// replica node): the containers there belong to the live app, not to the teardown. A direct
// Finalize runs while a deleting app still has its row, so only retries (home true) skip the home.
func (f *DeleteFinalizer) withoutLiveNodes(ctx context.Context, name string, nodes []string, home bool) ([]string, error) {
	svc, err := f.store.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nodes, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load %q: %w", name, err)
	}
	kept := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if (!home || n != svc.NodeID) && !slices.Contains(svc.ReplicaNodes, n) {
			kept = append(kept, n)
		}
	}
	return kept, nil
}

// withReplicaNodes widens a delete of a spread app to every node that runs a replica.
func (f *DeleteFinalizer) withReplicaNodes(ctx context.Context, name, nodeID string) (string, error) {
	svc, err := f.store.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nodeID, nil
	}
	if err != nil {
		return "", fmt.Errorf("load %q: %w", name, err)
	}
	if svc.NodeID != nodeID || len(svc.ReplicaNodes) == 0 {
		return nodeID, nil
	}
	nodes := []string{nodeID}
	for _, n := range svc.ReplicaNodes {
		if !slices.Contains(nodes, n) {
			nodes = append(nodes, n)
		}
	}
	return strings.Join(nodes, teardownNodeSep), nil
}

// nodeLister is satisfied by *store.DB; app services can span nodes, so the
// network is removed on every enrolled node, not only the deleted service's.
type nodeLister interface {
	ListNodes(ctx context.Context) ([]store.Node, error)
}

// RemoveAppNetwork drops appID's per-app network on nodeID and on every other
// enrolled node once the app is gone. It keeps networks owned by another
// instance or with unmanaged containers attached, and tolerates not-found.
func (f *DeleteFinalizer) RemoveAppNetwork(ctx context.Context, appID, nodeID string) error {
	nodes := []string{nodeID}
	seen := map[string]bool{nodeID: true}
	if nl, ok := f.store.(nodeLister); ok {
		list, err := nl.ListNodes(ctx)
		if err != nil {
			return fmt.Errorf("list nodes: %w", err)
		}
		for _, n := range list {
			if !seen[n.ID] {
				seen[n.ID] = true
				nodes = append(nodes, n.ID)
			}
		}
	}
	var errs []error
	for _, id := range nodes {
		if err := f.removeAppNetworkOn(ctx, appID, id, id == nodeID); err != nil {
			errs = append(errs, fmt.Errorf("node %q: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

func (f *DeleteFinalizer) removeAppNetworkOn(ctx context.Context, appID, nodeID string, ranService bool) error {
	runtime, err := f.resolve(nodeID)
	if err != nil {
		return fmt.Errorf("resolve node %q runtime: %w", nodeID, err)
	}
	ctrl := New("", f.store, runtime, f.opts...)
	name := NetworkName(ctrl.networkPrefix, appID)
	if admin, ok := runtime.(docker.NetworkAdmin); ok {
		details, err := admin.DescribeNetworks(ctx, name)
		if err != nil {
			return fmt.Errorf("describe network %q: %w", name, err)
		}
		for _, d := range details {
			if d.Name != name || d.Attached > 0 {
				continue
			}
			if owner, labeled := d.Labels[appspec.InstanceLabelKey]; ctrl.instanceID != "" && (!labeled || owner != ctrl.instanceID) {
				continue
			}
			if _, err := admin.RemoveNetworkIfEmpty(ctx, name); err != nil {
				return fmt.Errorf("remove network %q: %w", name, err)
			}
			f.logger.Info("application: removed app network", slog.String("app_id", appID), slog.String("node_id", nodeID), slog.String("network", name), slog.String("network_id", d.ID))
		}
		return f.removeUserNetworks(ctx, admin, ctrl, appID)
	}
	// Older agents create unlabeled networks. Those go only on the node that ran this app's
	// service, by exact name; residual risk: a sibling's same-named unlabeled network there.
	// The agent's RemoveNetwork itself refuses while an unmanaged container is attached.
	observed, err := runtime.ListNetworksByPrefix(ctx, name)
	if err != nil {
		return fmt.Errorf("list network %q: %w", name, err)
	}
	for _, n := range observed {
		if n.Name != name {
			continue
		}
		owner, labeled := n.Labels[appspec.InstanceLabelKey]
		if ctrl.instanceID != "" && ((labeled && owner != ctrl.instanceID) || (!labeled && !ranService)) {
			continue
		}
		if err := runtime.RemoveNetwork(ctx, name); err != nil {
			if docker.IsNetworkInUse(err) {
				f.logger.Warn("application: app network kept, unmanaged container attached", slog.String("app_id", appID), slog.String("node_id", nodeID), slog.String("network", name))
				continue
			}
			return fmt.Errorf("remove network %q: %w", name, err)
		}
		f.logger.Info("application: removed app network", slog.String("app_id", appID), slog.String("node_id", nodeID), slog.String("network", name), slog.String("network_id", n.ID))
	}
	return nil
}

// Reconcile implements reconcile.Controller: retries every tombstone.
func (f *DeleteFinalizer) Reconcile(ctx context.Context) (reconcile.Result, error) {
	pending, err := f.store.ListPendingTeardowns(ctx)
	if err != nil {
		return notReady("ListPendingTeardownsFailed", err), fmt.Errorf("application/delete-finalizer: %w", err)
	}
	if len(pending) == 0 {
		return ready("NothingToFinalize"), nil
	}
	var errs []error
	for _, p := range pending {
		listed := splitTeardownNodes(p.NodeID)
		nodes, err := f.withoutLiveNodes(ctx, p.Name, listed, true)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		// A node removed from the fleet cannot be reached; if it re-enrols, the orphan reaper finds what it still runs.
		nodes = slices.DeleteFunc(nodes, func(n string) bool {
			if n == "" {
				return false
			}
			if _, gerr := f.store.GetNode(ctx, n); errors.Is(gerr, store.ErrNodeNotFound) {
				f.logger.Warn("application: dropping teardown for a removed node", slog.String("name", p.Name), slog.String("node_id", n))
				return true
			}
			return false
		})
		if len(nodes) == 0 {
			if derr := f.store.DeletePendingTeardown(ctx, p.Name); derr != nil {
				errs = append(errs, derr)
			}
			continue
		}
		if len(nodes) != len(listed) {
			p.NodeID = strings.Join(nodes, teardownNodeSep)
			if aerr := f.store.AddPendingTeardown(ctx, p.Name, p.NodeID); aerr != nil {
				errs = append(errs, aerr)
				continue
			}
		}
		tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		ferr := f.Finalize(tctx, p.Name, p.NodeID)
		cancel()
		if ferr != nil {
			f.logger.Warn("application: teardown of deleted app still pending", slog.String("name", p.Name), slog.String("node_id", p.NodeID), slog.String("error", ferr.Error()))
			errs = append(errs, fmt.Errorf("%s: %w", p.Name, ferr))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return notReady("TeardownPending", err), fmt.Errorf("application/delete-finalizer: %w", err)
	}
	return ready("TeardownsFinalized"), nil
}
