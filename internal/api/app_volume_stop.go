package api

import (
	"context"
	"errors"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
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
		return keepStopped, nil
	}
	if rt.execRuntime == nil {
		return nil, errors.New("this control plane cannot stop apps (no node runtime resolver), stop the app first")
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		return nil, err
	}
	if err := rt.endSleepOnHandStop(ctx, name); err != nil {
		return nil, err
	}
	if err := rt.apps.UpdateServiceSuspended(ctx, name, true); err != nil {
		return nil, err
	}
	resume := func(ctx context.Context) error { return rt.resumeStoppedApp(ctx, name) }
	if err := application.New(name, rt.apps, runtime, rt.teardownOpts...).Teardown(rt.fenced(ctx, name)); err != nil {
		return nil, errors.Join(err, resume(context.WithoutCancel(ctx)))
	}
	return resume, nil
}

func (rt *Router) resumeStoppedApp(ctx context.Context, name string) error {
	if err := backup.CheckNoImport(name); err != nil {
		return err
	}
	if err := rt.apps.UpdateServiceSuspended(ctx, name, false); err != nil {
		return err
	}
	rt.nudgeReconciler()
	return nil
}
