package api

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/platformreceipt"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sincehealthy"
	"github.com/glincker/levelrail/internal/store"
)

// DigestReceipt is the platform receipt over every app and database. It does no
// access filtering, so it is only for the weekly digest sent to the admin.
func (rt *Router) DigestReceipt(ctx context.Context, from, to time.Time) (platformreceipt.Receipt, error) {
	// ref: bebc82559a6b
	in := platformreceipt.Input{From: from.UTC(), To: to.UTC()}
	all := func(string) bool { return true }
	if rt.apps != nil {
		if err := rt.loadReceiptApps(ctx, all, &in); err != nil {
			return platformreceipt.Receipt{}, fmt.Errorf("apps: %w", err)
		}
	}
	if rt.databases != nil {
		if err := rt.loadReceiptDatabases(ctx, all, &in); err != nil {
			return platformreceipt.Receipt{}, fmt.Errorf("databases: %w", err)
		}
	}
	if err := rt.loadReceiptDrills(ctx, func(store.BackupDrill) (bool, error) { return true, nil }, &in); err != nil {
		return platformreceipt.Receipt{}, fmt.Errorf("drills: %w", err)
	}
	return platformreceipt.Compute(in), nil
}

// DigestSinceHealthy is what changed on one app since it last worked, from its
// own deploys, events, env changes and restarts. Names only, no access filtering.
func (rt *Router) DigestSinceHealthy(ctx context.Context, name string) (sincehealthy.Result, error) {
	in := sincehealthy.Input{App: name, Now: time.Now().UTC()}
	if rt.deployAttempts != nil {
		rows, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
		if err != nil {
			return sincehealthy.Result{}, fmt.Errorf("list deploys of %q: %w", name, err)
		}
		in.Deploys = sinceHealthySource(rt, sincehealthy.SourceDeploys, rows, 0, nil)
	}
	if events := rt.appEvents(); events != nil {
		rows, err := events.ListAppEvents(ctx, name, nil, time.Time{}, nil, sinceHealthyRows)
		in.Events = sinceHealthySource(rt, sincehealthy.SourceEvents, rows, sinceHealthyRows, err)
	}
	if rt.envProtect.changes != nil {
		rows, err := rt.envProtect.changes.ListEnvChanges(ctx, name, sinceHealthyRows, 0)
		in.Env = sinceHealthySource(rt, sincehealthy.SourceEnv, rows, sinceHealthyRows, err)
	}
	if lister, ok := rt.apps.(restartEventLister); ok {
		keep := rt.RuntimeSettings().Int(ctx, runtimesettings.KeyRestartHistoryKeep)
		rows, err := lister.ListRestartEvents(ctx, name, keep)
		in.Restarts = sinceHealthySource(rt, sincehealthy.SourceRestarts, rows, keep, err)
	}
	return sincehealthy.Build(in), nil
}
