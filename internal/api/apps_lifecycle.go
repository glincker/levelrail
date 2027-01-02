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
	if rt.refuseRestart(w, r, name) {
		return
	}
	if err := rt.restartByRequest(r, name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: restart app failed", err, slog.String("name", name))
		return
	}
	rt.reloadAndWriteApp(w, r, name, "restart app")
}

// refuseRestart answers for an app that must not be restarted now and reports whether it did.
// A write that restarts the app calls it before storing anything.
func (rt *Router) refuseRestart(w http.ResponseWriter, r *http.Request, name string) bool {
	svc, ok := rt.loadRestartable(w, r, name)
	if !ok {
		return true
	}
	// A stopped app has no container to recreate, so the nonce bump would
	// be accepted and then do nothing.
	if svc.Suspended {
		writeError(w, http.StatusConflict, "app is stopped, so there is nothing to restart; start it first (apps start, or Start in the dashboard)")
		return true
	}
	return rt.refuseRestartNow(w, r, *svc)
}

// loadRestartable loads name, or answers and returns false when it is unknown, locked or has no container here.
func (rt *Router) loadRestartable(w http.ResponseWriter, r *http.Request, name string) (*store.DesiredService, bool) {
	if rt.refuseK8sTargetLocalAction(w, r, name, "restart") || rt.refuseStaticSiteAction(w, r, name, "restart") || rt.refuseIfProtected(w, r, name) {
		return nil, false
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: restart app failed", err, slog.String("name", name))
		return nil, false
	}
	return svc, true
}

// refuseRestartNow answers when svc's node is offline, its disruption budget is used up, or the restart
// would release saved changes in a protected environment. A stopped app disrupts and releases nothing.
func (rt *Router) refuseRestartNow(w http.ResponseWriter, r *http.Request, svc store.DesiredService) bool {
	if rt.refuseOfflineNode(r.Context(), w, svc, queueWhileOffline(r)) {
		return true
	}
	if svc.Suspended {
		return false
	}
	reason, err := rt.protectedRestartReason(r.Context(), svc)
	if err != nil {
		rt.logger.Error("api: check protected environment failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		writeError(w, http.StatusServiceUnavailable, "could not check whether this app needs deploy approval, retry later")
		return true
	}
	if reason != "" {
		writeError(w, http.StatusConflict, reason)
		return true
	}
	return writeDisruption(w, rt.checkDisruption(r, svc, disruptionRestart))
}

// restartByRequest restarts name for a caller that passed refuseRestart, with its attempt row and timeline event.
func (rt *Router) restartByRequest(r *http.Request, name string) error {
	rt.resumeCrashBreaker(name)
	if err := rt.restartService(r.Context(), name); err != nil {
		return err
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventRestart, Title: "Restarted"})
	return nil
}

// restartAfterWrite restarts name for a change that is already stored. On failure it answers 500,
// saying the change was kept, and returns false.
func (rt *Router) restartAfterWrite(w http.ResponseWriter, r *http.Request, name, stored string) bool {
	return rt.answerStoredRestart(w, name, stored, rt.restartByRequest(r, name))
}

// answerStoredRestart nudges the reconciler after a stored change and answers 500 when its restart failed with err.
func (rt *Router) answerStoredRestart(w http.ResponseWriter, name, stored string, err error) bool {
	rt.nudgeReconciler()
	if err == nil {
		return true
	}
	rt.logger.Error("api: restart after a stored change failed", slog.String("name", name), slog.String("error", err.Error()))
	rt.partialFailure(w, stored+", but the app could not be restarted; restart it to apply the change")
	return false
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
	if err := rt.restartRequested(ctx, name, false); err != nil {
		return err
	}
	rt.recordRestartAttempt(ctx, name)
	return nil
}

// recordRestartAttempt gives a restart its own attempt row, like a rollback:
// the rollout outcome lands on it instead of the deploy being restarted.
func (rt *Router) recordRestartAttempt(ctx context.Context, name string) {
	if svc, err := rt.apps.GetDesiredService(ctx, name); err == nil {
		if rt.offlineOrUnknown(ctx, *svc) {
			rt.recordPendingAttempt(ctx, *svc, svc.Image, store.DeployAttemptSourceRestart)
		} else {
			rt.recordInstantDeployAttempt(ctx, *svc, svc.Image, store.DeployAttemptSourceRestart)
		}
	}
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
	if svc, err := rt.apps.GetDesiredService(r.Context(), name); err == nil && rt.offlineOrUnknown(r.Context(), *svc) {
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
	// A save takes the same lock, so none can slip in between the check and the write.
	defer lockAppName(name)()
	wasStopped, releases := false, false
	if svc, err := rt.apps.GetDesiredService(r.Context(), name); err == nil {
		if rt.refuseOfflineNode(r.Context(), w, *svc, queueWhileOffline(r)) {
			return
		}
		wasStopped = svc.Suspended
		refusal, rel, gerr := rt.startGate(r, *svc)
		switch {
		case gerr != nil:
			rt.logger.Error("api: check protected environment failed", slog.String("name", name), slog.String("error", gerr.Error()))
			writeError(w, http.StatusServiceUnavailable, "could not check whether this app needs deploy approval, retry later")
			return
		case !wasStopped && (rel || refusal != ""):
			// Nothing to start, and the write would clear the env latch that keeps the changes pending.
			rt.reloadAndWriteApp(w, r, name, "start app")
			return
		case refusal != "":
			writeError(w, http.StatusConflict, refusal)
			return
		}
		releases = rel
		// A start that releases saved changes is a deploy; a plain start may be the fix.
		if releases && rt.refuseNodeFull(r.Context(), w, svc.NodeID) {
			return
		}
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		rt.internalError(w, "api: start app: load app failed", err, slog.String("name", name))
		return
	}
	if releases {
		if err := rt.detachReleasedCopy(r.Context(), name); err != nil {
			rt.internalError(w, "api: start app: release saved changes failed", err, slog.String("name", name))
			return
		}
	}
	if err := rt.apps.UpdateServiceSuspended(r.Context(), name, false); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if errors.Is(err, store.ErrStartHeldByVolumeWork) {
		writeError(w, http.StatusConflict, msgVolumeWorkBegan)
		return
	} else if err != nil {
		rt.internalError(w, "api: start app failed", err, slog.String("name", name))
		return
	}

	// Own attempt, so a waiter follows this start and not the last serving deploy.
	if svc, err := rt.apps.GetDesiredService(r.Context(), name); wasStopped && err == nil {
		if rt.offlineOrUnknown(r.Context(), *svc) {
			rt.recordPendingAttempt(r.Context(), *svc, svc.Image, store.DeployAttemptSourceStart)
		} else {
			rt.recordInstantDeployAttempt(r.Context(), *svc, svc.Image, store.DeployAttemptSourceStart)
		}
	}

	if releases {
		rt.auditStartRelease(r, name)
		rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventResume, Title: "Started", Detail: msgStartReleasedChanges})
		rt.writeStart(w, r, name, releasedStartResource{ReleasedSavedChanges: true})
		return
	}
	if wasStopped {
		if waiting := rt.heldChanges(r.Context(), name); waiting > 0 {
			rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventResume, Title: "Started", Detail: msgReleasedStart})
			rt.writeStart(w, r, name, releasedStartResource{StartedOnRelease: true, SavedChangesWaiting: waiting})
			return
		}
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventResume, Title: "Started"})
	rt.reloadAndWriteApp(w, r, name, "start app")
}

// heldChanges counts the saved changes a start just left pending. The start is done, so a failed read only logs.
func (rt *Router) heldChanges(ctx context.Context, name string) int {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return 0
	}
	st, err := rt.releasedStatusOf(ctx, *svc)
	if err != nil {
		rt.logger.Warn("api: start app: read released settings failed", slog.String("name", name), slog.String("error", err.Error()))
		return 0
	}
	if st == nil {
		return 0
	}
	return st.Waiting
}

// releasedStartResource is a started app with what became of its saved changes: released without approval, or
// still waiting while it runs on the settings of the last release.
type releasedStartResource struct {
	appResource
	ReleasedSavedChanges bool `json:"released_saved_changes"`
	StartedOnRelease     bool `json:"started_on_release,omitempty"`
	SavedChangesWaiting  int  `json:"saved_changes_waiting,omitempty"`
}

func (rt *Router) writeStart(w http.ResponseWriter, r *http.Request, name string, res releasedStartResource) {
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: start app: reload after update failed", err, slog.String("name", name))
		return
	}
	rt.nudgeReconciler()
	res.appResource = rt.appOut(r.Context(), *svc)
	writeJSON(w, http.StatusOK, res)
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

// wakeHold is downHold plus saved changes that a wake would release without approval. With a readable released copy
// a wake releases nothing, so it goes ahead; only a root start ever releases them.
func (rt *Router) wakeHold(ctx context.Context, name string) (code, detail string, err error) {
	if code, detail, err = rt.downHold(ctx, name); err != nil || code != "" {
		return code, detail, err
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) || (err == nil && !svc.Suspended) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if detail, err = rt.volumeWorkHold(ctx, name); err != nil || detail != "" {
		return holdVolumeWork, detail, err
	}
	reason, err := rt.unattendedStartReason(ctx, *svc)
	if err != nil || reason == "" {
		return "", "", err
	}
	return holdChangesPending, reason, nil
}

const (
	holdVolumeWork = "volume_work"
	holdMoving     = "move_in_progress"
)

// volumeWorkHold says why name must stay stopped for a move or restore of its volumes, "" when it may start. It is not
// part of downHold, because that also gates the start at the end of this work.
func (rt *Router) volumeWorkHold(ctx context.Context, name string) (string, error) {
	st, ok := rt.interruptedStore()
	if !ok {
		return "", nil
	}
	return st.VolumeWorkStartHold(ctx, name)
}

// refuseVolumeWork answers 409 while a move or restore of the volumes of name runs.
func (rt *Router) refuseVolumeWork(ctx context.Context, w http.ResponseWriter, name string) bool {
	st, ok := rt.interruptedStore()
	if !ok {
		return false
	}
	busy, err := st.VolumeWorkRunning(ctx, name)
	if err != nil {
		rt.internalError(w, "api: look for running volume work failed", err, slog.String("name", name))
		return true
	}
	if busy {
		writeError(w, http.StatusConflict, msgVolumeWorkRunning)
	}
	return busy
}

const (
	msgVolumeWorkRunning = "a move or a volume restore of this app is already running: wait until it ends"
	msgVolumeWorkBegan   = "volume work of this app began meanwhile, look at the app's Storage page"
)

// downHold names why name must stay down: an expiry stopped it or a move owns it. Empty code allows.
func (rt *Router) downHold(ctx context.Context, name string) (code, detail string, err error) {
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
			return holdMoving, moving, nil
		}
	}
	if rt.multiNode != nil {
		moves, err := rt.multiNode.store.ListNodeMoves(ctx, store.NodeMoveFilter{Kind: store.NodeMoveKindApp, Resource: name, Status: store.NodeMoveStatusRunning, Limit: 1})
		if err != nil {
			return "", "", err
		}
		if len(moves) > 0 {
			return holdMoving, moving, nil
		}
	}
	return "", "", nil
}
