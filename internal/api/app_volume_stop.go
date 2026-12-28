package api

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// volumeRestoreContext is a detached context carrying the restore settings in force now.
func (rt *Router) volumeRestoreContext(ctx context.Context) context.Context {
	// ref: 0dfaecdf8ac3
	out := context.Background()
	if rt.runtimeSettings.Bool(ctx, runtimesettings.KeyVolumesRestoreSkipSafetyCopy) {
		out = backup.WithoutSafetyCopy(out)
	}
	return out
}

// stopAppForRestore stops a running app and returns the call that starts it again; a stopped app stays stopped.
func (rt *Router) stopAppForRestore(ctx context.Context, name string) (func(context.Context) error, error) {
	keepStopped := func(context.Context) error { return nil }
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return nil, err
	}
	if svc.Suspended {
		if rt.execRuntime == nil {
			return keepStopped, nil
		}
		// An earlier restore that a restart cut off may still be writing.
		return keepStopped, rt.endVolumeWriters(ctx, *svc, svc.NodeID)
	}
	if rt.execRuntime == nil {
		return nil, errors.New("this control plane cannot stop apps (no node runtime resolver), stop the app first")
	}
	// Before the stop, so an app with a server out of reach is not stopped for nothing.
	if _, err := rt.appRuntimes(*svc); err != nil {
		return nil, err
	}
	if err := rt.endSleepOnHandStop(ctx, name); err != nil {
		return nil, err
	}
	if err := rt.apps.UpdateServiceSuspended(ctx, name, true); err != nil {
		return nil, err
	}
	resume := func(ctx context.Context) error { return rt.resumeStoppedApp(ctx, name) }
	if err := rt.teardownEverywhere(ctx, name); err != nil {
		return nil, errors.Join(err, resume(context.WithoutCancel(ctx)))
	}
	return resume, nil
}

// appRuntimes returns the runtime of every server that may run a container of svc.
func (rt *Router) appRuntimes(svc store.DesiredService) ([]docker.Runtime, error) {
	var out []docker.Runtime
	seen := map[string]bool{}
	for _, node := range append([]string{svc.NodeID}, svc.ReplicaNodes...) {
		id := rt.placementID(node)
		if seen[id] {
			continue
		}
		seen[id] = true
		runtime, err := rt.execRuntime(node)
		if err != nil {
			return nil, fmt.Errorf("reach a server of app %s: %w", svc.Name, err)
		}
		out = append(out, runtime)
	}
	return out, nil
}

// formerRuntimes returns the runtimes of the online servers svc is not placed on: a move or a rollout may still
// drain an older container there. One that is offline cannot be asked and does not block the stop.
func (rt *Router) formerRuntimes(ctx context.Context, svc store.DesiredService) ([]docker.Runtime, error) {
	if rt.nodes == nil {
		return nil, nil
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list servers: %w", err)
	}
	placed := map[string]bool{rt.placementID(svc.NodeID): true}
	for _, node := range svc.ReplicaNodes {
		placed[rt.placementID(node)] = true
	}
	var out []docker.Runtime
	for _, n := range nodes {
		if placed[n.ID] || n.Status != store.NodeStatusOnline {
			continue
		}
		runtime, err := rt.execRuntime(n.ID)
		if err != nil {
			return nil, fmt.Errorf("reach server %s: %w", n.ID, err)
		}
		out = append(out, runtime)
	}
	return out, nil
}

// teardownEverywhere removes the containers of a suspended app from all its servers. An error means one may
// still run.
func (rt *Router) teardownEverywhere(ctx context.Context, name string) error {
	// Read after the stop, so a placement change just before it counts.
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return err
	}
	runtimes, err := rt.appRuntimes(*svc)
	if err != nil {
		return err
	}
	former, err := rt.formerRuntimes(ctx, *svc)
	if err != nil {
		return err
	}
	for _, runtime := range append(runtimes, former...) {
		if err := application.New(name, rt.apps, runtime, rt.teardownOpts...).Teardown(rt.fenced(ctx, name)); err != nil {
			return err
		}
	}
	return nil
}

func (rt *Router) resumeStoppedApp(ctx context.Context, name string) error {
	if err := backup.CheckNoImport(name); err != nil {
		return err
	}
	// Only the work that holds the app calls this, so its own row must not refuse the start.
	if err := rt.apps.UpdateServiceSuspended(store.WithVolumeWorkStart(ctx), name, false); err != nil {
		return err
	}
	rt.nudgeReconciler()
	return nil
}

// endVolumeWriters ends the containers a cut off restore or move left writing into the volumes of svc on nodes.
func (rt *Router) endVolumeWriters(ctx context.Context, svc store.DesiredService, nodes ...string) error {
	volumes := make([]string, 0, len(svc.Volumes))
	for _, v := range svc.Volumes {
		volumes = append(volumes, v.Name)
	}
	if len(volumes) == 0 {
		return nil
	}
	for _, node := range nodes {
		runtime, err := rt.execRuntime(node)
		if err == nil {
			err = backup.EndVolumeWriters(ctx, runtime, volumes)
		}
		if err != nil {
			return fmt.Errorf("a restore or move from before the restart may still write into the volumes and could not be ended: %w", err)
		}
	}
	return nil
}
