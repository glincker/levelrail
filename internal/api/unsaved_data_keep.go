package api

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/unsaveddata"
)

// Order of a run, chosen so that no write is lost:
// 1. hold the app, then stop it cleanly: databases write out their -wal and -shm files, and nothing can write any more;
// 2. copy each folder from the stopped container into a new volume and compare every name, owner, mode and content;
// 3. save the volumes and ask for a new container, remove the old one so that it can never run without the volumes,
// then release the hold. Any error before the save starts the old container again.
// unsaved_data_hold.go decides how a held app goes on.

const (
	unsavedRunning  = "running"
	unsavedDone     = "done"
	unsavedFailed   = "failed"
	unsavedNotReady = "kept_not_ready"
	unsavedStuck    = "stopped"
	unsavedGivenUp  = "given_up"
)

const (
	auditActionKeepFiles = "app.keep_files"
	keepRollbackTimeout  = 5 * time.Minute
	keepPollEvery        = time.Second
)

// unsavedRun is the record of one keep run. Clients poll it and never another release's status.
type unsavedRun struct {
	ID         string       `json:"id"`
	State      string       `json:"state"`
	Step       string       `json:"step"`
	Message    string       `json:"message,omitempty"`
	Folders    []keepFolder `json:"folders"`
	StartedAt  string       `json:"started_at"`
	FinishedAt string       `json:"finished_at,omitempty"`
	// giveUp marks a stop that only starting without the files can end.
	giveUp bool
}

type keepStartedResource struct {
	Run unsavedRun `json:"run"`
}

func (rt *Router) unsavedRunOf(app string) *unsavedRun {
	// ref: f78ade03e403
	rt.unsaved.mu.Lock()
	defer rt.unsaved.mu.Unlock()
	run := rt.unsaved.runs[app]
	if run == nil {
		return nil
	}
	c := *run
	return &c
}

// startUnsavedRun reserves the app's one run slot.
func (rt *Router) startUnsavedRun(app string, folders []keepFolder) (unsavedRun, bool, error) {
	id, err := randomHexSuffix()
	if err != nil {
		return unsavedRun{}, false, err
	}
	rt.unsaved.mu.Lock()
	defer rt.unsaved.mu.Unlock()
	if run := rt.unsaved.runs[app]; run != nil && run.State == unsavedRunning {
		return unsavedRun{}, false, nil
	}
	if rt.unsaved.runs == nil {
		rt.unsaved.runs = map[string]*unsavedRun{}
	}
	run := unsavedRun{ID: id, State: unsavedRunning, Step: "hold", Folders: folders, StartedAt: time.Now().UTC().Format(time.RFC3339)}
	c := run
	rt.unsaved.runs[app] = &c
	return run, true, nil
}

func (rt *Router) setUnsavedRun(app string, fn func(*unsavedRun)) {
	rt.unsaved.mu.Lock()
	defer rt.unsaved.mu.Unlock()
	if run := rt.unsaved.runs[app]; run != nil {
		fn(run)
	}
}

func (rt *Router) finishUnsavedRun(app, state, msg string) {
	rt.setUnsavedRun(app, func(run *unsavedRun) {
		run.State, run.Message, run.FinishedAt = state, msg, time.Now().UTC().Format(time.RFC3339)
	})
}

// handleKeepUnsavedData copies folders an app wrote inside its container into new volumes and restarts the app with them.
//
// It needs the plan_hash of GET .../unsaved-data/plan for the same folders, and answers 202 with a run to poll at
// GET .../unsaved-data. ?force=true overrides a disruption budget.
func (rt *Router) handleKeepUnsavedData(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loadUnsavedApp(w, r)
	if !ok {
		return
	}
	var req keepRequest
	if !decodeReqLimit(w, r, &req, 1<<16) {
		return
	}
	if req.GiveUp {
		rt.giveUpKeep(w, r, *svc, req.PlanHash)
		return
	}
	if store.HeldForKeepFiles(*svc) {
		rt.retryHeldKeep(w, r, *svc)
		return
	}
	if req.PlanHash == "" {
		// Protection answers first, so an app that needs approval never reads as a missing field.
		if no := rt.keepRefusal(r.Context(), *svc, ""); no != nil {
			no.write(w)
			return
		}
		writeCodedError(w, http.StatusBadRequest, "plan_required", "read the plan first and send its plan_hash")
		return
	}
	plan, no := rt.planKeep(r.Context(), *svc, req)
	if no != nil {
		no.write(w)
		return
	}
	if !hmac.Equal([]byte(rt.keepPlanHash(plan)), []byte(req.PlanHash)) {
		writeCodedError(w, http.StatusConflict, "plan_changed", "the app changed since this plan was shown: read the plan again")
		return
	}
	if writeDisruption(w, rt.checkDisruption(r, *svc, disruptionStop)) {
		return
	}
	holder, okHold := rt.apps.(mailHolder)
	if rt.execRuntime == nil || rt.orphanedVolumes == nil || !okHold {
		writeError(w, http.StatusNotImplemented, "keeping files is not available on this control plane")
		return
	}
	runtime, err := rt.execRuntime(plan.nodeID)
	if err != nil {
		rt.internalError(w, "api: keep files: resolve runtime failed", err, slog.String("name", svc.Name))
		return
	}
	set := rt.unsavedSettings()
	release, err := rt.volumeTransfers.beginImport(svc.Name, plan.volumes[0].Name, set.Limit(r.Context(), runtimesettings.KeyVolumesTransferMaxConcurrent), rt.transferSpoolDir(r.Context()))
	if err != nil {
		writeCodedError(w, http.StatusConflict, "busy", "another volume copy is running on this server, try again when it is done")
		return
	}
	run, started, err := rt.startUnsavedRun(svc.Name, plan.Folders)
	if err != nil || !started {
		release()
		if err != nil {
			rt.internalError(w, "api: keep files: start run failed", err, slog.String("name", svc.Name))
			return
		}
		writeCodedError(w, http.StatusConflict, "busy", "files are being copied for this app already, wait for it to finish")
		return
	}
	k := &keepRun{
		rt: rt, holder: holder, runtime: runtime, plan: plan, app: svc.Name,
		free: sync.OnceFunc(release), actor: rt.accessActor(r),
		// The job outlives the request, so it carries the caller and asks again before each step.
		caller: r.Clone(authMemoBypass(context.WithoutCancel(r.Context()))),
	}
	_, copyTimeout := rt.transferLimits(r.Context())
	go func() {
		defer k.free()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), copyTimeout)
		defer cancel()
		k.run(ctx)
	}()
	writeJSON(w, http.StatusAccepted, keepStartedResource{Run: run})
}

// keepRun is one run. Fields are only touched by its own goroutine.
type keepRun struct {
	rt      *Router
	holder  mailHolder
	runtime docker.Runtime
	caller  *http.Request
	plan    keepPlan
	app     string
	actor   accessActor
	// free ends the copy mark that blocks starts, stops and other copies.
	free func()

	// held is nil until the app is held.
	held    *heldKeep
	stopped bool
	created []string
}

func (k *keepRun) step(s string) { k.rt.setUnsavedRun(k.app, func(run *unsavedRun) { run.Step = s }) }

func (k *keepRun) run(ctx context.Context) {
	since, err := k.copyAndSave(ctx)
	if err != nil {
		k.fail(ctx, err)
		return
	}
	k.free()
	k.rt.forgetUnsaved(k.app)
	where := k.summary()
	k.rt.recordAppEvent(k.caller, store.AppEvent{AppName: k.app, Kind: store.AppEventConfigChange, Title: "Kept files in a volume", Detail: where})
	k.step("wait")
	wait := time.Duration(k.rt.unsavedSettings().Limit(ctx, runtimesettings.KeyUnsavedReadyMinutes)) * time.Minute
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wait)
	defer cancel()
	if why := k.waitReady(wctx, since); why != "" {
		k.audit(http.StatusAccepted, "not_ready")
		k.rt.finishUnsavedRun(k.app, unsavedNotReady, "The files are safe ("+where+"), but the app is not ready yet: "+why)
		return
	}
	k.audit(http.StatusOK, "kept")
	k.rt.finishUnsavedRun(k.app, unsavedDone, "Kept: "+where)
}

func (k *keepRun) summary() string {
	parts := make([]string, 0, len(k.plan.Folders))
	for _, f := range k.plan.Folders {
		parts = append(parts, f.Path+" is now on volume "+f.Volume)
	}
	return strings.Join(parts, ", ")
}

// check repeats every refusal and compares the app with what was confirmed. A new image is fine:
// the copy still belongs to this app.
func (k *keepRun) check(ctx context.Context) (*store.DesiredService, error) {
	svc, err := k.rt.apps.GetDesiredService(ctx, k.app)
	if err != nil {
		return nil, fmt.Errorf("read the app again: %w", err)
	}
	if !k.rt.stillAuthorized(ctx, k.caller, AbilityWriteSensitive, "app:"+k.app) {
		return nil, errors.New("your access to this app changed")
	}
	own := ""
	if k.held != nil {
		own = k.held.value
	}
	if no := k.rt.keepRefusal(ctx, *svc, own); no != nil && (own != "" || no.Code != "busy") {
		return nil, errors.New(no.Message)
	}
	now, _ := logicalVolumes(*svc)
	if svc.NodeID != k.plan.nodeID || !slices.Equal(now, k.plan.VolumesNow) {
		return nil, errors.New("the app's volumes or server changed meanwhile")
	}
	mark, err := k.rt.keepSettingsMark(ctx, *svc)
	if err != nil {
		return nil, err
	}
	if mark != k.plan.settings {
		return nil, errors.New("the app's settings changed after the plan was shown, and the restart would make them live")
	}
	return svc, nil
}

func (k *keepRun) dataInfo(ctx context.Context) (docker.DataInfo, error) {
	inspector, ok := k.rt.containers.(docker.ContainerDataInspector)
	if !ok {
		return docker.DataInfo{}, errors.New("the container cannot be read")
	}
	info, err := inspector.ContainerDataInfo(ctx, k.plan.containerID)
	if err != nil {
		return info, fmt.Errorf("read the container: %w", err)
	}
	return info, nil
}

// hold stops everything else from replacing the container. The app name lock keeps a save from slipping in between.
func (k *keepRun) hold(ctx context.Context) error {
	defer lockAppName(k.app)()
	svc, err := k.check(ctx)
	if err != nil {
		return err
	}
	info, err := k.dataInfo(ctx)
	if err != nil {
		return err
	}
	name := unsavedRelease(*svc)
	if !info.Running || name != k.plan.release {
		return errors.New("the app was restarted or deployed meanwhile")
	}
	h := &heldKeep{rt: k.rt, holder: k.holder, runtime: k.runtime, app: k.app}
	hold := store.KeepFilesHold{ContainerID: k.plan.containerID, Container: name, Volumes: k.plan.volumes, Started: info.Started}
	if err := h.replace(ctx, hold); err != nil {
		return fmt.Errorf("hold the app: %w", err)
	}
	k.held = h
	return nil
}

// copyAndSave runs steps 1 to 3 and returns when the new container was asked for.
func (k *keepRun) copyAndSave(ctx context.Context) (time.Time, error) {
	if err := k.hold(ctx); err != nil {
		return time.Time{}, err
	}
	svc, err := k.check(ctx)
	if err != nil {
		return time.Time{}, err
	}
	// The hold may have come too late for a deploy that was already under way.
	old, err := k.held.old(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if !old.running || old.ran || unsavedRelease(*svc) != k.held.hold.Container {
		return time.Time{}, errors.New("the app was restarted or deployed meanwhile")
	}
	k.step("stop")
	k.stopped = true
	if err := k.runtime.Stop(ctx, k.plan.containerID, k.stopTime(ctx, *svc)); err != nil {
		return time.Time{}, fmt.Errorf("stop the app: %w", err)
	}
	k.step("copy")
	if err := k.nothingNew(ctx); err != nil {
		return time.Time{}, err
	}
	for i, f := range k.plan.Folders {
		if _, err := k.check(ctx); err != nil {
			return time.Time{}, err
		}
		if err := k.held.untouched(ctx, false); err != nil {
			return time.Time{}, err
		}
		if err := k.copyFolder(ctx, f.Path, k.plan.volumes[i].Name); err != nil {
			return time.Time{}, fmt.Errorf("copy %s: %w", f.Path, err)
		}
	}
	k.step("save")
	return k.save(ctx)
}

// nothingNew looks once more after the stop: a folder the app first wrote after the plan was shown is in no
// list the user saw, and the old container is removed at the end.
func (k *keepRun) nothingNew(ctx context.Context) error {
	limit := time.Duration(k.rt.unsavedSettings().Limit(ctx, runtimesettings.KeyContainerChangesTimeout)) * time.Second
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	info, err := k.dataInfo(ctx)
	if err != nil {
		return err
	}
	report, err := k.rt.analyzeContainer(ctx, k.plan.containerID, info)
	if err != nil {
		return err
	}
	for _, f := range slices.Concat(report.Folders, report.Blocked) {
		known := slices.ContainsFunc(k.plan.Folders, func(p keepFolder) bool { return unsaveddata.Under(f.Path, p.Path) }) ||
			slices.ContainsFunc(k.plan.Lost, func(p unsavedFolderResource) bool { return unsaveddata.Under(f.Path, p.Path) })
		if !known {
			return fmt.Errorf("the app wrote files to %s after the plan was shown: read the plan again", f.Path)
		}
	}
	return nil
}

func (k *keepRun) stopTime(ctx context.Context, svc store.DesiredService) time.Duration {
	secs := k.rt.unsavedSettings().Limit(ctx, runtimesettings.KeyUnsavedStopSeconds)
	if svc.Runtime != nil && svc.Runtime.StopTimeout != nil {
		secs = max(secs, *svc.Runtime.StopTimeout)
	}
	return time.Duration(secs) * time.Second
}

// copyFolder fills one new volume from the stopped container and compares it with what was read.
func (k *keepRun) copyFolder(ctx context.Context, folder, volume string) error {
	exists, err := k.rt.keepVolumeExists(ctx, volume)
	if err != nil {
		return fmt.Errorf("check the volume name: %w", err)
	}
	if exists {
		return fmt.Errorf("volume %q exists by now, and an existing volume is never written to", volume)
	}
	limit, err := k.copyLimit(ctx)
	if err != nil {
		return err
	}
	if err := docker.EnsureVolumeFor(ctx, k.runtime, volume, docker.VolumeOwner{App: k.app, Name: volume}); err != nil {
		return fmt.Errorf("create volume: %w", err)
	}
	k.created = append(k.created, volume)
	archive, ok := k.rt.containers.(docker.ArchiveRuntime)
	if !ok {
		return errors.New("the container's files cannot be read")
	}
	src, _, err := archive.CopyFromContainer(ctx, k.plan.containerID, folder, 0)
	if err != nil {
		return fmt.Errorf("read the files: %w", err)
	}
	defer func() { _ = src.Close() }()
	want, err := k.importFolder(ctx, src, folder, volume, limit)
	if err != nil {
		return err
	}
	return k.verify(ctx, volume, want)
}

func (k *keepRun) importFolder(ctx context.Context, src io.Reader, folder, volume string, limit int64) (unsaveddata.Sum, error) {
	type packed struct {
		sum unsaveddata.Sum
		err error
	}
	pr, pw := io.Pipe()
	done := make(chan packed, 1)
	go func() {
		sum, err := unsaveddata.Repack(ctx, pw, src, folder)
		_ = pw.CloseWithError(err)
		done <- packed{sum, err}
	}()
	_, err := (&backup.VolumeTransfer{Runtime: k.runtime}).Import(ctx, volume, pr, backup.ImportOptions{
		MaxBytes: limit, SpoolDir: k.rt.transferSpoolDir(ctx), OwnFiles: true,
	})
	if err == nil {
		// The import stops at the archive's end marker, the writer still has its last bytes to hand over.
		_, err = io.Copy(io.Discard, pr)
	}
	_ = pr.CloseWithError(io.ErrClosedPipe)
	res := <-done
	if errors.Is(res.err, unsaveddata.ErrSpecialFile) {
		return res.sum, res.err
	}
	if err != nil {
		return res.sum, err
	}
	return res.sum, res.err
}

func (k *keepRun) verify(ctx context.Context, volume string, want unsaveddata.Sum) error {
	out, err := (&backup.VolumeTransfer{Runtime: k.runtime}).Export(ctx, volume, math.MaxInt64)
	if err != nil {
		return fmt.Errorf("read the copy back: %w", err)
	}
	got, err := unsaveddata.SumArchive(ctx, out)
	if closeErr := out.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("read the copy back: %w", err)
	}
	if !got.Equal(want) {
		return fmt.Errorf("%w: %s in the container, %s in the volume", unsaveddata.ErrCopyDiffers, want, got)
	}
	return nil
}

// copyLimit caps one copy so that the staged file and the volume never fill the disk.
func (k *keepRun) copyLimit(ctx context.Context) (int64, error) {
	free, err := k.rt.unsavedFreeBytes()
	if err != nil {
		return 0, fmt.Errorf("read free disk space: %w", err)
	}
	maxBytes, _ := k.rt.transferLimits(ctx)
	limit := min(maxBytes, (free-k.rt.keepMargin(ctx))/2)
	if limit <= 0 {
		return 0, errors.New("not enough free disk space")
	}
	return limit, nil
}

// save is the point of no return: before it the app is as it was, after it the volumes hold the files.
func (k *keepRun) save(ctx context.Context) (time.Time, error) {
	defer lockAppName(k.app)()
	// A clean-up may have removed the stopped container. The compared copy is then all there is, so it is saved.
	if err := k.held.untouched(ctx, true); err != nil {
		return time.Time{}, err
	}
	copied := k.held.hold
	copied.Copied = true
	if err := k.held.replace(ctx, copied); err != nil {
		return time.Time{}, err
	}
	svc, err := k.check(ctx)
	if err != nil {
		return time.Time{}, err
	}
	for _, v := range k.plan.volumes {
		if exists, err := k.rt.keepVolumeExists(ctx, v.Name); err != nil || !exists {
			return time.Time{}, errors.Join(errors.New("the new volume is gone"), err)
		}
	}
	// From here on a cancelled request or a timeout must not leave half a change behind.
	ctx = context.WithoutCancel(ctx)
	code, msg := k.rt.appVolumeReuseVerdict(ctx, k.app, k.plan.volumes, true, func(ctx context.Context, volume string) (bool, bool) {
		return k.rt.appVolumeExists(ctx, svc.NodeID, volume)
	})
	if code != "" {
		return time.Time{}, errors.New(msg)
	}
	since := time.Now()
	if err := k.held.forward(ctx, *svc); err != nil {
		return time.Time{}, err
	}
	return since, k.held.finish(ctx)
}

// waitReady returns "" once this run's new container is ready, or why it is not.
func (k *keepRun) waitReady(ctx context.Context, since time.Time) string {
	why := "it did not start in time"
	for {
		svc, err := k.rt.apps.GetDesiredService(ctx, k.app)
		if err == nil && svc.Suspended {
			return "it was stopped meanwhile, start it when you need it"
		}
		ok, reason, err := (&moveExecutor{rt: k.rt}).Ready(ctx, store.NodeMoveKindApp, k.app, k.plan.nodeID, since, []string{k.plan.containerID})
		if ok {
			return ""
		}
		if err == nil && reason != "" {
			why = reason
		}
		select {
		case <-ctx.Done():
			return why
		case <-time.After(keepPollEvery):
		}
	}
}

// fail puts the app back as it was, or leaves it held when that cannot be done without losing files.
func (k *keepRun) fail(ctx context.Context, cause error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepRollbackTimeout)
	defer cancel()
	defer k.rt.forgetUnsaved(k.app)
	k.step("undo")
	k.rt.logger.Warn("api: keep files failed", slog.String("name", k.app), slog.String("error", cause.Error()))
	err := k.undo(ctx)
	// Before the record ends: whoever reads that it ended can plan, start or copy at once.
	k.free()
	if err != nil {
		k.rt.logger.Error("api: keep files: app stays held", slog.String("name", k.app), slog.String("error", err.Error()))
		var msg string
		var stop *keepNeedsPerson
		switch {
		case errors.Is(err, errKeepSaved):
			msg = "The files are safe on volume " + k.held.volumeText() + ", but the app could not be started with them: " + cause.Error() + ". Try again to finish it."
		case errors.As(err, &stop):
			msg = "The copy ended early (" + cause.Error() + "). " + stop.msg
		default:
			msg = "Nothing was kept (" + cause.Error() + "). " + k.held.stuckText(ctx)
		}
		k.audit(http.StatusInternalServerError, "stopped")
		k.rt.finishStuckRun(k.app, msg, stop)
		if keepNextAfter(err) != keepNextNone {
			go k.rt.recoverKeepHold(context.WithoutCancel(ctx), k.app, keepRecoverFirstWait)
		}
		return
	}
	// Only now is the old container the running and wanted one again, so the unfinished copy can go.
	left := k.rt.removeKeepVolumes(ctx, k.app, k.created)
	msg := "Nothing was kept, the app runs as before: " + cause.Error()
	if !k.stopped && k.oldContainerGone(ctx) {
		msg = "Nothing was kept. The old container is gone, so the app starts in a new one without its files: " + cause.Error()
	}
	if len(left) > 0 {
		msg += ". An unfinished copy is left on volume " + strings.Join(left, ", ")
	}
	k.audit(http.StatusConflict, "undone")
	k.rt.finishUnsavedRun(k.app, unsavedFailed, msg)
}

// oldContainerGone also answers for a run that ended before it could hold the app.
func (k *keepRun) oldContainerGone(ctx context.Context) bool {
	h := k.held
	if h == nil {
		h = &heldKeep{rt: k.rt, runtime: k.runtime, app: k.app, hold: store.KeepFilesHold{ContainerID: k.plan.containerID}}
	}
	old, err := h.old(ctx)
	return err == nil && !old.present
}

func (k *keepRun) undo(ctx context.Context) error {
	if k.held == nil {
		return nil
	}
	defer lockAppName(k.app)()
	if !k.stopped {
		return k.held.release(ctx)
	}
	return k.held.undo(ctx)
}

// removeKeepVolumes removes volumes this process created and never handed to the app. It returns the ones left.
func (rt *Router) removeKeepVolumes(ctx context.Context, app string, volumes []string) (left []string) {
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return volumes
	}
	for _, v := range volumes {
		used := slices.ContainsFunc(all, func(s store.DesiredService) bool {
			return slices.ContainsFunc(s.Volumes, func(m store.ServiceVolume) bool { return m.Name == v })
		})
		if used {
			continue
		}
		if err := rt.orphanedVolumes.RemoveVolume(ctx, v); err != nil {
			rt.logger.Warn("api: keep files: remove unfinished copy failed", slog.String("name", app), slog.String("volume", v), slog.String("error", err.Error()))
			left = append(left, v)
		}
	}
	return left
}

// audit writes the outcome. The middleware row only says that the run was accepted.
func (k *keepRun) audit(status int, outcome string) {
	k.rt.auditKeep(keepCaller{actor: k.actor, req: k.caller}, k.app, k.plan.volumes, status, outcome)
}

// keepCaller is who a step is recorded for. req is nil for the server itself.
type keepCaller struct {
	actor accessActor
	req   *http.Request
}

func (rt *Router) auditKeep(by keepCaller, app string, volumes []store.ServiceVolume, status int, outcome string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: keep files: audit id failed", slog.String("error", err.Error()))
		return
	}
	names := make([]string, 0, len(volumes))
	for _, v := range volumes {
		names = append(names, v.Name)
	}
	detail, err := json.Marshal(map[string]any{"app": app, "volumes": names, "outcome": outcome})
	if err != nil {
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: by.actor.kind, ActorID: by.actor.id, ActorName: by.actor.name, Ability: AbilityWriteSensitive,
		Method: http.MethodPost, Path: "/api/v1/apps/" + app + "/unsaved-data/keep", StatusCode: status,
		CreatedAt: store.FormatAuditTime(time.Now()), Action: auditActionKeepFiles, Detail: string(detail),
	}
	ctx := context.Background()
	if by.req != nil {
		ctx = context.WithoutCancel(by.req.Context())
		entry.RemoteAddr, entry.ClientKind = clientIP(by.req), clientKindFromUserAgent(by.req.Header.Get("User-Agent"))
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: keep files: audit save failed", slog.String("name", app), slog.String("error", err.Error()))
	}
}
