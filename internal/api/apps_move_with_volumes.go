package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// AppVolumeMoveStore is the store surface handleMoveAppWithVolumes and its
// history endpoints need: recording a "move with volumes" attempt's steps
// and final outcome as it happens, so a caller can see exactly how far a
// partially-failed move got instead of a single black-box result.
// *store.DB satisfies this structurally.
type AppVolumeMoveStore interface {
	StartAppVolumeMove(ctx context.Context, m store.AppVolumeMove) error
	UpdateAppVolumeMoveSteps(ctx context.Context, id string, steps []store.AppVolumeMoveStep) error
	FinishAppVolumeMove(ctx context.Context, id, status, errMsg, finishedAt string) error
	GetAppVolumeMove(ctx context.Context, id string) (store.AppVolumeMove, error)
	ListAppVolumeMoves(ctx context.Context, serviceName string) ([]store.AppVolumeMove, error)
	ListAppVolumeMovesPage(ctx context.Context, serviceName string, limit, offset int) ([]store.AppVolumeMove, error)
	CountAppVolumeMoves(ctx context.Context, serviceName string) (int, error)
	ListAllAppVolumeMoves(ctx context.Context) ([]store.AppVolumeMove, error)
}

// appVolumeMoveStepResource mirrors store.AppVolumeMoveStep.
type appVolumeMoveStepResource struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

// appVolumeMoveResource is the wire shape for one "move with volumes"
// attempt, returned by handleMoveAppWithVolumes (202, steps still empty)
// and both history endpoints below (steps filled in as the background
// goroutine progresses).
type appVolumeMoveResource struct {
	ID          string                      `json:"id"`
	ServiceName string                      `json:"service_name"`
	FromNodeID  string                      `json:"from_node_id"`
	ToNodeID    string                      `json:"to_node_id"`
	Status      string                      `json:"status"`
	Error       string                      `json:"error,omitempty"`
	Steps       []appVolumeMoveStepResource `json:"steps"`
	StartedAt   string                      `json:"started_at"`
	FinishedAt  string                      `json:"finished_at,omitempty"`
}

func toAppVolumeMoveResource(m store.AppVolumeMove) appVolumeMoveResource {
	steps := make([]appVolumeMoveStepResource, len(m.Steps))
	for i, s := range m.Steps {
		steps[i] = appVolumeMoveStepResource{
			Name: s.Name, Status: s.Status, Error: s.Error,
			StartedAt: s.StartedAt, FinishedAt: s.FinishedAt,
		}
	}
	return appVolumeMoveResource{
		ID: m.ID, ServiceName: m.ServiceName, FromNodeID: m.FromNodeID, ToNodeID: m.ToNodeID,
		Status: m.Status, Error: m.Error, Steps: steps, StartedAt: m.StartedAt, FinishedAt: m.FinishedAt,
	}
}

// moveAppWithVolumesRequest is POST /api/v1/apps/{name}/move-with-volumes's
// body, the same node_id shape setAppNodeRequest already establishes.
type moveAppWithVolumesRequest struct {
	NodeID string `json:"node_id"`
}

// volumeMoveOptions is what finishing a cut off move changes about a plain one.
type volumeMoveOptions struct {
	// startAfter starts the app when the move ends either way, although it is stopped now.
	startAfter bool
	// allowed is asked again before every volume and before the placement changes.
	allowed func(ctx context.Context) error
	// done runs once in the background after the move is recorded as finished.
	done func(ctx context.Context, moveID string)
}

// handleMoveAppWithVolumes handles
// POST /api/v1/apps/{name}/move-with-volumes: always responds with an
// appVolumeMoveResource so a caller never branches on shape, only status
// code (200 already-succeeded, or 202 poll GET .../moves/{id}). No
// volumes, or already on the target node, takes the synchronous
// applyPlainNodeMove path instead of standing up a background job with
// nothing real to do.
func (rt *Router) handleMoveAppWithVolumes(w http.ResponseWriter, r *http.Request) {
	var req moveAppWithVolumesRequest
	if rt.execRuntime == nil {
		writeVolumeMovesOff(w)
		return
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	rt.moveAppWithVolumes(w, r, req, volumeMoveOptions{})
}

func writeVolumeMovesOff(w http.ResponseWriter) {
	writeError(w, http.StatusNotImplemented, "node-to-node volume moves are not configured on this control plane (no node runtime resolver)")
}

// moveAppWithVolumes checks and starts the move of the app in r's path. It answers 202 when it went to the background.
func (rt *Router) moveAppWithVolumes(w http.ResponseWriter, r *http.Request, req moveAppWithVolumesRequest, opts volumeMoveOptions) {
	if rt.execRuntime == nil {
		writeVolumeMovesOff(w)
		return
	}
	name := r.PathValue("name")
	req.NodeID = rt.canonicalNodeID(req.NodeID)
	if err := rt.authorizePlacementTarget(r, req.NodeID); err != nil {
		rt.respondPlacementValidationError(w, err, req.NodeID, "api: move app with volumes: look up node failed")
		return
	}

	if err := backup.CheckNoImport(name); err != nil {
		writeImportBusy(w)
		return
	}
	if rt.refuseVolumeWork(r.Context(), w, name) {
		return
	}
	// Nothing runs, so what holds the app now is a restore that waits: a move would copy its half filled volume.
	if hold, err := rt.volumeWorkHold(r.Context(), name); err != nil {
		rt.internalError(w, "api: move app with volumes: look for a waiting restore failed", err, slog.String("name", name))
		return
	} else if hold != "" {
		writeError(w, http.StatusConflict, hold)
		return
	}
	existing, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: move app with volumes: load existing failed", err, slog.String("name", name))
		return
	}

	moving, why, err := rt.withReleasedMounts(r.Context(), *existing)
	if err != nil {
		rt.internalError(w, "api: move app with volumes: check released settings failed", err, slog.String("name", name))
		return
	} else if why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	existing = &moving

	fromNodeID := existing.NodeID
	if why, err := rt.rawCopyRefusal(r.Context(), *existing, "", fromNodeID, req.NodeID); err != nil {
		rt.internalError(w, "api: move app with volumes: check volume data failed", err, slog.String("name", name))
		return
	} else if why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	moveID, err := randomAppVolumeMoveID()
	if err != nil {
		rt.internalError(w, "api: move app with volumes: generate id failed", err)
		return
	}
	startedAt := time.Now().UTC().Format(time.RFC3339)
	if err := rt.appVolumeMoves.StartAppVolumeMove(r.Context(), store.AppVolumeMove{
		ID: moveID, ServiceName: name, FromNodeID: fromNodeID, ToNodeID: req.NodeID, StartedAt: startedAt,
	}); errors.Is(err, store.ErrAppVolumeMoveRunning) {
		writeError(w, http.StatusConflict, msgVolumeWorkRunning)
		return
	} else if errors.Is(err, store.ErrVolumeRestoreWaiting) {
		writeError(w, http.StatusConflict, "a cut off volume restore of this app waits for a decision, take it on the app's Storage page first")
		return
	} else if err != nil {
		rt.internalError(w, "api: move app with volumes: start history failed", err, slog.String("name", name))
		return
	}

	// "" and the local id are one Docker daemon: a copy there would clear the volume it reads.
	if len(existing.Volumes) == 0 || rt.moveExec().sameNode(fromNodeID, req.NodeID) {
		steps := &appVolumeMoveSteps{rt: rt, ctx: r.Context(), moveID: moveID}
		finish := steps.start("update_placement")
		if err := rt.applyPlainNodeMove(r.Context(), name, fromNodeID, req.NodeID); err != nil {
			finish(err)
			rt.finishAppVolumeMove(r.Context(), moveID, err)
			rt.internalError(w, "api: move app with volumes: plain move failed", err, slog.String("name", name))
			return
		}
		finish(nil)
		rt.finishAppVolumeMove(r.Context(), moveID, nil)
		rt.nudgeReconciler()

		final, err := rt.appVolumeMoves.GetAppVolumeMove(r.Context(), moveID)
		if err != nil {
			rt.internalError(w, "api: move app with volumes: reload after move failed", err, slog.String("move_id", moveID))
			return
		}
		writeJSON(w, http.StatusOK, toAppVolumeMoveResource(final))
		return
	}

	volumeNames := make([]string, len(existing.Volumes))
	for i, v := range existing.Volumes {
		volumeNames[i] = v.Name
	}

	runCtx, wasStopped := rt.volumeRestoreContext(r.Context()), existing.Suspended
	go func() { //nolint:gosec // deliberately not r.Context(): it is cancelled the moment this handler returns, the same reasoning handleTriggerVolumeBackup's own goroutine gives
		rt.runAppVolumeMove(runCtx, moveID, name, fromNodeID, req.NodeID, volumeNames, wasStopped, opts)
		if opts.done != nil {
			opts.done(runCtx, moveID)
		}
	}()

	writeJSON(w, http.StatusAccepted, appVolumeMoveResource{
		ID: moveID, ServiceName: name, FromNodeID: fromNodeID, ToNodeID: req.NodeID,
		Status: store.BackupStatusRunning, Steps: []appVolumeMoveStepResource{}, StartedAt: startedAt,
	})
}

// appVolumeMoveSteps accumulates store.AppVolumeMoveStep entries and
// persists the full list after every change, so GetAppVolumeMove reflects
// live progress rather than only a result recorded at the very end.
type appVolumeMoveSteps struct {
	rt     *Router
	ctx    context.Context
	moveID string
	steps  []store.AppVolumeMoveStep
	// recover runs once before a failed move is finished.
	recover func()
	// allowed is asked before a step that copies files or changes the placement, nil allows.
	allowed func(ctx context.Context) error
}

// start appends a new running step and persists it, returning a finish
// func the caller invokes with the step's outcome (nil for success).
func (s *appVolumeMoveSteps) start(name string) func(err error) {
	idx := len(s.steps)
	s.steps = append(s.steps, store.AppVolumeMoveStep{
		Name: name, Status: store.BackupStatusRunning, StartedAt: time.Now().UTC().Format(time.RFC3339),
	})
	s.persist()
	return func(err error) {
		s.steps[idx].FinishedAt = time.Now().UTC().Format(time.RFC3339)
		if err != nil {
			s.steps[idx].Status = store.BackupStatusFailed
			s.steps[idx].Error = err.Error()
		} else {
			s.steps[idx].Status = store.BackupStatusSucceeded
		}
		s.persist()
	}
}

func (s *appVolumeMoveSteps) persist() {
	if err := s.rt.appVolumeMoves.UpdateAppVolumeMoveSteps(s.ctx, s.moveID, s.steps); err != nil {
		s.rt.logger.Error("api: move app with volumes: persist step failed", slog.String("error", err.Error()), slog.String("move_id", s.moveID))
	}
}

// runAppVolumeMove is handleMoveAppWithVolumes' actual work: stop, move
// each volume (internal/backup.MoveVolume, no S3 target needed), flip
// node_id, resume. Every step's outcome is persisted before the next
// (appVolumeMoveSteps), so a poller sees exactly how far it got.
//
// node_id changes only after every volume has copied and checked out, so a
// failed step starts the app again on its source, which Archive never touches.
func (rt *Router) runAppVolumeMove(ctx context.Context, moveID, serviceName, fromNodeID, toNodeID string, volumeNames []string, wasStopped bool, opts volumeMoveOptions) {
	steps := &appVolumeMoveSteps{rt: rt, ctx: ctx, moveID: moveID, allowed: opts.allowed}
	if wasStopped && !opts.startAfter {
		// Kept so that, after a restart in the middle, it is known who stopped the app.
		steps.start(moveStepWasStopped)(nil)
	}
	if !wasStopped || opts.startAfter {
		steps.recover = func() {
			finish := steps.start("resume_on_source")
			finish(rt.resumeStoppedApp(ctx, serviceName))
		}
	}

	srcRuntime, err := rt.execRuntime(fromNodeID)
	if err != nil {
		rt.finishAppVolumeMove(ctx, moveID, fmt.Errorf("resolve source node runtime: %w", err))
		return
	}
	if rt.runMoveStep(ctx, steps, moveID, "stop_app", func() error {
		if err := rt.endSleepOnHandStop(ctx, serviceName); err != nil {
			return err
		}
		if err := rt.apps.UpdateServiceSuspended(ctx, serviceName, true); err != nil {
			return err
		}
		return application.New(serviceName, rt.apps, srcRuntime, rt.teardownOpts...).Teardown(rt.fenced(ctx, serviceName))
	}) {
		return
	}

	dstRuntime, err := rt.execRuntime(toNodeID)
	if err != nil {
		if steps.recover != nil {
			steps.recover()
		}
		rt.finishAppVolumeMove(ctx, moveID, fmt.Errorf("resolve destination node runtime: %w", err))
		return
	}
	for _, runtime := range []docker.Runtime{srcRuntime, dstRuntime} {
		if err := backup.EndVolumeWriters(ctx, runtime, volumeNames); err != nil {
			if steps.recover != nil {
				steps.recover()
			}
			rt.finishAppVolumeMove(ctx, moveID, fmt.Errorf("an earlier restore or move may still write into the volumes and could not be ended, nothing was copied: %w", err))
			return
		}
	}
	archiver := &backup.ContainerVolumeArchiver{Runtime: srcRuntime}
	restorer := &backup.ContainerVolumeRestorer{Runtime: dstRuntime}

	for _, volumeName := range volumeNames {
		volumeName := volumeName
		if rt.runMoveStep(ctx, steps, moveID, appMoveVolumeStep+volumeName, func() error {
			return backup.MoveVolume(ctx, archiver, restorer, volumeName)
		}) {
			return
		}
	}

	if rt.runMoveStep(ctx, steps, moveID, "update_placement", func() error {
		return rt.apps.UpdateServiceNode(ctx, serviceName, toNodeID)
	}) {
		return
	}

	if rt.runMoveStep(ctx, steps, moveID, "resume_app", func() error {
		return rt.resumeStoppedApp(ctx, serviceName)
	}) {
		return
	}

	rt.finishAppVolumeMove(ctx, moveID, nil)
}

// runMoveStep runs one step of runAppVolumeMove: starts it, runs op, records
// success or failure. On failure it also finishes the whole move (the
// caller's own signal to stop) and returns true. Collapses the repeated
// "start, run, record, maybe abort" shape every step in runAppVolumeMove
// otherwise needs on its own.
func (rt *Router) runMoveStep(ctx context.Context, steps *appVolumeMoveSteps, moveID, name string, op func() error) (aborted bool) {
	finish := steps.start(name)
	var err error
	if steps.allowed != nil && (strings.HasPrefix(name, appMoveVolumeStep) || name == "update_placement") {
		if err = steps.allowed(ctx); err != nil {
			// Whoever may not go on may not start the app either, it stays as it was found.
			steps.recover = nil
		}
	}
	if err == nil {
		err = op()
	}
	if err != nil {
		finish(err)
		if steps.recover != nil {
			steps.recover()
		}
		rt.finishAppVolumeMove(ctx, moveID, err)
		return true
	}
	finish(nil)
	return false
}

func (rt *Router) finishAppVolumeMove(ctx context.Context, moveID string, runErr error) {
	status := store.BackupStatusSucceeded
	errMsg := ""
	if runErr != nil {
		status = store.BackupStatusFailed
		errMsg = runErr.Error()
		rt.logger.Error("api: move app with volumes failed", slog.String("error", runErr.Error()), slog.String("move_id", moveID))
	}
	finishedAt := time.Now().UTC().Format(time.RFC3339)
	// A row left running holds the app until the next boot.
	if err := backup.FinishWithRetry(ctx, func() error {
		return rt.appVolumeMoves.FinishAppVolumeMove(ctx, moveID, status, errMsg, finishedAt)
	}); err != nil {
		rt.logger.Error("api: move app with volumes: finish history failed", slog.String("error", err.Error()), slog.String("move_id", moveID))
	}
}

// handleListAppVolumeMoves handles GET /api/v1/apps/{name}/moves: every
// "move with volumes" attempt for name, newest first.
func (rt *Router) handleListAppVolumeMoves(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: list app volume moves: load service failed", err, slog.String("name", name))
		return
	}

	limit, offset := pageWindow(r, ctxListMaxLimit(r.Context()))
	moves, err := rt.appVolumeMoves.ListAppVolumeMovesPage(r.Context(), name, limit, offset)
	total, cerr := rt.appVolumeMoves.CountAppVolumeMoves(r.Context(), name)
	if err == nil {
		err = cerr
	}
	if err != nil {
		rt.internalError(w, "api: list app volume moves failed", err, slog.String("name", name))
		return
	}
	setTotalCount(w, total)
	out := make([]appVolumeMoveResource, 0, len(moves))
	for _, m := range moves {
		out = append(out, toAppVolumeMoveResource(m))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetAppVolumeMove handles GET /api/v1/apps/{name}/moves/{id}: the
// single-attempt counterpart of handleListAppVolumeMoves, what the UI and
// CLI poll while a move is still running.
func (rt *Router) handleGetAppVolumeMove(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	id := r.PathValue("id")

	m, err := rt.appVolumeMoves.GetAppVolumeMove(r.Context(), id)
	if errors.Is(err, store.ErrAppVolumeMoveNotFound) {
		writeError(w, http.StatusNotFound, "move not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: get app volume move failed", err, slog.String("move_id", id))
		return
	}
	if m.ServiceName != name {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("move %q was not for app %q", id, name))
		return
	}
	writeJSON(w, http.StatusOK, toAppVolumeMoveResource(m))
}

func randomAppVolumeMoveID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate app volume move id: %w", err)
	}
	return "avm_" + base64.RawURLEncoding.EncodeToString(buf), nil
}
