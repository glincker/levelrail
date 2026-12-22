package api

import (
	"context"
	"errors"
	"fmt"
	goruntime "runtime"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

var _ nodemove.LogicalExecutor = (*moveExecutor)(nil)

// nodeArch returns a node's CPU architecture, empty when its agent never reported one.
func (e *moveExecutor) nodeArch(ctx context.Context, id string) (string, error) {
	// ref: 0824714c0490
	if id == "" || id == e.rt.localNodeID {
		return goruntime.GOARCH, nil
	}
	n, err := e.rt.nodes.GetNode(ctx, id)
	if errors.Is(err, store.ErrNodeNotFound) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return n.AgentArch, nil
}

// dataMethod copies volumes unless a database crosses CPU architectures, where its
// data files are not portable and only a logical dump is safe.
func (e *moveExecutor) dataMethod(ctx context.Context, kind, name, from, to string) (string, error) {
	if kind != store.NodeMoveKindDatabase || e.rt.nodes == nil {
		return nodemove.MethodVolumeCopy, nil
	}
	src, err := e.nodeArch(ctx, from)
	if err != nil {
		return "", err
	}
	dst, err := e.nodeArch(ctx, to)
	if err != nil {
		return "", err
	}
	if src == "" || dst == "" || src == dst {
		return nodemove.MethodVolumeCopy, nil
	}
	db, err := e.rt.databases.GetDesiredDatabase(ctx, name)
	if err != nil {
		return "", err
	}
	if db.Engine == store.EngineMemcached {
		return nodemove.MethodVolumeCopy, nil
	}
	refuse := func(why string) (string, error) {
		return "", nodemove.Permanent(fmt.Errorf("database %q cannot be moved from %s to %s: %s", name, src, dst, why))
	}
	switch {
	case !backup.LogicalMoveSupported(db.Engine):
		return refuse(db.Engine + " data files are not portable between CPU architectures and it has no verified dump path here: back it up, create a new database on the target node and restore into it")
	case db.PITREnabled:
		return refuse("point in time recovery archives do not carry across: turn it off, move, then turn it on again")
	case db.Suspended:
		return refuse("it is stopped and a dump needs it running: start it first")
	case db.PubliclyAccessible:
		return refuse("outside clients could write during the dump: turn off public access, move, then turn it on again")
	}
	return nodemove.MethodLogical, nil
}

// checkDataMethod refuses in preflight anything the dump would silently leave behind.
func (e *moveExecutor) checkDataMethod(ctx context.Context, m store.NodeMove) error {
	method, err := e.dataMethod(ctx, m.Kind, m.Resource, m.FromNodeID, m.ToNodeID)
	if err != nil || method != nodemove.MethodLogical {
		return err
	}
	db, runtime, err := e.moveDatabase(ctx, m.Resource, m.FromNodeID)
	if err != nil {
		return err
	}
	found, err := backup.LogicalMoveBlockers(ctx, runtime, db.Engine, database.ContainerName(m.Resource))
	if err != nil {
		return err
	}
	if len(found) > 0 {
		return nodemove.Permanent(fmt.Errorf("database %q has objects a logical move would lose (%s): remove them, or back up and restore by hand", m.Resource, strings.Join(found, ", ")))
	}
	return nil
}

func (e *moveExecutor) moveDatabase(ctx context.Context, name, nodeID string) (*store.DesiredDatabase, docker.Runtime, error) {
	db, err := e.rt.databases.GetDesiredDatabase(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	runtime, err := e.rt.execRuntime(nodeID)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve node runtime: %w", err)
	}
	return db, runtime, nil
}

// Method implements nodemove.LogicalExecutor.
func (e *moveExecutor) Method(ctx context.Context, m store.NodeMove) (string, error) {
	return e.dataMethod(ctx, m.Kind, m.Resource, m.FromNodeID, m.ToNodeID)
}

// Clients lists the running apps attached to the database.
func (e *moveExecutor) Clients(ctx context.Context, m store.NodeMove) ([]string, error) {
	dependents, err := e.dependents(ctx, m.Resource)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, svc := range dependents {
		if !svc.Suspended {
			out = append(out, svc.Name)
		}
	}
	return out, nil
}

// PauseClients stops the apps so no write lands after the dump.
func (e *moveExecutor) PauseClients(ctx context.Context, apps []string) error {
	for _, name := range apps {
		svc, err := e.rt.apps.GetDesiredService(ctx, name)
		if err != nil {
			return err
		}
		if err := e.Stop(ctx, store.NodeMoveKindApp, name, svc.NodeID); err != nil {
			return fmt.Errorf("pause app %q: %w", name, err)
		}
	}
	return nil
}

// ResumeClients starts every paused app, trying all of them before reporting.
func (e *moveExecutor) ResumeClients(ctx context.Context, apps []string) error {
	var errs []error
	for _, name := range apps {
		if err := e.Resume(ctx, store.NodeMoveKindApp, name); err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			errs = append(errs, fmt.Errorf("app %q: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// DumpSource implements nodemove.LogicalExecutor.
func (e *moveExecutor) DumpSource(ctx context.Context, m store.NodeMove) error {
	dump := backup.LogicalDump{ID: m.ID}
	if dump.Complete() {
		return nil
	}
	db, runtime, err := e.moveDatabase(ctx, m.Resource, m.FromNodeID)
	if err != nil {
		return err
	}
	return dump.Write(ctx, runtime, db.Engine, database.ContainerName(m.Resource))
}

// PrepareTarget empties a data volume left on the target by an earlier move,
// after copying it aside under a name carrying this move's id.
func (e *moveExecutor) PrepareTarget(ctx context.Context, m store.NodeMove) error {
	runtime, err := e.rt.execRuntime(m.ToNodeID)
	if err != nil {
		return fmt.Errorf("resolve target runtime: %w", err)
	}
	volume := database.DataVolumeName(m.Resource)
	if checker, ok := runtime.(interface {
		VolumeExists(ctx context.Context, name string) (bool, error)
	}); ok {
		if exists, err := checker.VolumeExists(ctx, volume); err != nil {
			return err
		} else if !exists {
			return nil
		}
	}
	if err := backup.CopyVolume(ctx, runtime, volume, volume+"-premove-"+m.ID); err != nil {
		return err
	}
	return backup.WipeVolume(ctx, runtime, volume)
}

// RestoreTarget implements nodemove.LogicalExecutor.
func (e *moveExecutor) RestoreTarget(ctx context.Context, m store.NodeMove) error {
	db, runtime, err := e.moveDatabase(ctx, m.Resource, m.ToNodeID)
	if err != nil {
		return err
	}
	restorer := &backup.ContainerRestorer{Runtime: runtime, Fences: e.rt.databases}
	err = backup.LogicalDump{ID: m.ID}.Restore(ctx, restorer, db.Engine, database.ContainerName(m.Resource))
	if errors.Is(err, backup.ErrRestoredServerDown) {
		return nodemove.Permanent(err)
	}
	return err
}

// DiscardDump implements nodemove.LogicalExecutor.
func (e *moveExecutor) DiscardDump(m store.NodeMove) { backup.LogicalDump{ID: m.ID}.Remove() }
