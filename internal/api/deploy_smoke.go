package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/deploysmoke"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// States of a deploy's smoke checks next to passed, failed and skipped.
const (
	smokeStateOff     = "off"
	smokeStatePending = "pending"
	// smokeStateNone is a deploy that was never checked: it went live before
	// the checks did, another one replaced it first, or its watch was stopped.
	smokeStateNone = "none"
)

type smokeEffectiveResource struct {
	Attempts  int    `json:"attempts"`
	Timeout   string `json:"timeout"`
	Interval  string `json:"interval"`
	MaxChecks int    `json:"max_checks"`
}

type smokeChecksResource struct {
	Enabled bool               `json:"enabled"`
	Checks  []store.SmokeCheck `json:"checks"`
	// OnFailure is notify or rollback.
	OnFailure string `json:"on_failure"`
	// Attempts and Timeout are this app's overrides; null inherits.
	Attempts  *int                   `json:"attempts"`
	Timeout   *string                `json:"timeout"`
	Effective smokeEffectiveResource `json:"effective"`
}

type smokeChecksRequest struct {
	Enabled   bool               `json:"enabled"`
	Checks    []store.SmokeCheck `json:"checks"`
	OnFailure string             `json:"on_failure"`
	Attempts  *int               `json:"attempts"`
	Timeout   *string            `json:"timeout"`
}

type smokeRunResource struct {
	// Trigger is auto (after the cutover) or manual.
	Trigger    string              `json:"trigger"`
	Status     string              `json:"status"`
	Attempts   int                 `json:"attempts"`
	Message    string              `json:"message"`
	Results    []store.SmokeResult `json:"results"`
	FinishedAt time.Time           `json:"finished_at"`
}

type deploySmokeResource struct {
	DeployID string `json:"deploy_id"`
	// State is passed, failed, skipped, pending, off or none.
	State string             `json:"state"`
	Runs  []smokeRunResource `json:"runs"`
}

type smokeManualRunResource struct {
	// DeployID is the release that was asked, empty when it has no deploy record.
	DeployID string           `json:"deploy_id,omitempty"`
	Run      smokeRunResource `json:"run"`
}

func toSmokeRunResource(r store.DeploySmokeRun) smokeRunResource {
	if r.Results == nil {
		r.Results = []store.SmokeResult{}
	}
	return smokeRunResource{Trigger: r.Trigger, Status: r.Status, Attempts: r.Attempts, Message: r.Message, Results: r.Results, FinishedAt: r.FinishedAt}
}

func (rt *Router) toSmokeChecksResource(s store.DeploySmokeSettings) smokeChecksResource {
	attempts, timeout := deploysafety.ResolveSmoke(rt.deployGateDefaults, s)
	out := smokeChecksResource{
		Enabled: s.Enabled, Checks: s.Checks, OnFailure: s.OnFailure, Attempts: s.Attempts,
		Effective: smokeEffectiveResource{
			Attempts: attempts, Timeout: timeout.String(),
			Interval: rt.deployGateDefaults.WatchInterval.String(), MaxChecks: rt.deployGateDefaults.SmokeMaxChecks,
		},
	}
	if out.Checks == nil {
		out.Checks = []store.SmokeCheck{}
	}
	if s.Timeout != nil {
		v := s.Timeout.String()
		out.Timeout = &v
	}
	return out
}

func (req smokeChecksRequest) toStore(name string, maxChecks int) (store.DeploySmokeSettings, error) {
	s := store.DeploySmokeSettings{ServiceName: name, Enabled: req.Enabled, OnFailure: req.OnFailure, Attempts: req.Attempts}
	if s.OnFailure == "" {
		s.OnFailure = store.SmokeOnFailureNotify
	}
	var err error
	if s.Checks, err = deploysmoke.Normalize(req.Checks, maxChecks); err != nil {
		return s, err
	}
	if req.Timeout != nil {
		d, err := time.ParseDuration(*req.Timeout)
		if err != nil {
			return s, fmt.Errorf("timeout %q must be a duration such as 5s", *req.Timeout)
		}
		s.Timeout = &d
	}
	return s, deploysafety.ValidateSmoke(s)
}

func (rt *Router) loadSmokeSettings(w http.ResponseWriter, r *http.Request, name string) (store.DeploySmokeSettings, bool) {
	s, err := rt.deployGate.GetDeploySmokeSettings(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: smoke checks: load failed", err, slog.String("name", name))
		return s, false
	}
	return s, true
}

// handleGetSmokeChecks handles GET /api/v1/apps/{name}/smoke-checks: the
// paths checked after every deploy and what a failure does.
func (rt *Router) handleGetSmokeChecks(w http.ResponseWriter, r *http.Request) {
	if !rt.gateReady(w) {
		return
	}
	svc, ok := rt.loadAppForGate(w, r)
	if !ok {
		return
	}
	if s, ok := rt.loadSmokeSettings(w, r, svc.Name); ok {
		writeJSON(w, http.StatusOK, rt.toSmokeChecksResource(s))
	}
}

// handlePutSmokeChecks handles PUT /api/v1/apps/{name}/smoke-checks: replaces
// the app's smoke checks. They apply from the next deploy on.
func (rt *Router) handlePutSmokeChecks(w http.ResponseWriter, r *http.Request) {
	if !rt.gateReady(w) {
		return
	}
	svc, ok := rt.loadAppForGate(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[smokeChecksRequest](w, r, 1<<15)
	if !ok {
		return
	}
	settings, err := req.toStore(svc.Name, rt.deployGateDefaults.SmokeMaxChecks)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if settings.Enabled && svc.Port == 0 {
		writeError(w, http.StatusConflict, "this app has no port, so there is no path to check")
		return
	}
	if settings.Enabled && svc.RunsToCompletion() {
		writeError(w, http.StatusConflict, "this app runs once and exits, so there is nothing to check after a deploy")
		return
	}
	if err := rt.deployGate.SaveDeploySmokeSettings(r.Context(), settings); err != nil {
		rt.internalError(w, "api: smoke checks: save failed", err, slog.String("name", svc.Name))
		return
	}
	writeJSON(w, http.StatusOK, rt.toSmokeChecksResource(settings))
}

// handleGetDeploySmoke handles GET /api/v1/apps/{name}/deploys/{deployId}/smoke:
// what the smoke checks of one deploy found. "latest" works as the id.
func (rt *Router) handleGetDeploySmoke(w http.ResponseWriter, r *http.Request) {
	if !rt.gateReady(w) {
		return
	}
	if r.PathValue("deployId") == "latest" && !rt.resolveLatestDeployID(w, r) {
		return
	}
	attempt, ok := rt.loadAppAttempt(w, r)
	if !ok {
		return
	}
	runs, err := rt.deployGate.ListSmokeRuns(r.Context(), attempt.ID)
	if err != nil {
		rt.internalError(w, "api: smoke checks: list runs failed", err, slog.String("deploy_id", attempt.ID))
		return
	}
	out := deploySmokeResource{DeployID: attempt.ID, Runs: make([]smokeRunResource, 0, len(runs))}
	for _, run := range runs {
		out.Runs = append(out.Runs, toSmokeRunResource(run))
		if run.Trigger == store.SmokeTriggerAuto {
			out.State = run.Status
		}
	}
	if out.State == "" {
		if out.State, err = rt.unjudgedSmokeState(r.Context(), attempt); err != nil {
			rt.internalError(w, "api: smoke checks: resolve state failed", err, slog.String("deploy_id", attempt.ID))
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// unjudgedSmokeState tells a deploy that will still be checked from one that
// never will, with the same rules the watcher uses.
func (rt *Router) unjudgedSmokeState(ctx context.Context, attempt *store.DeployAttempt) (string, error) {
	settings, err := rt.deployGate.GetDeploySmokeSettings(ctx, attempt.ServiceName)
	if err != nil {
		return "", err
	}
	if !settings.Enabled {
		return smokeStateOff, nil
	}
	live := attempt.Status == store.DeployAttemptStatusRunning || attempt.Status == store.DeployAttemptStatusSucceeded
	if !live || rt.attemptSuperseded(ctx, *attempt) {
		return smokeStateNone, nil
	}
	events, err := rt.deployGate.ListGateEvents(ctx, attempt.ID)
	if err != nil {
		return "", err
	}
	if deploysafety.WatchStopped(events) {
		return smokeStateNone, nil
	}
	for _, e := range events {
		if e.Phase != deploysafety.PhaseCutover || e.Status != deploysafety.StatusPassed {
			continue
		}
		if !settings.UpdatedAt.Before(e.At) || time.Since(e.At) > deploysafety.MaxOverrideWindow {
			return smokeStateNone, nil
		}
		break
	}
	return smokeStatePending, nil
}

// handleRunSmokeChecks handles POST /api/v1/apps/{name}/smoke-checks/run:
// asks the running app every path once. It never rolls anything back.
func (rt *Router) handleRunSmokeChecks(w http.ResponseWriter, r *http.Request) {
	if !rt.gateReady(w) {
		return
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "smoke checks cannot reach apps on this control plane")
		return
	}
	svc, ok := rt.loadAppForGate(w, r)
	if !ok {
		return
	}
	settings, ok := rt.loadSmokeSettings(w, r, svc.Name)
	if !ok {
		return
	}
	if len(settings.Checks) == 0 {
		writeError(w, http.StatusConflict, "this app has no smoke checks yet, add a path first")
		return
	}
	attempt, err := rt.servingAttempt(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: smoke checks: find the live deploy failed", err, slog.String("name", svc.Name))
		return
	}
	_, timeout := deploysafety.ResolveSmoke(rt.deployGateDefaults, settings)
	runner := deploysmoke.Runner{Runtime: rt.execRuntime, Paths: rt.meshPaths, LocalNodeID: rt.localNodeID}
	report := runner.Run(r.Context(), *svc, settings.Checks, timeout, "")
	run := store.DeploySmokeRun{
		ServiceName: svc.Name, Trigger: store.SmokeTriggerManual, Status: report.Status, Attempts: 1,
		Message: report.Message, Results: report.Results, FinishedAt: time.Now(),
	}
	out := smokeManualRunResource{Run: toSmokeRunResource(run)}
	if attempt != nil {
		run.DeployAttemptID, out.DeployID = attempt.ID, attempt.ID
		if _, err := rt.deployGate.RecordSmokeRun(r.Context(), run); err != nil {
			rt.internalError(w, "api: smoke checks: record run failed", err, slog.String("deploy_id", attempt.ID))
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// servingAttempt is the newest succeeded deploy of the image svc runs, nil
// when there is none to file a result under.
func (rt *Router) servingAttempt(ctx context.Context, svc *store.DesiredService) (*store.DeployAttempt, error) {
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
	if err != nil {
		return nil, err
	}
	for i := range attempts {
		if attempts[i].Status == store.DeployAttemptStatusSucceeded && docker.SameImageRef(attempts[i].Image, svc.Image) {
			return &attempts[i], nil
		}
	}
	return nil, nil
}
