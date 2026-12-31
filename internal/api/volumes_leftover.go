package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// anyNode marks a volume that may be in use on every server.
const anyNode = "*"

const statusDataKept = "data_kept"

// statusTeardownPending says the row is gone but its containers are still being removed.
const statusTeardownPending = "teardown_pending"

// unremovedVolume is a volume a data delete could not remove, and why.
type unremovedVolume struct {
	Name     string `json:"name"`
	NodeID   string `json:"node_id,omitempty"`
	NodeName string `json:"node_name,omitempty"`
	Reason   string `json:"reason"`
}

// volumeTarget is one volume on one server; shared marks one another resource also uses, so it stays.
type volumeTarget struct {
	node, name string
	shared     bool
}

type movedCopy struct {
	kind, resource string
}

// volumeUse says which servers legitimately hold each volume and where finished moves left copies behind.
type volumeUse struct {
	holders map[string]map[string]bool
	moved   map[volumeTarget]movedCopy
	busy    map[string]bool
}

func (u volumeUse) heldOn(volume, node string) bool {
	// ref: 588ffec6ff2a
	return slices.ContainsFunc(store.VolumeKeys(u.holders, volume), func(k string) bool {
		return u.holders[k][node] || u.holders[k][anyNode]
	})
}

// appMoveVolumeStep prefixes the step that copies one volume of an app volume move.
const appMoveVolumeStep = "move_volume:"

// leftover reports whether the volume on node belongs to nothing that runs there.
func (u volumeUse) leftover(node, volume string) bool {
	if store.VolumeListed(u.busy, volume) || u.heldOn(volume, node) {
		return false
	}
	_, moved := u.moved[volumeTarget{node: node, name: volume}]
	return moved || !store.VolumeListed(u.holders, volume)
}

// volumeNode folds every spelling of the control plane's own node into "".
func (rt *Router) volumeNode(nodeID string) string {
	if nodeID == localNodeLabel || rt.isLocalNode(nodeID) {
		return ""
	}
	return nodeID
}

// finishedAndRunningMoves merges node moves with app volume moves (apps set-node --with-volumes).
func (rt *Router) finishedAndRunningMoves(ctx context.Context) ([]store.NodeMove, error) {
	var moves []store.NodeMove
	if rt.multiNode != nil {
		var err error
		if moves, err = rt.multiNode.store.ListNodeMoves(ctx, store.NodeMoveFilter{}); err != nil {
			return nil, fmt.Errorf("list node moves: %w", err)
		}
	}
	appMoves, err := rt.appVolumeMoves.ListAllAppVolumeMoves(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app volume moves: %w", err)
	}
	for _, m := range appMoves {
		nm, err := rt.appMoveAsNodeMove(ctx, m)
		if err != nil {
			return nil, err
		}
		moves = append(moves, nm)
	}
	return moves, nil
}

// appMoveAsNodeMove names the volumes a move touches: copied ones once done, all of the app's while it runs.
func (rt *Router) appMoveAsNodeMove(ctx context.Context, m store.AppVolumeMove) (store.NodeMove, error) {
	out := store.NodeMove{ID: m.ID, Kind: store.NodeMoveKindApp, Resource: m.ServiceName, FromNodeID: m.FromNodeID, ToNodeID: m.ToNodeID, StartedAt: m.StartedAt, Status: store.NodeMoveStatusFailed}
	switch m.Status {
	case store.BackupStatusRunning:
		out.Status = store.NodeMoveStatusRunning
		svc, err := rt.apps.GetDesiredService(ctx, m.ServiceName)
		if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			return out, fmt.Errorf("load moving app %q: %w", m.ServiceName, err)
		}
		if err == nil {
			if out.Volumes, err = rt.volumesToMove(ctx, *svc); err != nil {
				return out, err
			}
		}
	case store.BackupStatusSucceeded:
		out.Status = store.NodeMoveStatusSucceeded
	}
	for _, s := range m.Steps {
		name, ok := strings.CutPrefix(s.Name, appMoveVolumeStep)
		if ok && (out.Status == store.NodeMoveStatusRunning || s.Status == store.BackupStatusSucceeded) {
			out.Volumes = append(out.Volumes, name)
		}
	}
	return out, nil
}

// busyVolumes is every volume a running move may still be reading or writing.
func (rt *Router) busyVolumes(ctx context.Context) (map[string]bool, error) {
	moves, err := rt.finishedAndRunningMoves(ctx)
	if err != nil {
		return nil, err
	}
	busy := map[string]bool{}
	for _, m := range moves {
		if m.Status == store.NodeMoveStatusRunning {
			for _, v := range m.Volumes {
				busy[v] = true
			}
		}
	}
	return busy, rt.addUnfinishedRestores(ctx, busy)
}

// volumeUse reads current placement and move history. The named resource is left out, for its own delete.
func (rt *Router) volumeUse(ctx context.Context, skipKind, skipName string) (volumeUse, error) {
	u := volumeUse{holders: map[string]map[string]bool{}, moved: map[volumeTarget]movedCopy{}, busy: map[string]bool{}}
	hold := func(volume, node string) {
		if u.holders[volume] == nil {
			u.holders[volume] = map[string]bool{}
		}
		u.holders[volume][node] = true
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return u, fmt.Errorf("list desired services: %w", err)
	}
	released, err := rt.releasedVolumes(ctx)
	if err != nil {
		return u, fmt.Errorf("list released volumes: %w", err)
	}
	// On a delete, the app's own retained deploy copies do not count as other users of its data.
	var retained map[string]bool
	if skipKind != "" {
		retained = rt.retainedDeployServices(ctx)
	}
	for _, svc := range services {
		if retained[svc.Name] || (skipKind == store.NodeMoveKindApp && svc.Name == skipName) {
			continue
		}
		for _, v := range volumesInUse(svc, released) {
			for _, n := range rt.appVolumeNodes(svc) {
				hold(v, n)
			}
		}
	}
	databases, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return u, fmt.Errorf("list desired databases: %w", err)
	}
	copies, _ := rt.databases.(interface {
		ListDatabaseCopies(ctx context.Context, name string) ([]store.DatabaseCopy, error)
	})
	for _, d := range databases {
		if skipKind == store.NodeMoveKindDatabase && d.Name == skipName {
			continue
		}
		nodes := []string{rt.volumeNode(d.NodeID)}
		if copies != nil {
			rows, err := copies.ListDatabaseCopies(ctx, d.Name)
			if err != nil {
				return u, fmt.Errorf("list copies of database %q: %w", d.Name, err)
			}
			for _, c := range rows {
				nodes = append(nodes, rt.volumeNode(c.NodeID))
			}
		}
		for _, v := range databaseVolumeNames(d.Name) {
			for _, n := range nodes {
				hold(v, n)
			}
		}
	}
	snapshots, err := rt.majorUpgrades.ListMajorUpgradeSnapshots(ctx)
	if err != nil {
		return u, fmt.Errorf("list major upgrade snapshots: %w", err)
	}
	for _, s := range snapshots {
		if skipKind == store.NodeMoveKindDatabase && s.DatabaseName == skipName {
			continue
		}
		hold(s.SnapshotVolume, anyNode)
	}
	// A running upgrade may need its snapshot to revert.
	runs, err := rt.majorUpgrades.ListActiveDBUpgradeRuns(ctx)
	if err != nil {
		return u, fmt.Errorf("list running upgrades: %w", err)
	}
	for _, r := range runs {
		if r.SnapshotVolume != "" && (skipKind != store.NodeMoveKindDatabase || r.DatabaseName != skipName) {
			hold(r.SnapshotVolume, anyNode)
		}
	}
	moves, err := rt.finishedAndRunningMoves(ctx)
	if err != nil {
		return u, err
	}
	for _, m := range moves {
		for _, v := range m.Volumes {
			switch m.Status {
			case store.NodeMoveStatusRunning:
				u.busy[v] = true
			case store.NodeMoveStatusSucceeded:
				u.moved[volumeTarget{node: rt.volumeNode(m.FromNodeID), name: v}] = movedCopy{kind: m.Kind, resource: m.Resource}
			}
		}
	}
	return u, rt.addUnfinishedRestores(ctx, u.busy)
}

func (rt *Router) appVolumeNodes(svc store.DesiredService) []string {
	if svc.Workload == spec.WorkloadPerNode {
		return []string{anyNode}
	}
	return rt.appPlacedNodes(svc)
}

// appPlacedNodes is the home node plus every recorded replica node.
func (rt *Router) appPlacedNodes(svc store.DesiredService) []string {
	nodes := []string{rt.volumeNode(svc.NodeID)}
	for _, n := range svc.ReplicaNodes {
		if n = rt.volumeNode(n); !slices.Contains(nodes, n) {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

// movedAway lists the copies this incarnation's own finished moves left behind. A move older than
// the resource belonged to an earlier one of the same name, so it proves nothing.
func (rt *Router) movedAway(ctx context.Context, kind, name, createdAt string) ([]volumeTarget, error) {
	created, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, nil
	}
	moves, err := rt.finishedAndRunningMoves(ctx)
	if err != nil {
		return nil, err
	}
	var out []volumeTarget
	for _, m := range moves {
		started, err := time.Parse(time.RFC3339Nano, m.StartedAt)
		if err != nil || started.Before(created) || m.Kind != kind || m.Resource != name || m.Status != store.NodeMoveStatusSucceeded {
			continue
		}
		for _, v := range m.Volumes {
			if t := (volumeTarget{node: rt.volumeNode(m.FromNodeID), name: v}); !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	return out, nil
}

// appCreatedAt is when the app row named after the service was created, empty when unknown.
func (rt *Router) appCreatedAt(ctx context.Context, svc store.DesiredService) string {
	g, ok := rt.appGroups.(interface {
		GetApp(ctx context.Context, id string) (store.App, error)
	})
	if !ok || svc.AppID == "" {
		return ""
	}
	a, err := g.GetApp(ctx, svc.AppID)
	if err != nil || a.Name != svc.Name {
		return ""
	}
	return a.CreatedAt
}

// appDataTargets is every (server, volume) pair a data delete of svc may remove.
func (rt *Router) appDataTargets(ctx context.Context, svc store.DesiredService) ([]volumeTarget, error) {
	use, err := rt.volumeUse(ctx, store.NodeMoveKindApp, svc.Name)
	if err != nil {
		return nil, err
	}
	var out []volumeTarget
	for _, v := range svc.Volumes {
		if v.Name == deploy.NextImageCacheVolume(svc.Name) {
			continue // removed by deleteApp, it is a cache
		}
		for _, n := range rt.appPlacedNodes(svc) {
			out = append(out, volumeTarget{node: n, name: v.Name})
		}
	}
	moved, err := rt.movedAway(ctx, store.NodeMoveKindApp, svc.Name, rt.appCreatedAt(ctx, svc))
	if err != nil {
		return nil, err
	}
	for _, t := range moved {
		if !slices.Contains(out, t) && slices.ContainsFunc(svc.Volumes, func(v store.ServiceVolume) bool { return v.Name == t.name }) {
			out = append(out, t)
		}
	}
	for i := range out {
		out[i].shared = use.heldOn(out[i].name, out[i].node)
	}
	return out, nil
}

// databaseMovedCopies is the pre-move copies a data delete of the database also removes.
func (rt *Router) databaseMovedCopies(ctx context.Context, d store.DesiredDatabase) ([]volumeTarget, error) {
	moved, err := rt.movedAway(ctx, store.NodeMoveKindDatabase, d.Name, d.CreatedAt)
	if err != nil || len(moved) == 0 {
		return nil, err
	}
	use, err := rt.volumeUse(ctx, store.NodeMoveKindDatabase, d.Name)
	if err != nil {
		return nil, err
	}
	current := rt.volumeNode(d.NodeID)
	names := databaseVolumeNames(d.Name)
	return slices.DeleteFunc(moved, func(t volumeTarget) bool {
		return t.node == current || !slices.Contains(names, t.name) || use.heldOn(t.name, t.node)
	}), nil
}

// upgradeSnapshot is a pre-upgrade copy; majorID names the major upgrade row that records it, if any.
type upgradeSnapshot struct {
	volumeTarget
	majorID string
}

// databaseUpgradeSnapshots is the pre-upgrade copies a data delete of the database also removes. Only the
// upgrade records of this incarnation count: a name match alone could hit another database's volume.
func (rt *Router) databaseUpgradeSnapshots(ctx context.Context, d store.DesiredDatabase) ([]upgradeSnapshot, error) {
	created, err := time.Parse(time.RFC3339Nano, d.CreatedAt)
	if err != nil {
		return nil, nil
	}
	majors, err := rt.majorUpgrades.ListMajorUpgrades(ctx, d.Name)
	if err != nil {
		return nil, fmt.Errorf("list major upgrades: %w", err)
	}
	runs, err := rt.majorUpgrades.ListDBUpgradeRuns(ctx, d.Name, 0)
	if err != nil {
		return nil, fmt.Errorf("list upgrade runs: %w", err)
	}
	use, err := rt.volumeUse(ctx, store.NodeMoveKindDatabase, d.Name)
	if err != nil {
		return nil, err
	}
	var out []upgradeSnapshot
	add := func(volume, node, startedAt, majorID string) {
		started, err := time.Parse(time.RFC3339Nano, startedAt)
		if err != nil || started.Before(created) || !strings.HasPrefix(volume, databaseVolumePrefix+d.Name+"-data-pre") {
			return
		}
		out = append(out, upgradeSnapshot{volumeTarget{node: node, name: volume, shared: use.heldOn(volume, node)}, majorID})
	}
	for _, u := range majors {
		// Major upgrades only run on the control plane's own Docker, so that is where the copy is.
		add(u.SnapshotVolume, "", u.StartedAt, u.ID)
	}
	for _, r := range runs {
		add(r.SnapshotVolume, rt.volumeNode(d.NodeID), r.CreatedAt, "")
	}
	return out, nil
}

// removeUpgradeSnapshots removes the copies and forgets each one that is gone, so a new database of the
// same name is never offered a rollback to it. It returns the ones still there.
func (rt *Router) removeUpgradeSnapshots(ctx context.Context, name string, snapshots []upgradeSnapshot) []unremovedVolume {
	var kept []unremovedVolume
	for _, s := range snapshots {
		if left := rt.removeDataVolumes(ctx, "database/"+name, []volumeTarget{s.volumeTarget}); len(left) > 0 {
			kept = append(kept, left...)
			continue
		}
		if s.majorID == "" {
			continue
		}
		if err := rt.majorUpgrades.ClearMajorUpgradeSnapshot(ctx, s.majorID); err != nil {
			rt.logger.Error("api: delete data: clear upgrade snapshot record failed", slog.String("name", name), slog.String("upgrade", s.majorID), slog.String("error", err.Error()))
		}
	}
	return kept
}

// listVolumesOn reads the project volumes of one server; an error means it could not be checked.
func (rt *Router) listVolumesOn(ctx context.Context, node string) ([]docker.NamedVolume, error) {
	if node == "" {
		if rt.orphanedVolumes == nil {
			return nil, errors.New("docker volume management is not configured")
		}
		return rt.orphanedVolumes.ListNamedVolumes(ctx)
	}
	if rt.execRuntime == nil {
		return nil, errors.New("remote servers are not configured")
	}
	runtime, err := rt.execRuntime(node)
	if err != nil {
		return nil, fmt.Errorf("reach server: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, leftoverVolumeTimeout())
	defer cancel()
	switch l := runtime.(type) {
	case interface {
		ListNodeVolumes(context.Context) ([]docker.NamedVolume, error)
	}:
		return l.ListNodeVolumes(ctx)
	case interface {
		ListNamedVolumes(context.Context) ([]docker.NamedVolume, error)
	}:
		return l.ListNamedVolumes(ctx)
	default:
		return nil, errors.New("this server's agent cannot list volumes")
	}
}

func (rt *Router) removeVolumeOn(ctx context.Context, t volumeTarget) error {
	var remover docker.VolumeRemover
	if t.node == "" {
		if rt.orphanedVolumes == nil {
			return errors.New("docker volume management is not configured")
		}
		remover = rt.orphanedVolumes
	} else {
		if rt.execRuntime == nil {
			return errors.New("remote servers are not configured")
		}
		runtime, err := rt.execRuntime(t.node)
		if err != nil {
			return fmt.Errorf("server could not be reached: %w", err)
		}
		r, ok := runtime.(docker.VolumeRemover)
		if !ok {
			return errors.New("this server's agent cannot remove volumes")
		}
		remover = r
	}
	if err := remover.RemoveVolume(ctx, t.name); err != nil && !strings.Contains(strings.ToLower(err.Error()), "no such volume") {
		return err
	}
	return nil
}

// removeDataVolumes removes the targets and returns the ones still there.
func (rt *Router) removeDataVolumes(ctx context.Context, owner string, targets []volumeTarget) []unremovedVolume {
	var kept []unremovedVolume
	for _, t := range targets {
		err := errors.New("still used by another app or database")
		if !t.shared {
			err = rt.removeVolumeOn(ctx, t)
		}
		if err != nil {
			rt.logger.Warn("api: delete data: volume not removed", slog.String("owner", owner), slog.String("volume", t.name), slog.String("node_id", t.node), slog.String("error", err.Error()))
			kept = append(kept, unremovedVolume{Name: t.name, NodeID: t.node, NodeName: rt.volumeNodeName(ctx, t.node), Reason: err.Error()})
			continue
		}
		rt.logger.Info("api: delete data: volume removed", slog.String("owner", owner), slog.String("volume", t.name), slog.String("node_id", t.node))
	}
	return kept
}

func (rt *Router) volumeNodeName(ctx context.Context, node string) string {
	if node == "" || rt.nodes == nil {
		return ""
	}
	all, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return node
	}
	for _, n := range all {
		if n.ID == node {
			return n.Name
		}
	}
	return node
}

func dataKeptBody(kept []unremovedVolume) map[string]any {
	names := make([]string, 0, len(kept))
	for _, k := range kept {
		where := k.NodeName
		if where == "" {
			where = "the control plane server"
		}
		names = append(names, k.Name+" on "+where)
	}
	return map[string]any{
		"status":       statusDataKept,
		"message":      "deleted, but this data was not removed: " + strings.Join(names, ", "),
		"volumes_kept": kept,
	}
}

// leftoverVolumes lists unused volumes on every server, including copies a move left behind.
// A server that cannot be checked is listed as unreachable, never silently left out.
func (rt *Router) leftoverVolumes(ctx context.Context) ([]orphanedVolumeResource, error) {
	local, err := rt.computeOrphanedVolumes(ctx)
	if err != nil {
		return nil, err
	}
	use, err := rt.volumeUse(ctx, "", "")
	if err != nil {
		return nil, err
	}
	var out []orphanedVolumeResource
	add := func(node, nodeName string, v docker.NamedVolume) {
		res := toOrphanedVolumeResource(v)
		res.NodeID, res.NodeName = node, nodeName
		if c, ok := use.moved[volumeTarget{node: node, name: v.Name}]; ok {
			res.MovedFrom = c.kind + "/" + c.resource
		}
		out = append(out, res)
	}
	seen := map[string]bool{}
	for _, v := range local {
		add("", "", v)
		out[len(out)-1].Engine, out[len(out)-1].Version = rt.orphanVolumeEngineMajor(ctx, v.Name)
		seen[v.Name] = true
	}
	all, err := rt.orphanedVolumes.ListNamedVolumes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list named volumes: %w", err)
	}
	for _, v := range all {
		if _, ok := use.moved[volumeTarget{node: "", name: v.Name}]; ok && !seen[v.Name] && !v.Mounted && use.leftover("", v.Name) {
			add("", "", v)
		}
	}
	if rt.nodes == nil {
		return out, nil
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })
	for _, n := range nodes {
		if rt.volumeNode(n.ID) == "" {
			continue
		}
		vols, err := rt.listVolumesOn(ctx, n.ID)
		if err != nil {
			rt.logger.Warn("api: list leftover volumes: server not checked", slog.String("node_id", n.ID), slog.String("error", err.Error()))
			out = append(out, orphanedVolumeResource{NodeID: n.ID, NodeName: n.Name, Unreachable: true})
			continue
		}
		for _, v := range vols {
			if !v.Mounted && use.leftover(n.ID, v.Name) {
				add(n.ID, n.Name, v)
				// The agent lists every volume on the host, so only move history proves it is ours.
				_, moved := use.moved[volumeTarget{node: n.ID, name: v.Name}]
				out[len(out)-1].Unverified = !moved
			}
		}
	}
	return out, nil
}

// removableOn is what cleanup may delete on node right now, and the leftovers it cannot prove are ours.
func (rt *Router) removableOn(ctx context.Context, node string) (out map[string]docker.NamedVolume, unverified map[string]bool, err error) {
	out, unverified = map[string]docker.NamedVolume{}, map[string]bool{}
	if node == "" {
		orphans, err := rt.computeOrphanedVolumes(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, v := range orphans {
			out[v.Name] = v
		}
	}
	use, err := rt.volumeUse(ctx, "", "")
	if err != nil {
		return nil, nil, err
	}
	vols, err := rt.listVolumesOn(ctx, node)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errServerUnreachable, err)
	}
	for _, v := range vols {
		if v.Mounted || !use.leftover(node, v.Name) {
			continue
		}
		if _, moved := use.moved[volumeTarget{node: node, name: v.Name}]; moved {
			out[v.Name] = v
		} else if node != "" {
			unverified[v.Name] = true
		}
	}
	return out, unverified, nil
}

var errServerUnreachable = errors.New("the server could not be checked")
