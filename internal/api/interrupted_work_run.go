package api

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

const (
	interruptedRunRunning = "running"
	interruptedRunDone    = "done"
	interruptedRunFailed  = "failed"

	auditActionInterruptedWork = "app.interrupted_work"

	// interruptedWriteTimeout bounds the last writes, which run even when the request or the work was cancelled.
	interruptedWriteTimeout = 30 * time.Second
)

// interruptedRun is one decision being carried out. It lives in memory only: after a restart the item itself is open
// again, because its row says so.
type interruptedRun struct {
	ID         string `json:"id"`
	Item       string `json:"item"`
	Action     string `json:"action"`
	State      string `json:"state"`
	Message    string `json:"message,omitempty"`
	MoveID     string `json:"move_id,omitempty"`
	RestoreID  string `json:"restore_id,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

type interruptedRunKey struct {
	rt  *Router
	app string
}

var interruptedRuns = struct {
	mu sync.Mutex
	m  map[interruptedRunKey]interruptedRun
}{m: map[interruptedRunKey]interruptedRun{}}

func (rt *Router) interruptedRunOf(app string) *interruptedRun {
	// ref: 02da8f716bdf
	interruptedRuns.mu.Lock()
	defer interruptedRuns.mu.Unlock()
	run, ok := interruptedRuns.m[interruptedRunKey{rt, app}]
	if !ok {
		return nil
	}
	return &run
}

// beginInterruptedRun admits one decision per app at a time.
func (rt *Router) beginInterruptedRun(app string, run interruptedRun) bool {
	interruptedRuns.mu.Lock()
	defer interruptedRuns.mu.Unlock()
	key := interruptedRunKey{rt, app}
	if interruptedRuns.m[key].State == interruptedRunRunning {
		return false
	}
	interruptedRuns.m[key] = run
	return true
}

func (rt *Router) updateInterruptedRun(app string, change func(*interruptedRun)) interruptedRun {
	interruptedRuns.mu.Lock()
	defer interruptedRuns.mu.Unlock()
	key := interruptedRunKey{rt, app}
	run := interruptedRuns.m[key]
	change(&run)
	interruptedRuns.m[key] = run
	return run
}

func (rt *Router) dropInterruptedRun(app string) {
	interruptedRuns.mu.Lock()
	defer interruptedRuns.mu.Unlock()
	delete(interruptedRuns.m, interruptedRunKey{rt, app})
}

type resolveInterruptedRequest struct {
	ID       string `json:"id"`
	Action   string `json:"action"`
	PlanHash string `json:"plan_hash"`
	// LeaveStopped ends the item without starting the app. A move that is finished always starts it.
	LeaveStopped bool `json:"leave_stopped"`
}

type resolveInterruptedResource struct {
	Run interruptedRun `json:"run"`
}

// interruptedJob is one confirmed decision with its caller, who is checked again before every step.
type interruptedJob struct {
	rt    *Router
	st    interruptedWorkStore
	req   *http.Request
	app   string
	node  string
	item  interruptedItem
	start bool
}

// handleResolveInterruptedWork finishes or undoes one cut off move or volume restore, with the plan hash that was shown.
// The actions are start, finish, put_back and again. No volume is deleted by any of them. Copying goes on in the background after a 202.
//
// Route: POST /api/v1/apps/{name}/interrupted-work.
func (rt *Router) handleResolveInterruptedWork(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	req, ok := decodeJSON[resolveInterruptedRequest](w, r, 1<<16)
	if !ok {
		return
	}
	if !slices.Contains([]string{interruptedStart, interruptedFinish, interruptedPutBack, interruptedAgain}, req.Action) {
		writeError(w, http.StatusBadRequest, "action must be start, finish, put_back or again")
		return
	}
	if req.Action == interruptedFinish && req.LeaveStopped {
		writeError(w, http.StatusBadRequest, "a finished move starts the app, stop it afterwards")
		return
	}
	st, ok := rt.interruptedStore()
	if !ok || rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "this control plane cannot reach app servers (no node runtime resolver)")
		return
	}
	if rt.refuseIfProtected(w, r, name) {
		return
	}
	// Only the actions that write into a volume need the approval flow.
	if req.Action != interruptedStart && rt.refuseIfProtectedEnvironment(w, r, name, hintVolumeDataProtected) {
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: interrupted work: load app", err, slog.String("name", name))
		return
	}
	caller := r.Clone(authMemoBypass(context.WithoutCancel(r.Context())))
	j := &interruptedJob{rt: rt, st: st, req: caller, app: name, node: svc.NodeID, start: !req.LeaveStopped}
	if rt.refuseInterruptedNow(w, r, j, *svc) {
		return
	}
	items, err := rt.interruptedItems(r.Context(), *svc, true)
	if err != nil {
		rt.internalError(w, "api: interrupted work: read", err, slog.String("name", name))
		return
	}
	i := slices.IndexFunc(items, func(it interruptedItem) bool { return it.ID == req.ID })
	if i < 0 {
		writeCodedError(w, http.StatusConflict, "not_waiting", "this is no longer waiting for a decision: the app was started, or somebody else took care of it")
		return
	}
	if !hmac.Equal([]byte(items[i].PlanHash), []byte(req.PlanHash)) {
		writeCodedError(w, http.StatusConflict, "plan_changed", "this changed since it was shown, look at it again before you decide")
		return
	}
	if !slices.ContainsFunc(items[i].Actions, func(a interruptedAction) bool { return a.Action == req.Action }) {
		writeCodedError(w, http.StatusConflict, "not_possible", "this is not possible here: "+items[i].Summary)
		return
	}
	j.item = items[i]
	runID, err := randomRestoreHistoryID()
	if err != nil {
		rt.internalError(w, "api: interrupted work: generate id", err)
		return
	}
	if !rt.beginInterruptedRun(name, interruptedRun{ID: runID, Item: req.ID, Action: req.Action, State: interruptedRunRunning, StartedAt: time.Now().UTC().Format(time.RFC3339)}) {
		writeInterruptedBusy(w)
		return
	}
	switch req.Action {
	case interruptedStart:
		j.answerStart(w)
	case interruptedFinish:
		j.answerFinish(w, r)
	default:
		j.answerRestore(w, r, req.Action)
	}
}

func writeInterruptedBusy(w http.ResponseWriter) {
	writeCodedError(w, http.StatusConflict, "busy", "a move or restore of this app is running, wait until it ends")
}

// refuseInterruptedNow answers with a refusal while the app cannot be worked on. Nothing has been written then.
func (rt *Router) refuseInterruptedNow(w http.ResponseWriter, r *http.Request, j *interruptedJob, svc store.DesiredService) bool {
	if err := backup.CheckNoImport(j.app); err != nil || rt.volumeTransfers.importing(j.app) {
		writeImportBusy(w)
		return true
	}
	busy, err := j.st.VolumeWorkRunning(r.Context(), j.app)
	if err != nil {
		rt.internalError(w, "api: interrupted work: look for running work", err, slog.String("name", j.app))
		return true
	}
	if busy {
		writeInterruptedBusy(w)
		return true
	}
	if rt.refuseOfflineNode(r.Context(), w, svc, false) {
		return true
	}
	if !j.start {
		return false
	}
	why, err := j.startRefusal(r.Context(), svc)
	if err != nil {
		rt.logger.Error("api: interrupted work: check start failed", slog.String("name", j.app), slog.String("error", err.Error()))
		writeError(w, http.StatusServiceUnavailable, "could not check whether this app may be started, retry later")
		return true
	}
	if why != "" {
		writeError(w, http.StatusConflict, why)
		return true
	}
	return false
}

// startRefusal says why the app must stay down, "" when it may start.
func (j *interruptedJob) startRefusal(ctx context.Context, svc store.DesiredService) (string, error) {
	if _, detail, err := j.rt.downHold(ctx, j.app); err != nil || detail != "" {
		return detail, err
	}
	return j.rt.unattendedStartReason(ctx, svc)
}

// mayGoOn is asked right before a step. The caller, the lock and the protection can all have changed since the request.
func (j *interruptedJob) mayGoOn(ctx context.Context) error {
	if !j.rt.stillAuthorized(ctx, j.req, AbilityRoot, resourcePrefixApp+j.app) {
		return errors.New("the person who started this is no longer allowed to do it")
	}
	return j.rt.appLockError(ctx, j.app)
}

// mayWrite is mayGoOn for a step that replaces files.
func (j *interruptedJob) mayWrite(ctx context.Context) error {
	if err := j.mayGoOn(ctx); err != nil {
		return err
	}
	if err := backup.CheckNoImport(j.app); err != nil {
		return err
	}
	env, protected, err := j.rt.protectedEnvironmentOf(ctx, j.app)
	if err != nil {
		return fmt.Errorf("check the environment: %w", err)
	}
	if protected && env.Protected {
		return errors.New("the app is in a protected environment now")
	}
	svc, err := j.rt.apps.GetDesiredService(ctx, j.app)
	if err != nil {
		return fmt.Errorf("read the app: %w", err)
	}
	if !svc.Suspended {
		return errors.New("the app was started meanwhile")
	}
	if svc.NodeID != j.node {
		return errors.New("the app was placed on another server meanwhile")
	}
	return nil
}

// startApp starts the app under its name lock, unless other cut off work of it still needs a decision.
func (j *interruptedJob) startApp(ctx context.Context, evenWithOthers bool) (started bool, note string, err error) {
	defer lockAppName(j.app)()
	if err := j.mayGoOn(ctx); err != nil {
		return false, "", err
	}
	svc, err := j.rt.apps.GetDesiredService(ctx, j.app)
	if err != nil {
		return false, "", fmt.Errorf("read the app: %w", err)
	}
	if !svc.Suspended {
		return true, "", nil
	}
	if svc.NodeID != j.node {
		return false, "", errors.New("the app was placed on another server meanwhile")
	}
	why, err := j.startRefusal(ctx, *svc)
	if err != nil {
		return false, "", err
	}
	if why != "" {
		return false, "", errors.New(why)
	}
	if !evenWithOthers {
		open, err := j.st.ListInterruptedWork(ctx, j.app)
		if err != nil {
			return false, "", err
		}
		if slices.ContainsFunc(open, func(o store.InterruptedWork) bool { return o.ID != j.item.ID && !j.sameVolume(o) }) {
			return false, "The app stays stopped, because other cut off work of it still needs a decision.", nil
		}
	}
	if err := j.rt.endVolumeWriters(ctx, *svc, j.node); err != nil {
		return false, "", err
	}
	if err := j.rt.resumeStoppedApp(ctx, j.app); err != nil {
		return false, "", err
	}
	j.rt.recordAppEvent(j.req.WithContext(ctx), store.AppEvent{AppName: j.app, Kind: store.AppEventResume, Title: "Started", Detail: "after work that a control plane restart cut off"})
	return true, "", nil
}

func (j *interruptedJob) sameVolume(o store.InterruptedWork) bool {
	return o.Kind == store.InterruptedVolumeRestore && j.item.Kind == o.Kind && o.VolumeName == j.item.Volume
}

// finish records the outcome for the person who waits and in the audit log.
func (j *interruptedJob) finish(ctx context.Context, msg string, err error) interruptedRun {
	state, status := interruptedRunDone, http.StatusOK
	if err != nil {
		state, status = interruptedRunFailed, http.StatusInternalServerError
		msg = strings.TrimSpace(msg + " " + err.Error())
		j.rt.logger.Error("api: interrupted work failed", slog.String("name", j.app), slog.String("error", err.Error()))
	}
	j.rt.dropSafetyLooks(j.app)
	run := j.rt.updateInterruptedRun(j.app, func(run *interruptedRun) {
		run.State, run.Message, run.FinishedAt = state, msg, time.Now().UTC().Format(time.RFC3339)
	})
	detail := auditDetailJSON(map[string]string{"app": j.app, "item": j.item.ID, "kind": j.item.Kind, "action": run.Action, "outcome": state})
	j.rt.auditNamedDetail(j.req.WithContext(ctx), auditActionInterruptedWork, "/api/v1/apps/"+url.PathEscape(j.app)+"/interrupted-work", status, detail)
	return run
}

const (
	noteInterruptedStarted = "cut off by a control plane restart, the app was started as it was"
	noteInterruptedLeft    = "cut off by a control plane restart, the app was left stopped"
	noteInterruptedMoved   = "cut off by a control plane restart, the move was run again"
	noteInterruptedPutBack = "cut off by a control plane restart, the previous files were put back"
	noteInterruptedAgain   = "cut off by a control plane restart, the restore was run again"
)

// answerStart needs no copying, so it ends within the request.
func (j *interruptedJob) answerStart(w http.ResponseWriter) {
	ctx, cancel := context.WithTimeout(j.req.Context(), interruptedWriteTimeout)
	defer cancel()
	msg, note := j.app+" was started.", noteInterruptedStarted
	var err error
	if j.start {
		_, _, err = j.startApp(ctx, true)
	} else {
		msg, note = j.app+" stays stopped.", noteInterruptedLeft
		// The item is gone after this, so nothing else would end what may still write.
		err = j.endWriters(ctx)
	}
	switch {
	case err != nil:
	case j.item.Kind == store.InterruptedMove:
		err = j.st.EndInterruptedMoves(ctx, j.app, note)
	default:
		err = j.st.EndInterruptedRestores(ctx, j.app, j.item.Volume, note)
	}
	if err == nil && j.start {
		// The list shows stopped apps only. Whatever else was open must not come back when the app is stopped later.
		err = errors.Join(j.st.EndInterruptedMoves(ctx, j.app, note), j.st.EndInterruptedRestores(ctx, j.app, "", note))
	}
	run := j.finish(ctx, msgIf(err == nil, msg), err)
	if err != nil {
		writeError(w, http.StatusConflict, "not done: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resolveInterruptedResource{Run: run})
}

func msgIf(ok bool, msg string) string {
	if ok {
		return msg
	}
	return ""
}

// answerFinish runs the whole move again. It never trusts a volume that was copied before the restart.
func (j *interruptedJob) answerFinish(w http.ResponseWriter, r *http.Request) {
	cw := &rerunCaptureWriter{header: http.Header{}}
	ready := make(chan struct{})
	j.rt.moveAppWithVolumes(cw, r, moveAppWithVolumesRequest{NodeID: j.item.work.ToNodeID}, volumeMoveOptions{
		startAfter: true,
		allowed:    j.mayWrite,
		done: func(ctx context.Context, moveID string) {
			// The run must know its move before it can end.
			<-ready
			j.endMove(ctx, moveID)
		},
	})
	var moved appVolumeMoveResource
	if cw.code == http.StatusAccepted || cw.code == http.StatusOK {
		if err := json.Unmarshal(cw.body.Bytes(), &moved); err != nil {
			j.rt.logger.Error("api: interrupted work: read move", slog.String("name", j.app), slog.String("error", err.Error()))
		}
	}
	run := j.rt.updateInterruptedRun(j.app, func(run *interruptedRun) { run.MoveID = moved.ID })
	close(ready)
	switch cw.code {
	case http.StatusAccepted:
		writeJSON(w, http.StatusAccepted, resolveInterruptedResource{Run: run})
	case http.StatusOK:
		// The app has no volume left to copy, so the placement is all there was to do.
		j.node = moved.ToNodeID
		j.answerStart(w)
	default:
		j.rt.dropInterruptedRun(j.app)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(max(cw.code, http.StatusBadRequest))
		_, _ = w.Write(cw.body.Bytes()) //nolint:gosec // the JSON error of the move handler, passed on as it is
	}
}

func (j *interruptedJob) endMove(ctx context.Context, moveID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), interruptedWriteTimeout)
	defer cancel()
	m, err := j.rt.appVolumeMoves.GetAppVolumeMove(ctx, moveID)
	if err != nil {
		j.finish(ctx, "The result of the move could not be read.", err)
		return
	}
	svc, err := j.rt.apps.GetDesiredService(ctx, j.app)
	if err != nil {
		j.finish(ctx, "The app could not be read after the move.", err)
		return
	}
	if !svc.Suspended {
		j.rt.recordAppEvent(j.req.WithContext(ctx), store.AppEvent{AppName: j.app, Kind: store.AppEventResume, Title: "Started", Detail: "after a move that a control plane restart had cut off"})
		if err := j.st.EndInterruptedMoves(ctx, j.app, noteInterruptedMoved); err != nil {
			j.finish(ctx, "", err)
			return
		}
	}
	switch {
	case m.Status == store.BackupStatusSucceeded:
		j.finish(ctx, "The move to "+nodeOr(j.item.ToNode, "the new server")+" is finished and "+j.app+" was started there.", nil)
	case !svc.Suspended:
		j.finish(ctx, "The move failed again. "+j.app+" was started on "+nodeOr(j.item.FromNode, "the old server")+", where its files are complete.", errors.New(m.Error))
	default:
		j.finish(ctx, "The move failed again and "+j.app+" is still stopped.", errors.New(m.Error))
	}
}

// answerRestore claims the row and lets the copying go on in the background.
func (j *interruptedJob) answerRestore(w http.ResponseWriter, r *http.Request, action string) {
	if action == interruptedAgain {
		hist, err := j.rt.backupHistory.GetBackupHistory(r.Context(), j.item.BackupID)
		if err != nil {
			j.rt.dropInterruptedRun(j.app)
			writeError(w, http.StatusConflict, "the backup of this restore can no longer be read")
			return
		}
		if j.rt.refuseForeignVolumeBackup(w, r, j.app, hist) {
			j.rt.dropInterruptedRun(j.app)
			return
		}
	}
	if err := j.st.ClaimInterruptedRestore(r.Context(), j.item.ID); err != nil {
		j.rt.dropInterruptedRun(j.app)
		if errors.Is(err, store.ErrInterruptedWorkChanged) {
			writeCodedError(w, http.StatusConflict, "not_waiting", "somebody else is taking care of this already")
			return
		}
		j.rt.internalError(w, "api: interrupted work: claim", err, slog.String("name", j.app))
		return
	}
	ctx := j.rt.volumeRestoreContext(r.Context())
	go func() { //nolint:gosec // deliberately not r.Context(): the copy must outlive this request
		if action == interruptedPutBack {
			j.runPutBack(ctx)
			return
		}
		j.runAgain(ctx)
	}()
	run := j.rt.interruptedRunOf(j.app)
	writeJSON(w, http.StatusAccepted, resolveInterruptedResource{Run: *run})
}

func (j *interruptedJob) endWriters(ctx context.Context) error {
	svc, err := j.rt.apps.GetDesiredService(ctx, j.app)
	if err != nil {
		return fmt.Errorf("read the app: %w", err)
	}
	return j.rt.endVolumeWriters(ctx, *svc, j.node)
}

// stopLeftContainers ends what a cut off stop or restore left running, so nothing writes while files are replaced.
func (j *interruptedJob) stopLeftContainers(ctx context.Context) (docker.Runtime, error) {
	if err := j.mayWrite(ctx); err != nil {
		return nil, err
	}
	runtime, err := j.rt.execRuntime(j.node)
	if err != nil {
		return nil, fmt.Errorf("reach the server: %w", err)
	}
	if err := application.New(j.app, j.rt.apps, runtime, j.rt.teardownOpts...).Teardown(j.rt.fenced(ctx, j.app)); err != nil {
		return nil, fmt.Errorf("stop the app: %w", err)
	}
	if err := j.endWriters(ctx); err != nil {
		return nil, err
	}
	return runtime, nil
}

func (j *interruptedJob) runPutBack(ctx context.Context) {
	runtime, err := j.stopLeftContainers(ctx)
	if err == nil {
		err = j.putBack(ctx, runtime)
	}
	if err != nil {
		j.reopen(ctx, "The previous files were not put back. "+j.app+" is still stopped.", err)
		return
	}
	j.endRestore(ctx, "The previous files of volume "+j.item.Volume+" were put back. The copy stays on "+j.item.CopyVolume+" until you delete it.", noteInterruptedPutBack)
}

func (j *interruptedJob) putBack(ctx context.Context, runtime docker.Runtime) error {
	if h, ok := j.rt.serviceVolumeRestoreRunner.(interface {
		HoldVolumeRestore(serviceName string) (func(), bool)
	}); ok {
		release, free := h.HoldVolumeRestore(j.app)
		if !free {
			return backup.ErrRestoreInProgress
		}
		defer release()
	}
	return backup.PutSafetyCopyBack(ctx, runtime, j.item.docker, j.item.use, j.item.copies, j.mayWrite)
}

func (j *interruptedJob) runAgain(ctx context.Context) {
	other, err := j.rt.otherVolumeMounter(ctx, j.app, j.item.docker)
	if err == nil && other != "" {
		err = errors.New(sharedVolumeRestoreMessage(j.item.docker))
	}
	var id string
	if err == nil {
		id, err = randomRestoreHistoryID()
	}
	if err == nil {
		_, err = j.stopLeftContainers(ctx)
	}
	if err != nil {
		j.reopen(ctx, "The restore was not run again. "+j.app+" is still stopped.", err)
		return
	}
	j.rt.updateInterruptedRun(j.app, func(run *interruptedRun) { run.RestoreID = id })
	if err := j.rt.serviceVolumeRestoreRunner.RunVolumeRestore(ctx, id, j.app, j.item.Volume, j.item.docker, j.item.BackupID); err != nil {
		j.reopen(ctx, "The restore failed again. "+j.app+" is still stopped.", err)
		return
	}
	j.endRestore(ctx, "Volume "+j.item.Volume+" was restored.", noteInterruptedAgain)
}

// reopen makes the item wait for a decision again. A process that dies before this leaves the row running, and the
// next start reopens it.
func (j *interruptedJob) reopen(ctx context.Context, msg string, cause error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), interruptedWriteTimeout)
	defer cancel()
	err := backup.FinishWithRetry(ctx, func() error { return j.st.ReleaseInterruptedRestore(ctx, j.item.ID, time.Now()) })
	j.finish(ctx, msg, errors.Join(cause, err))
}

// endRestore starts the app and closes the item. The files are complete here, so when only the start fails the item
// stays open and offers it.
func (j *interruptedJob) endRestore(ctx context.Context, msg, note string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), interruptedWriteTimeout)
	defer cancel()
	if j.start {
		started, why, err := j.startApp(ctx, false)
		if err != nil {
			j.reopen(ctx, msg+" "+j.app+" was not started.", err)
			return
		}
		if started {
			why = j.app + " was started."
		}
		msg += " " + why
	} else {
		msg += " " + j.app + " stays stopped."
	}
	err := backup.FinishWithRetry(ctx, func() error {
		return j.st.FinishRestoreHistory(ctx, j.item.ID, store.BackupStatusFailed, note, time.Now().UTC().Format(time.RFC3339))
	})
	j.finish(ctx, msg, errors.Join(err, j.st.EndInterruptedRestores(ctx, j.app, j.item.Volume, note)))
}
