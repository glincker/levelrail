package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/resourceadvisor"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	advisorAutoInterval    = time.Minute
	advisorAutoActor       = "system:advisor"
	advisorAutoAuditAction = "advisor.auto_apply"
	advisorDimensionMemory = "memory"
	advisorDimensionCPU    = "cpu"
	advisorMiB             = int64(1 << 20)
	advisorNanoPerMilli    = int64(1_000_000)
	// advisorAutoNotLive marks a saved change that never reached the container and awaits its restore.
	advisorAutoNotLive = "the change could not be applied to the running app"
)

type advisorAutoStore interface {
	GetAdvisorAutoApply(ctx context.Context, appName string) (store.AdvisorAutoApply, error)
	ListAdvisorAutoApply(ctx context.Context) ([]store.AdvisorAutoApply, error)
	SaveAdvisorAutoApply(ctx context.Context, a store.AdvisorAutoApply) error
	SetAdvisorAutoApplyOptOut(ctx context.Context, appName string, optOut bool) error
}

func (rt *Router) advisorAutoStore() advisorAutoStore {
	// ref: 19387d5804cf
	if s, ok := rt.apps.(advisorAutoStore); ok {
		return s
	}
	return nil
}

func (rt *Router) advisorAutoEnabled(ctx context.Context) bool {
	return rt.runtimeSettings != nil && featureOn(experimental.ResourceAdvisor) && rt.runtimeSettings.Bool(ctx, runtimesettings.KeyAdvisorAutoApply)
}

func (rt *Router) advisorAutoPolicy(ctx context.Context) (resourceadvisor.AutoPolicy, time.Duration) {
	s := rt.runtimeSettings
	limit := func(k string) int64 { return int64(s.Limit(ctx, k)) }
	return resourceadvisor.AutoPolicy{
		MinMemoryBytes: limit(runtimesettings.KeyAdvisorAutoMinMemoryMB) * advisorMiB,
		MaxMemoryBytes: limit(runtimesettings.KeyAdvisorAutoMaxMemoryMB) * advisorMiB,
		MinNanoCPUs:    limit(runtimesettings.KeyAdvisorAutoMinCPUMillis) * advisorNanoPerMilli,
		MaxNanoCPUs:    limit(runtimesettings.KeyAdvisorAutoMaxCPUMillis) * advisorNanoPerMilli,
		MaxStepPercent: int(limit(runtimesettings.KeyAdvisorAutoMaxStep)),
		MinData:        time.Duration(limit(runtimesettings.KeyAdvisorAutoMinData)) * time.Hour,
		Cooldown:       time.Duration(limit(runtimesettings.KeyAdvisorAutoCooldown)) * time.Hour,
	}, time.Duration(limit(runtimesettings.KeyAdvisorAutoVerify)) * time.Minute
}

// StartAdvisorAutoApply ticks until ctx is done; a tick does nothing while the setting is off
// and no earlier change still awaits its health check.
func (rt *Router) StartAdvisorAutoApply(ctx context.Context) {
	footprint.Schedule(ctx, "resource advisor auto apply", advisorAutoInterval, rt.logger, func(ctx context.Context) error {
		now := time.Now()
		return errors.Join(rt.squeezeRevertOnOOM(ctx, now), rt.advisorAutoTick(ctx, now))
	})
}

// advisorAutoTick verifies the change in flight, or else makes at most one new one.
func (rt *Router) advisorAutoTick(ctx context.Context, now time.Time) error {
	s := rt.advisorAutoStore()
	if s == nil || rt.runtimeSettings == nil {
		return nil
	}
	rows, err := s.ListAdvisorAutoApply(ctx)
	if err != nil {
		return err
	}
	states := map[string]store.AdvisorAutoApply{}
	for _, row := range rows {
		if row.Status == store.AdvisorAutoVerifying {
			return rt.advisorAutoVerify(ctx, s, row, now)
		}
		states[row.AppName] = row
	}
	if !rt.advisorAutoEnabled(ctx) {
		return nil
	}
	findings, err := rt.advisorFindings(ctx)
	if err != nil {
		return err
	}
	hidden := map[string]store.AdvisorFindingState{}
	if fs := rt.advisorStore(); fs != nil {
		if hidden, err = fs.ListAdvisorFindingStates(ctx); err != nil {
			return err
		}
	}
	policy, verify := rt.advisorAutoPolicy(ctx)
	th := rt.advisorThresholds()
	for _, f := range findings {
		if st, ok := hidden[f.ID]; ok && st.Hides(now) {
			continue
		}
		plan, why := resourceadvisor.PlanAuto(f, policy, th)
		if why != "" {
			continue
		}
		state := states[f.Resource.Name]
		state.AppName = f.Resource.Name
		svc, ok, err := rt.advisorAutoEligible(ctx, state, policy.Cooldown, now)
		if err != nil {
			rt.logger.Warn("resource advisor: auto apply check", slog.String("app", state.AppName), slog.String("error", err.Error()))
			continue
		}
		if !ok || advisorMemoryHeld(svc, plan.Action.Type) {
			continue
		}
		before := advisorLimitsOf(svc)
		after, err := withAction(before, plan.Action)
		if errors.Is(err, errAdvisorStale) {
			continue
		}
		return rt.advisorAutoApply(ctx, s, svc, state, plan.Action, before, after, verify, policy.Cooldown, now)
	}
	return nil
}

func advisorLimitsOf(svc store.DesiredService) advisorSettings {
	var out advisorSettings
	if svc.Resources != nil {
		out.MemoryBytes, out.NanoCPUs = svc.Resources.MemoryBytes, svc.Resources.NanoCPUs
	}
	return out
}

// advisorAutoEligible applies the gates; only a healthy app is changed, so a later failure is attributable.
func (rt *Router) advisorAutoEligible(ctx context.Context, state store.AdvisorAutoApply, cooldown time.Duration, now time.Time) (store.DesiredService, bool, error) {
	svc, err := rt.apps.GetDesiredService(ctx, state.AppName)
	if err != nil {
		return store.DesiredService{}, false, err
	}
	if why := rt.appProtectedReason(ctx, svc.Name); why != "" {
		rt.logger.Info("api: resource advisor: automatic change skipped", slog.String("name", svc.Name), slog.String("why", why))
		return *svc, false, nil
	}
	gate := resourceadvisor.AutoGate{OptOut: state.OptOut, LastAppliedAt: state.AppliedAt, BackoffUntil: state.BackoffUntil}
	frozen, reason, err := rt.freezeCheck(ctx, svc.Name)
	if err != nil {
		return *svc, false, err
	}
	if frozen {
		gate.FreezeReason = "active " + reason
	}
	if rt.imageAutoUpdates != nil {
		u, err := rt.imageAutoUpdates.GetImageAutoUpdate(ctx, svc.Name)
		if err != nil {
			return *svc, false, fmt.Errorf("read update window: %w", err)
		}
		gate.OutsideWindow = !inUpdateWindow(u.WindowCron, u.WindowMinutes, now)
	}
	if gate.Blocked(now, cooldown) != "" || svc.Suspended || rt.hasRunningDeployAttempt(ctx, svc.Name) {
		return *svc, false, nil
	}
	if svc.EnvironmentID != "" {
		env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
		if err != nil && !errors.Is(err, store.ErrEnvironmentNotFound) {
			return *svc, false, fmt.Errorf("read environment: %w", err)
		}
		if err == nil && rt.deployNeedsApproval(ctx, env) {
			return *svc, false, nil
		}
	}
	bucket, err := rt.advisorAutoHealth(ctx, *svc)
	if err != nil {
		return *svc, false, err
	}
	return *svc, bucket == appBucketRunning, nil
}

func (rt *Router) advisorAutoHealth(ctx context.Context, svc store.DesiredService) (string, error) {
	buckets, err := rt.appStatusBuckets(ctx, []store.DesiredService{svc})
	if err != nil {
		return "", fmt.Errorf("read app health: %w", err)
	}
	return buckets[svc.Name], nil
}

// advisorAutoApply records the intent before writing, so a restart in between is still verified.
func (rt *Router) advisorAutoApply(ctx context.Context, s advisorAutoStore, svc store.DesiredService, state store.AdvisorAutoApply,
	a resourceadvisor.Action, before, after advisorSettings, verify, cooldown time.Duration, now time.Time,
) error {
	state.Status, state.Dimension, state.Before, state.After = store.AdvisorAutoVerifying, advisorDimensionMemory, before.MemoryBytes, after.MemoryBytes
	if a.Type == resourceadvisor.ActionSetCPULimit {
		state.Dimension, state.Before, state.After = advisorDimensionCPU, before.NanoCPUs, after.NanoCPUs
	}
	state.AppliedAt, state.VerifyUntil, state.BackoffUntil, state.Message = now, now.Add(verify), time.Time{}, ""
	state.Attempts = 0
	if err := s.SaveAdvisorAutoApply(ctx, state); err != nil {
		return err
	}
	desired, live, err := rt.saveAdvisorLimits(ctx, svc, state.Dimension, state.Before, state.After)
	if errors.Is(err, errAdvisorStale) {
		state.Status, state.Message = store.AdvisorAutoSuperseded, "the limit was changed before it could be applied"
		return s.SaveAdvisorAutoApply(ctx, state)
	}
	if err != nil {
		state.Status, state.Message = store.AdvisorAutoFailed, "the change could not be saved"
		state.Failures++
		state.BackoffUntil = now.Add(resourceadvisor.AutoBackoff(cooldown, state.Failures))
		rt.advisorAutoRecord(ctx, svc, svc, state, http.StatusInternalServerError)
		return errors.Join(fmt.Errorf("resource advisor: auto apply %q: %w", svc.Name, err), s.SaveAdvisorAutoApply(ctx, state))
	}
	rt.advisor.invalidate()
	rt.advisorAutoRecord(ctx, svc, desired, state, http.StatusOK)
	if live {
		return nil
	}
	state.Message = advisorAutoNotLive
	if err := s.SaveAdvisorAutoApply(ctx, state); err != nil {
		return err
	}
	return rt.advisorAutoRestore(ctx, s, desired, state, store.AdvisorAutoFailed, advisorAutoNotLive+"; the previous limit was restored", cooldown, now)
}

// advisorAutoVerify settles the change in flight. Errors are retried a bounded
// number of times, so one stuck app cannot hold back every other one.
func (rt *Router) advisorAutoVerify(ctx context.Context, s advisorAutoStore, state store.AdvisorAutoApply, now time.Time) error {
	err := rt.advisorAutoCheck(ctx, s, state, now)
	if err == nil {
		return nil
	}
	state.Attempts++
	if state.Attempts >= rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAdvisorAutoMaxRetries) {
		policy, _ := rt.advisorAutoPolicy(ctx)
		state.Status, state.Message = store.AdvisorAutoFailed, "the health check or revert kept failing; check the limit by hand"
		state.Failures++
		state.BackoffUntil = now.Add(resourceadvisor.AutoBackoff(policy.Cooldown, state.Failures))
		app := store.DesiredService{Name: state.AppName}
		rt.advisorAutoRecord(ctx, app, app, state, http.StatusInternalServerError)
	}
	return errors.Join(err, s.SaveAdvisorAutoApply(ctx, state))
}

// advisorAutoCheck keeps, reverts or abandons the change. A change is only kept on
// health and telemetry newer than it; a revert ignores freezes and windows.
func (rt *Router) advisorAutoCheck(ctx context.Context, s advisorAutoStore, state store.AdvisorAutoApply, now time.Time) error {
	end := func(status, message string) error {
		state.Status, state.Message = status, message
		return s.SaveAdvisorAutoApply(ctx, state)
	}
	svc, err := rt.apps.GetDesiredService(ctx, state.AppName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return end(store.AdvisorAutoSuperseded, "the app no longer exists")
	}
	if err != nil {
		return err
	}
	current := advisorLimitsOf(*svc)
	if *advisorLimit(&current, state.Dimension) != state.After || svc.Suspended {
		return end(store.AdvisorAutoSuperseded, "the app was changed or stopped before the health check ended")
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
	if err != nil {
		return fmt.Errorf("resource advisor: list deploys of %q: %w", svc.Name, err)
	}
	for _, a := range attempts {
		if a.StartedAt.After(state.AppliedAt) {
			return end(store.AdvisorAutoSuperseded, "a deploy started before the health check ended")
		}
	}
	policy, _ := rt.advisorAutoPolicy(ctx)
	if state.Message == advisorAutoNotLive {
		return rt.advisorAutoRestore(ctx, s, *svc, state, store.AdvisorAutoFailed, advisorAutoNotLive+"; the previous limit was restored", policy.Cooldown, now)
	}
	bucket, err := rt.advisorAutoHealth(ctx, *svc)
	if err != nil {
		return err
	}
	observed, err := rt.advisorAutoObserved(ctx, svc.Name, state.AppliedAt)
	if err != nil {
		return err
	}
	oom, measured := rt.advisorAutoTelemetry(ctx, state, now)
	due := !now.Before(state.VerifyUntil)
	switch {
	case oom:
		return rt.advisorAutoRestore(ctx, s, *svc, state, store.AdvisorAutoReverted, "the app ran out of memory after the change", policy.Cooldown, now)
	case observed && (bucket == appBucketFailing || (due && bucket != appBucketRunning)):
		return rt.advisorAutoRestore(ctx, s, *svc, state, store.AdvisorAutoReverted, "the app was not healthy after the change", policy.Cooldown, now)
	case !due:
		return nil
	case observed && measured:
		state.Failures = 0
		return end(store.AdvisorAutoApplied, "")
	case now.Before(state.VerifyUntil.Add(state.VerifyUntil.Sub(state.AppliedAt))):
		return nil
	}
	return end(store.AdvisorAutoInconclusive, "no fresh health and usage data arrived, so the change could not be checked")
}

// advisorAutoObserved reports whether the reconciler recorded readiness after since.
func (rt *Router) advisorAutoObserved(ctx context.Context, name string, since time.Time) (bool, error) {
	controller := applicationControllerName(name)
	conds, err := rt.deploys.GetConditionsForControllers(ctx, []string{controller})
	if err != nil {
		return false, fmt.Errorf("resource advisor: read conditions of %q: %w", name, err)
	}
	for _, c := range conds[controller] {
		if c.Type == reconcile.ConditionTypeReady && c.LastTransitionTime.After(since) {
			return true, nil
		}
	}
	return false, nil
}

// advisorAutoTelemetry reports an OOM since the change, and whether usage and logs could both be read.
func (rt *Router) advisorAutoTelemetry(ctx context.Context, state store.AdvisorAutoApply, now time.Time) (oom, measured bool) {
	if rt.telemetry == nil {
		return false, false
	}
	id := resourceIDForApp(state.AppName)
	metric := "memory_usage_bytes"
	if state.Dimension == advisorDimensionCPU {
		metric = "cpu_percent"
	}
	samples, err := rt.telemetry.QueryMetrics(ctx, id, metric, state.AppliedAt, now)
	measured = err == nil && len(samples) > 0
	for _, pattern := range diagnose.OOMLogPatterns {
		entries, qerr := rt.telemetry.QueryLogs(ctx, id, state.AppliedAt, now, telemetry.QuoteLogPhrase(pattern))
		oom = oom || len(entries) > 0
		err = errors.Join(err, qerr)
	}
	if err != nil {
		rt.logger.Warn("resource advisor: read telemetry", slog.String("app", state.AppName), slog.String("error", err.Error()))
		measured = false
	}
	return oom, measured
}

// advisorAutoRestore puts the previous limit back. Under an emergency lock nothing
// is written and the row stays in flight until the lock lifts.
func (rt *Router) advisorAutoRestore(ctx context.Context, s advisorAutoStore, svc store.DesiredService, state store.AdvisorAutoApply,
	status, message string, cooldown time.Duration, now time.Time,
) error {
	if rt.emergencyLockedNow(ctx) {
		return nil
	}
	desired, _, err := rt.saveAdvisorLimits(ctx, svc, state.Dimension, state.After, state.Before)
	if errors.Is(err, errAdvisorStale) {
		state.Status, state.Message = store.AdvisorAutoSuperseded, "the limit was changed before it could be restored"
		return s.SaveAdvisorAutoApply(ctx, state)
	}
	if err != nil {
		return fmt.Errorf("resource advisor: revert %q: %w", svc.Name, err)
	}
	state.Status, state.Message = status, message
	state.Failures++
	state.BackoffUntil = now.Add(resourceadvisor.AutoBackoff(cooldown, state.Failures))
	rt.advisor.invalidate()
	rt.advisorAutoRecord(ctx, svc, desired, state, http.StatusOK)
	return s.SaveAdvisorAutoApply(ctx, state)
}

// advisorAutoRecord writes the app event and audit row; failures are logged, the change already happened.
func (rt *Router) advisorAutoRecord(ctx context.Context, old, next store.DesiredService, state store.AdvisorAutoApply, status int) {
	title := "Resource advisor changed the " + state.Dimension + " limit"
	switch state.Status {
	case store.AdvisorAutoReverted:
		title = "Resource advisor reverted the " + state.Dimension + " limit"
	case store.AdvisorAutoFailed:
		title = "Resource advisor could not change the " + state.Dimension + " limit"
	}
	if events := rt.appEvents(); events != nil {
		ev, ok := configChangeEvent(old.Name, old, next)
		if !ok {
			ev = store.AppEvent{AppName: old.Name, Kind: store.AppEventConfigChange}
		}
		ev.Title, ev.Actor = title, advisorAutoActor
		if err := events.AddAppEvent(ctx, ev); err != nil {
			rt.logger.Error("resource advisor: record app event", slog.String("app", old.Name), slog.String("error", err.Error()))
		}
	}
	rt.logger.Info("resource advisor: "+title, slog.String("app", old.Name), slog.Int64("before", state.Before), slog.Int64("after", state.After))
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err == nil {
		detail, _ := json.Marshal(map[string]any{"status": state.Status, "dimension": state.Dimension, "before": state.Before, "after": state.After})
		err = rt.auditLog.SaveAuditEntry(ctx, store.AuditEntry{
			ID: id, ActorType: "system", ActorID: advisorAutoActor, ActorName: "resource advisor", Ability: AbilityWrite,
			Method: auditMethodEvent, Path: "/api/v1/resource-advisor/apps/" + old.Name + "/auto-apply", StatusCode: status,
			Action: advisorAutoAuditAction, Detail: string(detail), ClientKind: "system", CreatedAt: store.FormatAuditTime(time.Now()),
		})
	}
	if err != nil {
		rt.logger.Error("resource advisor: save audit entry", slog.String("app", old.Name), slog.String("error", err.Error()))
	}
}

type advisorAutoResource struct {
	App          string `json:"app"`
	Enabled      bool   `json:"enabled"`
	OptOut       bool   `json:"opt_out"`
	Status       string `json:"status,omitempty"`
	Dimension    string `json:"dimension,omitempty"`
	Before       int64  `json:"before,omitempty"`
	After        int64  `json:"after,omitempty"`
	AppliedAt    string `json:"applied_at,omitempty"`
	BackoffUntil string `json:"backoff_until,omitempty"`
	Failures     int    `json:"failures,omitempty"`
	Message      string `json:"message,omitempty"`
}

type advisorAutoRequest struct {
	OptOut *bool `json:"opt_out"`
}

// handleResourceAdvisorAuto serves GET and PUT .../resource-advisor/apps/{name}/auto-apply.
func (rt *Router) handleResourceAdvisorAuto(w http.ResponseWriter, r *http.Request) {
	s := rt.advisorAutoStore()
	if s == nil {
		writeError(w, http.StatusNotImplemented, "advisor state storage is not configured")
		return
	}
	ref := resourceadvisor.Ref{Kind: resourceadvisor.ResourceApp, Name: r.PathValue("name")}
	access, err := rt.advisorAccessFor(r)
	if err != nil {
		rt.internalError(w, "api: resource advisor access", err)
		return
	}
	if !access.canRead(ref) {
		writeError(w, http.StatusNotFound, ref.String()+" not found")
		return
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), ref.Name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, ref.String()+" not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: resource advisor app", err)
		return
	}
	if r.Method == http.MethodPut {
		if !access.canWrite(ref, AbilityWrite) {
			writeError(w, http.StatusForbidden, "you cannot change "+ref.String())
			return
		}
		var req advisorAutoRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OptOut == nil {
			writeError(w, http.StatusBadRequest, "opt_out must be true or false")
			return
		}
		if err := s.SetAdvisorAutoApplyOptOut(r.Context(), ref.Name, *req.OptOut); err != nil {
			rt.internalError(w, "api: resource advisor opt out", err)
			return
		}
	}
	a, err := s.GetAdvisorAutoApply(r.Context(), ref.Name)
	if err != nil {
		rt.internalError(w, "api: resource advisor auto state", err)
		return
	}
	stamp := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, advisorAutoResource{
		App: ref.Name, Enabled: rt.advisorAutoEnabled(r.Context()), OptOut: a.OptOut, Status: a.Status, Dimension: a.Dimension,
		Before: a.Before, After: a.After, AppliedAt: stamp(a.AppliedAt), BackoffUntil: stamp(a.BackoffUntil), Failures: a.Failures, Message: a.Message,
	})
}
