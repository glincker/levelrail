package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/cleanstop"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Outcomes of one fix and check.
const (
	stopCheckRunning = "checking"
	stopCheckFixed   = "fixed"
	stopCheckPutBack = "put_back"
	stopCheckKept    = "kept"
	stopCheckFailed  = "failed"
)

const (
	auditStopFixPutBack = "app.stops_put_back"
	titleStopPutBack    = "Clean stop fix did not help, the old value was put back"
	// stopLookback is how far back a specific record is searched, apart from the counting window.
	stopLookback = 50
	// stopExitSkew is how far a stop record may be from the exit it describes.
	stopExitSkew = 5 * time.Second

	stopFixBodyLimit    = 4 << 10
	stopPutBackTimeout  = 30 * time.Second
	stopProcFileMaxByte = 64 << 10
)

// stopCheckPoll is how often a running check reads for its own result.
var stopCheckPoll = 2 * time.Second

type stopCheck struct {
	Status  string   `json:"status"`
	Message string   `json:"message"`
	Seconds *float64 `json:"seconds,omitempty"`
}

// stopRuns holds the latest check of each app. A restart of the control plane forgets them.
type stopRuns struct {
	mu sync.Mutex
	m  map[string]stopCheck
}

// begin reserves app, false when a check of it is still running.
func (s *stopRuns) begin(app string) bool {
	// ref: 8d4f4217963b
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m[app].Status == stopCheckRunning {
		return false
	}
	if s.m == nil {
		s.m = map[string]stopCheck{}
	}
	s.m[app] = stopCheck{Status: stopCheckRunning, Message: "Saving the setting and waiting for the next stop."}
	return true
}

func (s *stopRuns) set(app string, c stopCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[app] = c
}

func (s *stopRuns) drop(app string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, app)
}

func (s *stopRuns) get(app string) *stopCheck {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.m[app]
	if !ok {
		return nil
	}
	return &c
}

type appStopsResource struct {
	App         string         `json:"app"`
	State       string         `json:"state"`
	Stops       int            `json:"stops"`
	Forced      int            `json:"forced"`
	LastSeconds *float64       `json:"last_seconds,omitempty"`
	WaitSeconds int            `json:"wait_seconds,omitempty"`
	Reason      string         `json:"reason,omitempty"`
	Explanation string         `json:"explanation,omitempty"`
	ExecLine    string         `json:"exec_line,omitempty"`
	Fix         *cleanstop.Fix `json:"fix,omitempty"`
	// Revision binds a fix to the runtime options it was planned from.
	Revision string     `json:"revision,omitempty"`
	Check    *stopCheck `json:"check,omitempty"`
}

type appStopsList struct {
	Items []appStopsResource `json:"items"`
}

type appStopsFixRequest struct {
	Revision string `json:"revision"`
	Field    string `json:"field"`
	To       string `json:"to"`
}

func (rt *Router) stopSettingInt(ctx context.Context, key string) int {
	return rt.runtimeSettings.Int(ctx, key)
}

// stopsMeasured reports whether stops of svc carry an exit code here.
func (rt *Router) stopsMeasured(svc store.DesiredService) bool {
	return rt.isLocalNode(svc.NodeID) && len(svc.ReplicaNodes) == 0
}

// stopSummary counts app's recent stops. A server with an agent sends no exit code, so it is never measured.
func (rt *Router) stopSummary(ctx context.Context, svc store.DesiredService) (appStopsResource, error) {
	res := appStopsResource{App: svc.Name, State: cleanstop.StateNotMeasured, Check: rt.stopFixes.get(svc.Name)}
	events := rt.appEvents()
	if events == nil || !rt.stopsMeasured(svc) {
		return res, nil
	}
	stops, err := cleanstop.Recent(ctx, events, svc.Name, rt.stopSettingInt(ctx, runtimesettings.KeyCleanStopWindow))
	if err != nil {
		return res, err
	}
	sum := cleanstop.Summarize(stops)
	res.State, res.Stops, res.Forced = sum.State, sum.Stops, sum.Forced
	if sum.Last != nil {
		res.WaitSeconds = sum.Last.Wait
		if sum.Last.Seconds >= 0 {
			res.LastSeconds = &sum.Last.Seconds
		}
	}
	return res, nil
}

// effectiveStopWait is what Docker gives the container: the longer of the grace default and stop_timeout.
func effectiveStopWait(r *spec.RuntimeOptions) int {
	wait := int(application.StopGraceFromEnv(os.Getenv).Seconds())
	if r != nil && r.StopTimeout != nil {
		wait = max(wait, *r.StopTimeout)
	}
	return wait
}

// initWasPutBack says an earlier fix tried init and it did not help.
func (rt *Router) initWasPutBack(ctx context.Context, app string) bool {
	events := rt.appEvents()
	if events == nil {
		return false
	}
	list, err := events.ListAppEvents(ctx, app, nil, time.Time{}, []string{store.AppEventConfigChange}, stopLookback)
	if err != nil {
		rt.logger.Warn("api: read earlier stop fixes failed", slog.String("name", app), slog.String("error", err.Error()))
		return false
	}
	return slices.ContainsFunc(list, func(e store.AppEvent) bool {
		return e.Title == titleStopPutBack && slices.Contains(e.Keys, cleanstop.FieldInit)
	})
}

// stopSignalReader is the local Docker client; without it TERM is assumed.
type stopSignalReader interface {
	ContainerStopSignal(ctx context.Context, name string) (string, error)
}

// stopDetail is stopSummary with the reason and the planned fix. probe false leaves the container alone.
func (rt *Router) stopDetail(ctx context.Context, svc store.DesiredService, probe bool) (appStopsResource, error) {
	res, err := rt.stopSummary(ctx, svc)
	if err != nil || !probe || res.State != cleanstop.StateForced {
		return res, err
	}
	process, signal := rt.mainProcess(ctx, svc)
	ex := cleanstop.Explain(cleanstop.Facts{
		Entrypoint: svc.Entrypoint, Command: svc.Command, Process: process, StopSignal: signal,
		InitOn:    svc.Runtime != nil && svc.Runtime.Init != nil && *svc.Runtime.Init,
		InitTried: rt.initWasPutBack(ctx, svc.Name), LastWait: res.WaitSeconds,
		Wait: effectiveStopWait(svc.Runtime), MaxWait: spec.CurrentRuntimeBounds().StopTimeoutMax,
		WaitFactor: rt.stopSettingInt(ctx, runtimesettings.KeyCleanStopWaitFactor),
	})
	res.Reason, res.Explanation, res.Fix, res.ExecLine = ex.Reason, ex.Text, ex.Fix, secretmask.Mask(ex.ExecLine)
	res.Revision = runtimeRevision(svc.Runtime)
	return res, nil
}

// mainProcess reads PID 1 of the running container, unknown unless exec is enabled for the app, and its stop signal.
func (rt *Router) mainProcess(ctx context.Context, svc store.DesiredService) (cleanstop.Process, int) {
	if rt.execRuntime == nil {
		return cleanstop.Process{}, 0
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		return cleanstop.Process{}, 0
	}
	ctx, cancel := context.WithTimeout(ctx, envDurationOr(envDiagnoseProbeBudget, defaultProbeBudget))
	defer cancel()
	signal := 0
	if reader, ok := runtime.(stopSignalReader); ok {
		if name, err := reader.ContainerStopSignal(ctx, stopContainerName(svc)); err == nil {
			signal = cleanstop.SignalNumber(name)
		}
	}
	state, err := runtime.InspectByName(ctx, stopContainerName(svc))
	if !svc.ExecEnabled || err != nil || state == nil || !state.Running {
		return cleanstop.Process{}, signal
	}
	read := func(path string) string {
		out, err := runtime.Exec(ctx, state.ID, []string{"cat", path})
		if err != nil {
			return ""
		}
		defer func() { _ = out.Close() }()
		b, _ := io.ReadAll(io.LimitReader(out, stopProcFileMaxByte))
		return string(b)
	}
	return cleanstop.ParseProcess(read("/proc/1/cmdline"), read("/proc/1/status")), signal
}

func stopContainerName(svc store.DesiredService) string {
	return application.ContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce)
}

// forcedStopOf says whether this exit of container was a forced stop. An older one must not hide a new memory kill.
func (rt *Router) forcedStopOf(ctx context.Context, app, container string, finished time.Time) bool {
	events := rt.appEvents()
	if events == nil || finished.IsZero() {
		return false
	}
	stops, err := cleanstop.Recent(ctx, events, app, stopLookback)
	if err != nil {
		rt.logger.Warn("api: read stops failed", slog.String("name", app), slog.String("error", err.Error()))
		return false
	}
	return slices.ContainsFunc(stops, func(s cleanstop.Stop) bool {
		return s.Forced && s.Container == container && s.At.Sub(finished).Abs() <= stopExitSkew
	})
}

// handleGetAppStops shows how the app's recent stops ended and why.
func (rt *Router) handleGetAppStops(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		rt.writeStopsLoadError(w, r, name, err)
		return
	}
	// A running check restarts the container, so nothing is executed in it meanwhile.
	check := rt.stopFixes.get(name)
	res, err := rt.stopDetail(r.Context(), *svc, check == nil || check.Status != stopCheckRunning)
	if err != nil {
		rt.internalError(w, "api: read stops failed", err, slog.String("name", name))
		return
	}
	// The exec line quotes the start command, which may hold what only an editor should read.
	if res.ExecLine != "" {
		access, aerr := rt.resolveCallerAccess(r)
		if aerr != nil || !access.can(AbilityWriteSensitive, name) {
			res.ExecLine = ""
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) writeStopsLoadError(w http.ResponseWriter, r *http.Request, name string, err error) {
	if errors.Is(err, store.ErrServiceNotFound) {
		rt.writeAppNotFound(r.Context(), w, name)
		return
	}
	rt.internalError(w, "api: read stops failed", err, slog.String("name", name))
}

// handleListStops shows how the recent stops of every app the caller may read ended.
func (rt *Router) handleListStops(w http.ResponseWriter, r *http.Request) {
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: list stops: visibility failed", err)
		return
	}
	apps, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: list stops failed", err)
		return
	}
	out := appStopsList{Items: []appStopsResource{}}
	for _, svc := range apps {
		if store.IsCanaryService(svc.Name) || !canSee(svc.Name) {
			continue
		}
		res, err := rt.stopSummary(r.Context(), svc)
		if err != nil {
			rt.internalError(w, "api: list stops failed", err, slog.String("name", svc.Name))
			return
		}
		out.Items = append(out.Items, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleFixAppStops handles POST /api/v1/apps/{name}/stops/fix: save the planned runtime option, restart once and
// measure the next stop. The old value comes back when the app is still killed.
func (rt *Router) handleFixAppStops(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	agent, err := rt.callerAgentToken(r)
	if err != nil {
		rt.internalError(w, "api: fix stops: resolve caller failed", err)
		return
	}
	if agent != nil {
		writeError(w, http.StatusForbidden, "agent tokens cannot change how an app stops, ask a person to run the fix")
		return
	}
	var req appStopsFixRequest
	if !decodeReqLimit(w, r, &req, stopFixBodyLimit) {
		return
	}
	// Every refusal comes before the save, since a later recreate would release a saved value on its own.
	if rt.refuseIfEmergencyLocked(w, r) || rt.refuseRestart(w, r, name) || rt.refuseIfProtectedEnvironment(w, r, name, "change the runtime options and deploy, so the change is approved") {
		return
	}
	if !rt.stopFixes.begin(name) {
		writeError(w, http.StatusConflict, "a fix and check of this app is already running")
		return
	}
	job, ok := rt.saveStopFix(w, r, name, req)
	if !ok {
		rt.stopFixes.drop(name)
		return
	}
	rt.nudgeReconciler()
	res := appStopsResource{App: name, State: cleanstop.StateForced, Check: rt.stopFixes.get(name)}
	writeJSON(w, http.StatusAccepted, res)
	// The clone keeps the caller's credentials, which are checked again before each later step.
	go rt.checkStopFix(r.Clone(context.WithoutCancel(r.Context())), job)
}

type stopFixJob struct {
	app      string
	previous *spec.RuntimeOptions
	saved    *spec.RuntimeOptions
	// oldID is the container that was running before the save.
	oldID string
	field string
	// timeout covers the recreate, the held previous release and both waits.
	timeout time.Duration
}

// stopCheckDeadline is how long the next stop can take to arrive.
func (rt *Router) stopCheckDeadline(ctx context.Context, svc store.DesiredService, oldWait, newWait int) time.Duration {
	set := rt.runtimeSettings
	hold := max(set.Duration(ctx, runtimesettings.KeyDeployPreviousReleaseHold), set.Duration(ctx, runtimesettings.KeyDeployDrainTimeout))
	if svc.AutoRollbackOnCrashloop {
		hold = max(hold, set.Duration(ctx, runtimesettings.KeyDeployWatchWindow))
	}
	allowance := time.Duration(set.Int(ctx, runtimesettings.KeyDeployRolloutAllowanceSeconds)) * time.Second
	return allowance + hold + time.Duration(oldWait+newWait)*time.Second
}

// waitingChanges names the saved changes a restart would apply along with the fix. Runtime options are left
// out: the reconciler applies those on its own.
func (rt *Router) waitingChanges(ctx context.Context, svc store.DesiredService) (string, error) {
	res, err := rt.computePendingChanges(ctx, svc)
	if err != nil {
		return "", err
	}
	var names []string
	for _, c := range res.Changes {
		keys := slices.DeleteFunc(slices.Clone(c.Keys), func(k string) bool { return k == store.AppliedFieldRuntime })
		switch {
		case len(keys) > 0:
			names = append(names, c.Kind+" "+strings.Join(keys, ", "))
		case len(c.Keys) == 0:
			names = append(names, c.Kind)
		}
	}
	return strings.Join(names, "; "), nil
}

// saveStopFix saves the shown plan under the app lock, and only if it is still the plan.
func (rt *Router) saveStopFix(w http.ResponseWriter, r *http.Request, name string, req appStopsFixRequest) (stopFixJob, bool) {
	ctx := r.Context()
	defer lockAppName(name)()
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		rt.writeStopsLoadError(w, r, name, err)
		return stopFixJob{}, false
	}
	if on, _ := store.ResolveSelfHeal(svc.Health, rt.runtimeSettings.Bool(ctx, runtimesettings.KeyHealthSelfHeal)); !on {
		writeError(w, http.StatusConflict, "self-heal is off for this app, so the new setting would not be applied: turn it on, or change the runtime options and deploy")
		return stopFixJob{}, false
	}
	waiting, err := rt.waitingChanges(ctx, *svc)
	if err != nil {
		rt.internalError(w, "api: fix stops: read waiting changes failed", err, slog.String("name", name))
		return stopFixJob{}, false
	}
	if waiting != "" {
		writeError(w, http.StatusConflict, "saved changes are waiting and the fix would apply them too ("+waiting+"): restart or deploy the app first, then run the fix")
		return stopFixJob{}, false
	}
	plan, err := rt.stopDetail(ctx, *svc, true)
	if err != nil {
		rt.internalError(w, "api: fix stops: plan failed", err, slog.String("name", name))
		return stopFixJob{}, false
	}
	if plan.State == cleanstop.StateNotMeasured {
		writeError(w, http.StatusConflict, "stops of this app are not measured on this server, so a fix could not be checked")
		return stopFixJob{}, false
	}
	if plan.Fix == nil || req.Revision != plan.Revision || req.Field != plan.Fix.Field || req.To != plan.Fix.To {
		writeError(w, http.StatusPreconditionFailed, "the plan is not the one that was shown, look at it again")
		return stopFixJob{}, false
	}
	next := spec.RuntimeOptions{}
	if svc.Runtime != nil {
		next = *svc.Runtime
	}
	switch plan.Fix.Field {
	case cleanstop.FieldInit:
		on := true
		next.Init = &on
	case cleanstop.FieldStopTimeout:
		seconds, err := strconv.Atoi(plan.Fix.To)
		if err != nil {
			rt.internalError(w, "api: fix stops: bad plan", err, slog.String("name", name))
			return stopFixJob{}, false
		}
		next.StopTimeout = &seconds
	}
	if err := next.Validate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return stopFixJob{}, false
	}
	job := stopFixJob{app: name, previous: svc.Runtime, saved: &next, field: plan.Fix.Field}
	job.timeout = rt.stopCheckDeadline(ctx, *svc, effectiveStopWait(svc.Runtime), effectiveStopWait(&next))
	if rt.execRuntime != nil {
		if runtime, err := rt.execRuntime(svc.NodeID); err == nil {
			if state, err := runtime.InspectByName(ctx, stopContainerName(*svc)); err == nil && state != nil {
				job.oldID = state.ID
			}
		}
	}
	// Without the old container's id the recreate could not be told from it.
	if job.oldID == "" {
		writeError(w, http.StatusConflict, "the app's running container could not be read, so a fix could not be checked: try again when the app runs")
		return stopFixJob{}, false
	}
	upd, canSwap := rt.apps.(runtimeUpdater)
	if !canSwap {
		writeError(w, http.StatusNotImplemented, "runtime options are not available on this store")
		return stopFixJob{}, false
	}
	swapped, err := upd.UpdateServiceRuntimeIf(ctx, name, svc.Runtime, &next)
	if err != nil {
		rt.internalError(w, "api: fix stops: save failed", err, slog.String("name", name))
		return stopFixJob{}, false
	}
	if !swapped {
		writeError(w, http.StatusPreconditionFailed, "runtime options changed since you read them, read again and retry")
		return stopFixJob{}, false
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventConfigChange, Title: "Clean stop fix saved, the container is recreated", Keys: []string{plan.Fix.Field}})
	return job, true
}

// stopFixBlocked says why the caller may no longer act on app, "" when it may.
func (rt *Router) stopFixBlocked(ctx context.Context, r *http.Request, app string) string {
	if !rt.stillAuthorized(ctx, r, AbilityWriteSensitive, "app:"+app) {
		return "your rights on this app changed"
	}
	if rt.emergencyLockedNow(ctx) {
		return "deploys are locked by an emergency lock"
	}
	if p, err := rt.appLock(ctx, app); err != nil || p != nil {
		return "the app is protected or its protection could not be read"
	}
	if _, protected, err := rt.protectedEnvironmentOf(ctx, app); err != nil || protected {
		return "the app needs deploy approval or that could not be checked"
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil || svc.Suspended {
		return "the app was stopped or removed"
	}
	return ""
}

// waitForStop polls until ready or ctx ends.
func waitForStop(ctx context.Context, ready func() bool) bool {
	tick := time.NewTicker(stopCheckPoll)
	defer tick.Stop()
	for {
		if ready() {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
	}
}

// checkStopFix restarts once after the recreate, reads this run's own stop record and puts the old value back when
// the app was still killed.
func (rt *Router) checkStopFix(r *http.Request, job stopFixJob) {
	base := r.Context()
	ctx, cancel := context.WithTimeout(base, job.timeout)
	defer cancel()
	end := func(status, message string) { rt.stopFixes.set(job.app, stopCheck{Status: status, Message: message}) }

	// Restarting before the recreate would measure a container without the new setting.
	recreated := func() bool {
		svc, err := rt.apps.GetDesiredService(ctx, job.app)
		if err != nil || rt.execRuntime == nil {
			return false
		}
		runtime, err := rt.execRuntime(svc.NodeID)
		if err != nil {
			return false
		}
		state, err := runtime.InspectByName(ctx, stopContainerName(*svc))
		return err == nil && state != nil && state.Running && state.ID != job.oldID
	}
	if !waitForStop(ctx, recreated) {
		end(stopCheckKept, "The setting is saved, but the container was not recreated in time, so nothing was measured.")
		return
	}

	checked, restartedAt, refusal := rt.restartForStopCheck(ctx, r, job)
	if refusal != "" {
		end(stopCheckKept, "The setting is saved, but the app was not restarted to check it: "+refusal+".")
		return
	}

	var stop cleanstop.Stop
	measured := func() bool {
		events := rt.appEvents()
		if events == nil {
			return false
		}
		stops, err := cleanstop.Recent(ctx, events, job.app, stopLookback)
		if err != nil {
			return false
		}
		i := slices.IndexFunc(stops, func(s cleanstop.Stop) bool { return s.Container == checked && s.At.After(restartedAt) })
		if i >= 0 {
			stop = stops[i]
		}
		return i >= 0
	}
	if !waitForStop(ctx, measured) {
		end(stopCheckKept, "The setting is saved and the app was restarted, but the next stop was not seen in time.")
		return
	}
	if !stop.Forced {
		done := stopCheck{Status: stopCheckFixed, Message: "The app stopped cleanly."}
		if stop.Seconds >= 0 {
			done.Seconds = &stop.Seconds
			done.Message = "The app stopped cleanly in " + strconv.FormatFloat(stop.Seconds, 'f', 1, 64) + " s."
		}
		rt.stopFixes.set(job.app, done)
		return
	}
	rt.putStopFixBack(r, job)
}

// restartForStopCheck restarts app under its lock and returns the container whose stop answers the check.
func (rt *Router) restartForStopCheck(ctx context.Context, r *http.Request, job stopFixJob) (checked string, at time.Time, refusal string) {
	app := job.app
	defer lockAppName(app)()
	if why := rt.stopFixBlocked(ctx, r, app); why != "" {
		return "", at, why
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return "", at, "the app could not be read"
	}
	if waiting, err := rt.waitingChanges(ctx, *svc); err != nil || waiting != "" {
		return "", at, "other saved changes are waiting or could not be read"
	}
	at = time.Now()
	if err := rt.restartByRequest(r.WithContext(ctx), app); err != nil {
		rt.logger.Error("api: fix stops: restart failed", slog.String("name", app), slog.String("error", err.Error()))
		return "", at, "the restart failed"
	}
	rt.nudgeReconciler()
	return stopContainerName(*svc), at, ""
}

func (rt *Router) putStopFixBack(r *http.Request, job stopFixJob) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), stopPutBackTimeout)
	defer cancel()
	end := func(status, message string) { rt.stopFixes.set(job.app, stopCheck{Status: status, Message: message}) }
	const still = "The app was still killed. "
	defer lockAppName(job.app)()
	if why := rt.stopFixBlocked(ctx, r, job.app); why != "" {
		end(stopCheckKept, still+"The new value was kept: "+why+".")
		return
	}
	svc, err := rt.apps.GetDesiredService(ctx, job.app)
	upd, canSwap := rt.apps.(runtimeUpdater)
	if err != nil || !canSwap {
		end(stopCheckFailed, still+"The old value could not be put back.")
		return
	}
	if runtimeRevision(svc.Runtime) != runtimeRevision(job.saved) {
		end(stopCheckKept, still+"The runtime options were changed meanwhile, so nothing was put back.")
		return
	}
	swapped, err := upd.UpdateServiceRuntimeIf(ctx, job.app, svc.Runtime, job.previous)
	if err != nil || !swapped {
		end(stopCheckFailed, still+"The old value could not be put back.")
		return
	}
	rt.recordAppEvent(r.WithContext(ctx), store.AppEvent{AppName: job.app, Kind: store.AppEventConfigChange, Title: titleStopPutBack, Keys: []string{job.field}})
	rt.auditStopPutBack(ctx, r, job)
	rt.nudgeReconciler()
	end(stopCheckPutBack, still+"The old value was put back.")
}

// auditStopPutBack records the second change of a fix, which no request of its own made.
func (rt *Router) auditStopPutBack(ctx context.Context, r *http.Request, job stopFixJob) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Error("api: audit stop put back failed", slog.String("name", job.app), slog.String("error", err.Error()))
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r.WithContext(ctx))
	detail, _ := json.Marshal(map[string]string{"app": job.app, "field": job.field})
	err = rt.auditLog.SaveAuditEntry(ctx, store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityWriteSensitive,
		Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: auditStopFixPutBack, Detail: string(detail),
	})
	if err != nil {
		rt.logger.Error("api: audit stop put back failed", slog.String("name", job.app), slog.String("error", err.Error()))
	}
}
