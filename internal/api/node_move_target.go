package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

var _ nodemove.SafetyCopyKeeper = (*moveExecutor)(nil)

// safetyCopyMark is in the name of every volume holding a target's earlier data.
const safetyCopyMark = "-premove-"

func safetyCopyName(m store.NodeMove) string {
	// ref: 8dea80c17ca5
	return database.DataVolumeName(m.Resource) + safetyCopyMark + m.ID
}

// moveContainers lists the containers of one app or database on a node.
func moveContainers(ctx context.Context, runtime docker.Runtime, kind, name string) ([]docker.ContainerState, error) {
	if kind == store.NodeMoveKindDatabase {
		st, err := runtime.InspectByName(ctx, database.ContainerName(name))
		if err != nil || st == nil {
			return nil, err
		}
		return []docker.ContainerState{*st}, nil
	}
	all, err := runtime.ListByPrefix(ctx, name+"-")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(c docker.ContainerState) bool {
		svc, ok := application.ParseContainerName(c.Name)
		return !ok || svc != name
	}), nil
}

// TargetContainers implements nodemove.TargetExecutor.
func (e *moveExecutor) TargetContainers(ctx context.Context, m store.NodeMove) ([]string, error) {
	if e.sameNode(m.FromNodeID, m.ToNodeID) {
		return nil, nodemove.Permanent(errors.New("the source and the target are the same node"))
	}
	if m.Kind == store.NodeMoveKindApp && !m.Stateful {
		svc, err := e.rt.apps.GetDesiredService(ctx, m.Resource)
		if err != nil {
			return nil, err
		}
		// Replicas of a stateless app may be spread over nodes, the target included.
		if svc.Replicas > 1 || isPerNode(*svc) {
			return nil, nil
		}
	}
	runtime, err := e.rt.execRuntimeFor(m.ToNodeID)
	if err != nil {
		return nil, fmt.Errorf("resolve target runtime: %w", err)
	}
	list, err := moveContainers(ctx, runtime, m.Kind, m.Resource)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(list))
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	return ids, nil
}

// RunningOn implements nodemove.TargetExecutor.
func (e *moveExecutor) RunningOn(ctx context.Context, kind, name, nodeID string) (bool, error) {
	runtime, err := e.rt.execRuntimeFor(nodeID)
	if err != nil {
		return false, err
	}
	list, err := moveContainers(ctx, runtime, kind, name)
	return slices.ContainsFunc(list, func(c docker.ContainerState) bool { return c.Running }), err
}

// volumesOn indexes a node's named volumes; a node that cannot answer is an error.
func (e *moveExecutor) volumesOn(ctx context.Context, nodeID string) (map[string]docker.NamedVolume, error) {
	if e.rt.isLocalNode(nodeID) && e.rt.orphanedVolumes == nil {
		return nil, errors.New("volume listing is not configured on this control plane")
	}
	vols, err := e.rt.listNodeVolumes(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]docker.NamedVolume, len(vols))
	for _, v := range vols {
		out[v.Name] = v
	}
	return out, nil
}

// MissingVolumes implements nodemove.TargetExecutor. A node that cannot list its
// volumes yields none, so a rollback there deletes nothing.
func (e *moveExecutor) MissingVolumes(ctx context.Context, m store.NodeMove) ([]string, error) {
	have, err := e.volumesOn(ctx, m.ToNodeID)
	if err != nil {
		e.rt.logger.Warn("api: node move cannot list the target's volumes, a rollback will keep them", slog.String("move_id", m.ID), slog.String("error", err.Error()))
		return nil, nil
	}
	want := m.Volumes
	if m.Kind == store.NodeMoveKindDatabase {
		want = databaseVolumeNames(m.Resource)
	}
	return slices.DeleteFunc(slices.Clone(want), func(v string) bool { _, ok := have[v]; return ok }), nil
}

// RemoveCreatedVolumes implements nodemove.TargetExecutor.
func (e *moveExecutor) RemoveCreatedVolumes(ctx context.Context, m store.NodeMove, volumes []string) error {
	target, err := e.volumesOn(ctx, m.ToNodeID)
	if err != nil {
		return fmt.Errorf("list volumes on the target: %w", err)
	}
	source, err := e.volumesOn(ctx, m.FromNodeID)
	if err != nil {
		return fmt.Errorf("list volumes on the source: %w", err)
	}
	var kept []string
	for _, v := range volumes {
		if _, ok := target[v]; !ok {
			continue
		}
		// The target's copy may be the only one left.
		if _, ok := source[v]; !ok {
			kept = append(kept, v)
			continue
		}
		if err := e.rt.removeNodeVolume(ctx, m.ToNodeID, v); err != nil {
			return fmt.Errorf("remove volume %q from the target: %w", v, err)
		}
	}
	if len(kept) > 0 {
		return nodemove.Permanent(fmt.Errorf("volumes kept on the target because the source does not have them: %s", strings.Join(kept, ", ")))
	}
	return nil
}

// SetAside implements nodemove.LogicalExecutor.
func (e *moveExecutor) SetAside(ctx context.Context, m store.NodeMove) (string, error) {
	runtime, err := e.rt.execRuntimeFor(m.ToNodeID)
	if err != nil {
		return "", fmt.Errorf("resolve target runtime: %w", err)
	}
	volume := database.DataVolumeName(m.Resource)
	// Created through the runtime so it carries the labels volume lists filter on.
	if err := runtime.EnsureVolume(ctx, volume); err != nil {
		return "", err
	}
	// A volume list can hide volumes, so the files themselves decide.
	if has, err := backup.VolumeHasFiles(ctx, runtime, volume); err != nil || !has {
		return "", err
	}
	name := safetyCopyName(m)
	if err := runtime.EnsureVolume(ctx, name); err != nil {
		return "", err
	}
	if err := backup.CopyVolume(ctx, runtime, volume, name); err != nil {
		return "", errors.Join(err, e.dropPartialCopy(ctx, m.ToNodeID, name))
	}
	return name, nil
}

// dropPartialCopy removes an unfinished safety copy, also after a cancel. The
// original volume is not wiped until a finished copy is recorded.
func (e *moveExecutor) dropPartialCopy(ctx context.Context, nodeID, name string) error {
	if e.rt.isLocalNode(nodeID) && e.rt.orphanedVolumes == nil {
		return fmt.Errorf("unfinished copy left in volume %q: volume removal is not configured", name)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), leftoverVolumeTimeout())
	defer cancel()
	if err := e.rt.removeNodeVolume(ctx, nodeID, name); err != nil {
		return fmt.Errorf("unfinished copy left in volume %q: %w", name, err)
	}
	return nil
}

// WipeTarget implements nodemove.LogicalExecutor.
func (e *moveExecutor) WipeTarget(ctx context.Context, m store.NodeMove) error {
	runtime, err := e.rt.execRuntimeFor(m.ToNodeID)
	if err != nil {
		return fmt.Errorf("resolve target runtime: %w", err)
	}
	return backup.WipeVolume(ctx, runtime, database.DataVolumeName(m.Resource))
}

// SafetyCopyRetention implements nodemove.SafetyCopyKeeper.
func (e *moveExecutor) SafetyCopyRetention(ctx context.Context) time.Duration {
	return time.Duration(e.rt.RuntimeSettings().Int(ctx, runtimesettings.KeyNodeMoveSafetyCopyDays)) * 24 * time.Hour
}

// RemoveSafetyCopy implements nodemove.SafetyCopyKeeper. A deleted database or
// one whose volume cannot be seen keeps its copy, which may be the last one.
func (e *moveExecutor) RemoveSafetyCopy(ctx context.Context, m store.NodeMove, volume string) error {
	if volume != safetyCopyName(m) {
		return fmt.Errorf("%q is not the safety copy of move %s", volume, m.ID)
	}
	running, err := e.rt.multiNode.store.ListNodeMoves(ctx, store.NodeMoveFilter{Kind: m.Kind, Resource: m.Resource, Status: store.NodeMoveStatusRunning, Limit: 1})
	if err != nil {
		return err
	}
	if len(running) > 0 {
		return errors.New("the database is being moved")
	}
	db, err := e.rt.databases.GetDesiredDatabase(ctx, m.Resource)
	if err != nil {
		return fmt.Errorf("confirm the database still exists: %w", err)
	}
	live, err := e.volumesOn(ctx, db.NodeID)
	if err != nil {
		return fmt.Errorf("confirm the live data volume: %w", err)
	}
	if _, ok := live[database.DataVolumeName(m.Resource)]; !ok {
		return errors.New("the database's own data volume was not found")
	}
	up, err := e.RunningOn(ctx, m.Kind, m.Resource, db.NodeID)
	if err != nil {
		return fmt.Errorf("confirm the database runs: %w", err)
	}
	if !up {
		return errors.New("the database is not running")
	}
	onTarget, err := e.volumesOn(ctx, m.ToNodeID)
	if err != nil {
		return fmt.Errorf("list volumes on the node: %w", err)
	}
	if _, ok := onTarget[volume]; !ok {
		// Already removed by hand.
		return nil
	}
	return e.rt.removeNodeVolume(ctx, m.ToNodeID, volume)
}
