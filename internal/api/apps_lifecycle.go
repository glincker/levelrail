package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/store"
)

// handleRestartApp restarts an app's containers without changing its image.
//
// handleRestartApp handles POST /api/v1/apps/{name}/restart: force a
// running container to be recreated with no image change. No request
// body. See store.DB.RestartService's own doc comment for the mechanism
// (a fresh restart_nonce, folded into the reconciler's container-name
// hash, makes this indistinguishable from an image change to the
// existing, already-tested blue-green/recreate cutover logic).
func (rt *Router) handleRestartApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseK8sTargetLocalAction(w, r, name, "restart") {
		return
	}
	if rt.refuseStaticSiteAction(w, r, name, "restart") {
		return
	}
	if rt.refuseIfProtected(w, r, name) {
		return
	}

	// A stopped app has no container to recreate, so the nonce bump would
	// be accepted and then do nothing.
	if svc, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: restart app failed", err, slog.String("name", name))
		return
	} else if svc.Suspended {
		writeError(w, http.StatusConflict, "app is stopped, so there is nothing to restart; start it first (apps start, or Start in the dashboard)")
		return
	} else if rt.refuseOfflineNode(r.Context(), w, *svc, queueWhileOffline(r)) {
		return
	} else if writeDisruption(w, rt.checkDisruption(r, *svc, disruptionRestart)) {
		return
	}

	rt.resumeCrashBreaker(name)
	if err := rt.restartService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: restart app failed", err, slog.String("name", name))
		return
	}

	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventRestart, Title: "Restarted"})
	rt.reloadAndWriteApp(w, r, name, "restart app")
}

// refuseStaticSiteAction answers 409 for container-only actions on a static
// site: it has no container, only a published tree that a redeploy replaces.
func (rt *Router) refuseStaticSiteAction(w http.ResponseWriter, r *http.Request, name, action string) bool {
	if !rt.isStaticSiteApp(r.Context(), name) {
		return false
	}
	writeError(w, http.StatusConflict, "a static site has no container to "+action+"; redeploy it instead (Redeploy in Pages, or "+brand.DefaultClientCommand()+" pages deploy)")
	return true
}

// restartService is the one restart path, shared by the manual and the
// scheduled restart, so both roll out through the same cutover.
func (rt *Router) restartService(ctx context.Context, name string) error {
	if err := rt.apps.RestartService(ctx, name); err != nil {
		return err
	}
	// Own attempt row, like a rollback: the rollout outcome lands on it
	// instead of the deploy being restarted.
	if svc, err := rt.apps.GetDesiredService(ctx, name); err == nil {
		if rt.offlineNodeFor(ctx, *svc) != nil {
			rt.recordPendingAttempt(ctx, *svc, svc.Image, store.DeployAttemptSourceRestart)
		} else {
			rt.recordInstantDeployAttempt(ctx, *svc, svc.Image, store.DeployAttemptSourceRestart)
		}
	}
	return nil
}

// handleStopApp handles POST /api/v1/apps/{name}/stop: sets Suspended,
// distinct from handleDeleteApp, which removes desired state entirely.
// No request body. The reconciler (not this handler) is what actually
// stops containers, on its next pass; see
// store.DesiredService.Suspended's own doc comment.
func (rt *Router) handleStopApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseStaticSiteAction(w, r, name, "stop") {
		return
	}
	if rt.refuseIfProtected(w, r, name) {
		return
	}

	if svc, err := rt.apps.GetDesiredService(r.Context(), name); err == nil {
		if rt.refuseOfflineNode(r.Context(), w, *svc, queueWhileOffline(r)) || writeDisruption(w, rt.checkDisruption(r, *svc, disruptionStop)) {
			return
		}
	}
	if err := rt.apps.UpdateServiceSuspended(r.Context(), name, true); errors.Is(err, store.ErrServiceNotFound) {
		rt.writeAppNotFound(r.Context(), w, name)
		return
	} else if err != nil {
		rt.internalError(w, "api: stop app failed", err, slog.String("name", name))
		return
	}
	if err := rt.endSleepOnHandStop(r.Context(), name); err != nil {
		rt.internalError(w, "api: stop app: clear sleep", err, slog.String("name", name))
		return
	}
	// A stop on a reachable node needs no row; a queued one does, so history matches intent.
	if svc, err := rt.apps.GetDesiredService(r.Context(), name); err == nil && rt.offlineNodeFor(r.Context(), *svc) != nil {
		rt.recordPendingAttempt(r.Context(), *svc, svc.Image, store.DeployAttemptSourceStop)
	}

	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventSuspend, Title: "Stopped"})
	rt.reloadAndWriteApp(w, r, name, "stop app")
}

// handleStartApp starts a stopped app.
//
// handleStartApp handles POST /api/v1/apps/{name}/start: clears
// Suspended, letting the reconciler bring containers back on its next
// pass. No request body.
func (rt *Router) handleStartApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseK8sTargetLocalAction(w, r, name, "start") {
		return
	}

	if rt.volumeTransfers.importing(name) {
		writeError(w, http.StatusConflict, "a volume import is running for this app: start it when the import finishes")
		return
	}
	wasStopped := false
	if svc, err := rt.apps.GetDesiredService(r.Context(), name); err == nil {
		if rt.refuseOfflineNode(r.Context(), w, *svc, queueWhileOffline(r)) {
			return
		}
		wasStopped = svc.Suspended
	}
	if err := rt.apps.UpdateServiceSuspended(r.Context(), name, false); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: start app failed", err, slog.String("name", name))
		return
	}

	// Own attempt, so a waiter follows this start and not the last serving deploy.
	if svc, err := rt.apps.GetDesiredService(r.Context(), name); wasStopped && err == nil {
		if rt.offlineNodeFor(r.Context(), *svc) != nil {
			rt.recordPendingAttempt(r.Context(), *svc, svc.Image, store.DeployAttemptSourceStart)
		} else {
			rt.recordInstantDeployAttempt(r.Context(), *svc, svc.Image, store.DeployAttemptSourceStart)
		}
	}

	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventResume, Title: "Started"})
	rt.reloadAndWriteApp(w, r, name, "start app")
}

// endSleepOnHandStop turns a sleeping app into a stopped one, so no later wake starts it again.
func (rt *Router) endSleepOnHandStop(ctx context.Context, name string) error {
	if rt.appSleep == nil {
		return nil
	}
	a, err := rt.appSleep.GetAppSleep(ctx, name)
	if err != nil || !a.Sleeping {
		return err
	}
	return rt.appSleep.SetAppSleeping(ctx, name, false, time.Now())
}

// wakeHold names why name must stay down: an expiry stopped it or a move owns it. Empty code allows.
func (rt *Router) wakeHold(ctx context.Context, name string) (code, detail string, err error) {
	if st, ok := rt.apps.(appExpiryStore); ok {
		e, err := st.GetAppExpiry(ctx, name)
		if err != nil {
			return "", "", err
		}
		if e != nil && e.StoppedAt != "" && e.KeptReason == "" {
			return "expired", "the app expired; clear or extend its expiry, then start it", nil
		}
	}
	const moving = "a move of this app is in progress"
	if rt.appVolumeMoves != nil {
		moves, err := rt.appVolumeMoves.ListAppVolumeMoves(ctx, name)
		if err != nil {
			return "", "", err
		}
		// Newest first; an older row left running by a crash is superseded.
		if len(moves) > 0 && moves[0].Status == store.BackupStatusRunning {
			return "move_in_progress", moving, nil
		}
	}
	if rt.multiNode != nil {
		moves, err := rt.multiNode.store.ListNodeMoves(ctx, store.NodeMoveFilter{Kind: store.NodeMoveKindApp, Resource: name, Status: store.NodeMoveStatusRunning, Limit: 1})
		if err != nil {
			return "", "", err
		}
		if len(moves) > 0 {
			return "move_in_progress", moving, nil
		}
	}
	return "", "", nil
}
