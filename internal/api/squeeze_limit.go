package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/squeeze"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	squeezeRefusedCode       = "squeeze_limit_refused"
	squeezeRevertAuditAction = "squeeze.limit_auto_revert"
	squeezeActor             = "system:squeeze"
	squeezeRestartScan       = 200
)

type squeezeLimitStore interface {
	GetSqueezeLimit(ctx context.Context, appName string) (store.SqueezeLimit, bool, error)
	ListSqueezeLimits(ctx context.Context) ([]store.SqueezeLimit, error)
	SaveSqueezeLimit(ctx context.Context, l store.SqueezeLimit) error
	DeleteSqueezeLimit(ctx context.Context, appName string) error
}

func (rt *Router) squeezeLimitStore() squeezeLimitStore {
	// ref: 9b686742fe8e
	if s, ok := rt.apps.(squeezeLimitStore); ok {
		return s
	}
	return nil
}

// squeezeRefusal is an apply or revert the caller cannot make now.
type squeezeRefusal string

func (e squeezeRefusal) Error() string { return string(e) }

type squeezeLimitResource struct {
	App                 string `json:"app"`
	PreviousMemoryBytes int64  `json:"previous_memory_bytes"`
	MemoryBytes         int64  `json:"memory_bytes"`
	AppliedLive         bool   `json:"applied_live"`
}

type squeezeLimitRequest struct {
	MarginPercent *int `json:"margin_percent,omitempty"`
}

// handleApplySqueezeLimit serves POST /api/v1/apps/{name}/reclaim-limit.
func (rt *Router) handleApplySqueezeLimit(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	policy := squeeze.LimitPolicyFromEnv(nil)
	var req squeezeLimitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if m := req.MarginPercent; m != nil {
		if *m < 0 || *m > squeeze.MaxMarginPercent {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("margin_percent must be between 0 and %d", squeeze.MaxMarginPercent))
			return
		}
		policy.MarginPercent = *m
	}
	if rt.refuseSqueezeLimitChange(w, r, name) {
		return
	}
	now := time.Now()
	report, err := rt.squeezeReportFor(r.Context(), func(n string) bool { return n == name }, now)
	if err != nil {
		rt.internalError(w, "api: squeeze limit: read report", err, slog.String("name", name))
		return
	}
	figure, err := squeezeFigure(report, name)
	if err != nil {
		rt.writeSqueezeLimitError(w, name, err)
		return
	}
	defer lockAppName(name)()
	res, old, next, err := rt.applySqueezeLimit(r.Context(), name, figure, policy, now)
	if err != nil {
		rt.writeSqueezeLimitError(w, name, err)
		return
	}
	for _, ev := range updateEvents(name, old, next) {
		rt.recordAppEvent(r, ev)
	}
	writeJSON(w, http.StatusOK, res)
}

// handleRevertSqueezeLimit serves DELETE /api/v1/apps/{name}/reclaim-limit.
func (rt *Router) handleRevertSqueezeLimit(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseSqueezeLimitChange(w, r, name) {
		return
	}
	defer lockAppName(name)()
	res, old, next, err := rt.revertSqueezeLimit(r.Context(), name)
	if err != nil {
		rt.writeSqueezeLimitError(w, name, err)
		return
	}
	for _, ev := range updateEvents(name, old, next) {
		rt.recordAppEvent(r, ev)
	}
	writeJSON(w, http.StatusOK, res)
}

// refuseSqueezeLimitChange applies the gates a resource change through PUT has.
func (rt *Router) refuseSqueezeLimitChange(w http.ResponseWriter, r *http.Request, name string) bool {
	if rt.refuseIfProtected(w, r, name) || rt.refuseIfEmergencyLocked(w, r) ||
		rt.refuseIfProtectedEnvironment(w, r, name, hintRuntimeChangeProtected) {
		return true
	}
	if _, ok := rt.appK8sTargetOf(r.Context(), name); ok {
		writeCodedError(w, http.StatusConflict, squeezeRefusedCode, "apps on a cluster target are not supported")
		return true
	}
	return false
}

func (rt *Router) writeSqueezeLimitError(w http.ResponseWriter, name string, err error) {
	var refused squeezeRefusal
	var invalid resourcesError
	switch {
	case errors.As(err, &refused):
		writeCodedError(w, http.StatusConflict, squeezeRefusedCode, refused.Error())
	case errors.As(err, &invalid):
		writeAppInvalid(w, err)
	case errors.Is(err, errAdvisorStale):
		writeCodedError(w, http.StatusConflict, squeezeRefusedCode, "the memory limit was changed since; set it in the app's resource settings")
	case errors.Is(err, store.ErrServiceNotFound):
		writeError(w, http.StatusNotFound, "app not found")
	default:
		rt.internalError(w, "api: squeeze limit", err, slog.String("name", name))
	}
}

// addAppliedLimits marks the rows of apps with a revertible reclaim limit and adds
// a skipped row for those the report does not name.
func (rt *Router) addAppliedLimits(ctx context.Context, report *squeeze.Report, canRead func(string) bool) error {
	s := rt.squeezeLimitStore()
	if s == nil {
		return nil
	}
	records, err := s.ListSqueezeLimits(ctx)
	if err != nil {
		return err
	}
	for _, rec := range records {
		if !canRead(rec.AppName) {
			continue
		}
		svc, err := rt.apps.GetDesiredService(ctx, rec.AppName)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		// A limit changed by hand cannot be reverted. No limit left after removing one
		// means the restart failed, which revert retries.
		current := advisorLimitsOf(*svc).MemoryBytes
		if current != rec.AppliedMemory && (current != 0 || rec.PreviousMemory != 0) {
			continue
		}
		applied := &squeeze.AppliedLimit{PreviousMemoryBytes: rec.PreviousMemory, MemoryBytes: rec.AppliedMemory, AppliedAt: rec.AppliedAt}
		if i := slices.IndexFunc(report.Candidates, func(c squeeze.Candidate) bool { return c.App == rec.AppName }); i >= 0 {
			report.Candidates[i].Applied = applied
		} else if i := slices.IndexFunc(report.Skipped, func(k squeeze.Skip) bool { return k.App == rec.AppName }); i >= 0 {
			report.Skipped[i].Applied = applied
		} else {
			report.Skipped = append(report.Skipped, squeeze.Skip{App: rec.AppName, Reason: squeeze.ReasonLimitApplied, Applied: applied})
		}
	}
	return nil
}

// squeezeFigure is the report's memory reading for name, or why the report leaves it out.
func squeezeFigure(r squeeze.Report, name string) (int64, error) {
	if r.Blocked != "" {
		return 0, squeezeRefusal("the reclaimable memory report is blocked: " + string(r.Blocked))
	}
	for _, c := range r.Candidates {
		if c.App == name {
			return c.MemoryBytes, nil
		}
	}
	for _, s := range r.Skipped {
		if s.App == name {
			return 0, squeezeRefusal("the reclaimable memory report leaves this app out: " + string(s.Reason))
		}
	}
	return 0, squeezeRefusal("the app is not in the reclaimable memory report")
}

// applySqueezeLimit saves the previous limit, then lowers the memory limit. The caller holds the app lock.
func (rt *Router) applySqueezeLimit(ctx context.Context, name string, figure int64, p squeeze.LimitPolicy, now time.Time) (res squeezeLimitResource, old, next store.DesiredService, err error) {
	s := rt.squeezeLimitStore()
	if s == nil {
		return res, old, next, errors.New("squeeze limit storage is not configured")
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return res, old, next, err
	}
	if svc.Replicas > 1 || len(svc.ReplicaNodes) > 0 {
		return res, old, next, squeezeRefusal("apps with several replicas are not supported")
	}
	var stored store.ServiceResources
	if svc.Resources != nil {
		stored = *svc.Resources
	}
	prev, ok, err := s.GetSqueezeLimit(ctx, name)
	if err != nil {
		return res, old, next, err
	}
	if ok && prev.AppliedMemory == stored.MemoryBytes {
		return res, old, next, squeezeRefusal("a reclaim limit is already applied; revert it first")
	}
	limit := p.Limit(figure, dockerMinMemoryBytes)
	if stored.MemoryBytes > 0 && limit >= stored.MemoryBytes {
		return res, old, next, squeezeRefusal(fmt.Sprintf("the current limit %d is not above the new limit %d", stored.MemoryBytes, limit))
	}
	// A swap limit without a memory limit could not be restored exactly.
	if stored.MemoryBytes == 0 && stored.SwapMemoryBytes > 0 {
		return res, old, next, squeezeRefusal("the app has a swap limit without a memory limit")
	}
	changed := resourcesWith(svc.Resources, advisorSettings{MemoryBytes: limit, NanoCPUs: stored.NanoCPUs})
	if err := validateServiceResourcesChange(changed, &stored); err != nil {
		return res, old, next, err
	}
	if err := rt.checkSqueezeHistory(ctx, name, limit, p, now); err != nil {
		return res, old, next, err
	}
	record := store.SqueezeLimit{AppName: name, PreviousMemory: stored.MemoryBytes, AppliedMemory: limit, AppliedAt: now}
	// Recorded first, so a restart between the two writes stays revertible.
	if err := s.SaveSqueezeLimit(ctx, record); err != nil {
		return res, old, next, err
	}
	next, live, err := rt.saveAdvisorLimits(ctx, *svc, advisorDimensionMemory, stored.MemoryBytes, limit)
	if err != nil {
		return res, old, next, errors.Join(err, s.DeleteSqueezeLimit(ctx, name))
	}
	return squeezeLimitResource{App: name, PreviousMemoryBytes: stored.MemoryBytes, MemoryBytes: limit, AppliedLive: live}, *svc, next, nil
}

// revertSqueezeLimit restores the recorded limit. The caller holds the app lock.
// Removing a limit needs a new container: Docker reads a live memory update of 0 as unchanged.
func (rt *Router) revertSqueezeLimit(ctx context.Context, name string) (res squeezeLimitResource, old, next store.DesiredService, err error) {
	s := rt.squeezeLimitStore()
	if s == nil {
		return res, old, next, errors.New("squeeze limit storage is not configured")
	}
	record, ok, err := s.GetSqueezeLimit(ctx, name)
	if err != nil {
		return res, old, next, err
	}
	if !ok {
		return res, old, next, squeezeRefusal("no reclaim limit is applied to this app")
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return res, old, next, err
	}
	unlimited := record.PreviousMemory == 0
	from := record.AppliedMemory
	// Already removed by an earlier revert whose restart failed: only the restart is left.
	if unlimited && advisorLimitsOf(*svc).MemoryBytes == 0 {
		from = 0
	}
	next, live, err := rt.saveAdvisorLimits(ctx, *svc, advisorDimensionMemory, from, record.PreviousMemory)
	if err != nil {
		return res, old, next, err
	}
	if unlimited {
		live = false
		rt.resumeCrashBreaker(name)
		// The record stays on failure, so the revert can be retried.
		if err := rt.restartService(ctx, name); err != nil {
			return res, old, next, fmt.Errorf("restart to remove the memory limit: %w", err)
		}
		rt.nudgeReconciler()
	}
	res = squeezeLimitResource{App: name, PreviousMemoryBytes: record.AppliedMemory, MemoryBytes: record.PreviousMemory, AppliedLive: live}
	return res, *svc, next, s.DeleteSqueezeLimit(ctx, name)
}

// checkSqueezeHistory refuses on thin data, a recent OOM kill or a peak above limit.
func (rt *Router) checkSqueezeHistory(ctx context.Context, name string, limit int64, p squeeze.LimitPolicy, now time.Time) error {
	if rt.telemetry == nil {
		return squeezeRefusal("not enough data, metrics are not available")
	}
	// An hour of slack so a full window can be covered.
	samples, err := rt.telemetry.QueryMetrics(ctx, resourceIDForApp(name), appsleep.MetricUsageMemory, now.Add(-p.MinData-time.Hour), now)
	if err != nil {
		return fmt.Errorf("read memory history: %w", err)
	}
	earliest, peak := now, float64(0)
	for _, s := range samples {
		if s.Timestamp.Before(earliest) {
			earliest = s.Timestamp
		}
		peak = max(peak, s.Value)
	}
	if len(samples) < squeeze.MinLimitSamples || now.Sub(earliest) < p.MinData {
		return squeezeRefusal(fmt.Sprintf("not enough data, %s of memory history is needed", p.MinData))
	}
	if int64(peak) > limit {
		return squeezeRefusal(fmt.Sprintf("memory peaked at %d bytes, above the new limit %d; use a larger margin", int64(peak), limit))
	}
	oom, err := rt.squeezeOOMSince(ctx, name, now.Add(-p.OOMWindow), now)
	if err != nil {
		return err
	}
	if oom {
		return squeezeRefusal("the app was OOM killed recently")
	}
	return nil
}

// squeezeOOMSince reads the restart history and the logs; a source that cannot be read is an error.
func (rt *Router) squeezeOOMSince(ctx context.Context, name string, since, now time.Time) (bool, error) {
	lister, ok := rt.apps.(restartEventLister)
	if !ok || rt.telemetry == nil {
		return false, errors.New("restart history or logs are not available")
	}
	events, err := lister.ListRestartEvents(ctx, name, squeezeRestartScan)
	if err != nil {
		return false, fmt.Errorf("read restart history: %w", err)
	}
	for _, e := range events {
		if e.OOMKilled && e.At.After(since) {
			return true, nil
		}
	}
	for _, pattern := range diagnose.OOMLogPatterns {
		entries, err := rt.telemetry.QueryLogs(ctx, resourceIDForApp(name), since, now, telemetry.QuoteLogPhrase(pattern))
		if err != nil {
			return false, fmt.Errorf("read logs: %w", err)
		}
		if len(entries) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// squeezeRevertOnOOM restores the previous limit of an app OOM killed after an apply.
// Under an emergency lock nothing is written and the next pass tries again.
func (rt *Router) squeezeRevertOnOOM(ctx context.Context, now time.Time) error {
	s := rt.squeezeLimitStore()
	if s == nil || rt.telemetry == nil {
		return nil
	}
	records, err := s.ListSqueezeLimits(ctx)
	if err != nil {
		return err
	}
	window := squeeze.LimitPolicyFromEnv(nil).OOMWindow
	var errs []error
	for _, rec := range records {
		if now.Sub(rec.AppliedAt) > window || rt.emergencyLockedNow(ctx) {
			continue
		}
		oom, err := rt.squeezeOOMSince(ctx, rec.AppName, rec.AppliedAt, now)
		if err != nil || !oom {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, rt.squeezeAutoRevert(ctx, rec.AppName))
	}
	return errors.Join(errs...)
}

func (rt *Router) squeezeAutoRevert(ctx context.Context, name string) error {
	defer lockAppName(name)()
	res, old, next, err := rt.revertSqueezeLimit(ctx, name)
	var refused squeezeRefusal
	switch {
	// Reverted by hand, changed by hand or deleted since the listing.
	case errors.As(err, &refused):
		return nil
	case errors.Is(err, errAdvisorStale), errors.Is(err, store.ErrServiceNotFound):
		return rt.squeezeLimitStore().DeleteSqueezeLimit(ctx, name)
	case err != nil:
		return fmt.Errorf("squeeze: revert %q: %w", name, err)
	}
	rt.recordSqueezeAutoRevert(ctx, old, next, res)
	return nil
}

// recordSqueezeAutoRevert writes the app event and audit row; failures are logged, the change already happened.
func (rt *Router) recordSqueezeAutoRevert(ctx context.Context, old, next store.DesiredService, res squeezeLimitResource) {
	const title = "Restored the memory limit after an out of memory kill"
	if events := rt.appEvents(); events != nil {
		ev, ok := configChangeEvent(old.Name, old, next)
		if !ok {
			ev = store.AppEvent{AppName: old.Name, Kind: store.AppEventConfigChange}
		}
		ev.Title, ev.Actor = title, squeezeActor
		if err := events.AddAppEvent(ctx, ev); err != nil {
			rt.logger.Error("squeeze: record app event", slog.String("app", old.Name), slog.String("error", err.Error()))
		}
	}
	rt.logger.Info("squeeze: "+title, slog.String("app", old.Name), slog.Int64("memory_bytes", res.MemoryBytes))
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err == nil {
		detail, _ := json.Marshal(res)
		err = rt.auditLog.SaveAuditEntry(ctx, store.AuditEntry{
			ID: id, ActorType: "system", ActorID: squeezeActor, ActorName: "memory reclaim", Ability: AbilityWrite,
			Method: auditMethodEvent, Path: "/api/v1/apps/" + old.Name + "/reclaim-limit", StatusCode: http.StatusOK,
			Action: squeezeRevertAuditAction, Detail: string(detail), ClientKind: "system", CreatedAt: store.FormatAuditTime(time.Now()),
		})
	}
	if err != nil {
		rt.logger.Error("squeeze: save audit entry", slog.String("app", old.Name), slog.String("error", err.Error()))
	}
}
