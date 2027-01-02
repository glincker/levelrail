package api

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/instantundo"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// SetInstantUndoStatus lets the app read say whether instant undo is ready.
// Call it before serving; the deploy.instant_undo setting overrides cfg.Enabled.
func (rt *Router) SetInstantUndoStatus(tracker *application.DrainTracker, cfg instantundo.Config) {
	// ref: a5b0f5118856
	rt.undoTracker, rt.undoConfig = tracker, cfg
}

// instantUndoFor is nil when not wired, and for apps that never keep a release.
func (rt *Router) instantUndoFor(ctx context.Context, svc store.DesiredService) *application.InstantUndoStatus {
	if rt.undoTracker == nil || rt.runtimeSettings == nil {
		return nil
	}
	cfg := rt.undoConfig
	cfg.Enabled = rt.runtimeSettings.Bool(ctx, runtimesettings.KeyDeployInstantUndo)
	st := rt.undoTracker.InstantUndoStatus(&svc, cfg, rt.runtimeSettings.Bool(ctx, runtimesettings.KeyDeployStopFirstDefault), time.Now())
	return &st
}
