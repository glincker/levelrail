package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/changes"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/lognorm"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// diagnosticLogWindow and diagnosticLogLines bound how much log context
// handleDiagnoseApp pulls in for diagnose's log-based signatures (OOM,
// dependency failures): enough to catch a recent crash, not a full
// log-viewer-sized query.
const (
	diagnosticLogWindow = 10 * time.Minute
	diagnosticLogLines  = 50
)

type diagnosisSignalResource struct {
	Source  string `json:"source"`
	Excerpt string `json:"excerpt"`
}

type diagnosisResource struct {
	Explanation     string                    `json:"explanation"`
	Suggestion      string                    `json:"suggestion"`
	Confidence      string                    `json:"confidence"`
	MatchedSignals  []diagnosisSignalResource `json:"matched_signals"`
	DeployAttemptID string                    `json:"deploy_attempt_id,omitempty"`
	Causes          []diagnosisCauseResource  `json:"causes"`
	Fixable         bool                      `json:"fixable"`
	// Failure is the shared structured failure object for the diagnosed attempt.
	Failure *failure.Failure `json:"failure,omitempty"`

	// RecentChanges is what changed on the app in the last
	// APP_ALERT_CHANGE_WINDOW, with the likely cause flagged.
	RecentChanges *changes.Result `json:"recent_changes,omitempty"`
}

func toDiagnosisResource(res diagnose.Result, attemptID string) diagnosisResource {
	signals := make([]diagnosisSignalResource, 0, len(res.MatchedSignals))
	for _, s := range res.MatchedSignals {
		signals = append(signals, diagnosisSignalResource{Source: s.Source, Excerpt: s.Excerpt})
	}
	return diagnosisResource{
		Explanation:     res.Explanation,
		Suggestion:      res.Suggestion,
		Confidence:      res.Confidence,
		MatchedSignals:  signals,
		DeployAttemptID: attemptID,
		Causes:          toCauseResources(res.Causes),
		Fixable:         anyPatchFix(res.Causes),
	}
}

// handleDiagnoseApp handles GET /api/v1/apps/{name}/diagnose: a
// read-only, deterministic explanation (internal/diagnose) of why this
// app's most recent deploy attempt (or a specific past one, via
// ?deploy_id=) failed, or why it's crashlooping, synthesized from
// signals the platform already collects. AI-driven diagnosis is a
// read-and-suggest layer only: it never writes to any resource and
// never calls an external model.
func (rt *Router) handleDiagnoseApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()

	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: diagnose app: load app failed", err, slog.String("name", name))
		return
	}

	attempt, err := rt.resolveDiagnosisAttempt(ctx, name, r.URL.Query().Get("deploy_id"))
	if errors.Is(err, store.ErrDeployAttemptNotFound) {
		writeError(w, http.StatusNotFound, "deploy attempt not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: diagnose app: load deploy attempt failed", err, slog.String("name", name))
		return
	}

	in, conditions, err := rt.diagnosisInput(ctx, svc, attempt)
	if err != nil {
		rt.internalError(w, "api: diagnose app: load conditions failed", err, slog.String("name", name))
		return
	}

	attemptID := ""
	if attempt != nil {
		attemptID = attempt.ID
	}
	res, missingMount := diagnose.ApplyMissingMount(core.Diagnose(ctx, in), in, mountTargets(svc))
	res = diagnose.Annotate(diagnose.ApplyAppAddress(res, in), in, lognorm.Scrub)
	res, needsLinux := diagnose.ApplySecretFilesHost(res, in)
	missingMount = missingMount && !needsLinux
	resp := toDiagnosisResource(res, attemptID)
	resp.Failure = rt.diagnoseFailure(attempt, conditions, in)
	if missingMount && resp.Failure != nil {
		resp.Failure.Code = failure.CodeContainerCrashed
		resp.Failure.Cause, resp.Failure.SuggestedFix = res.Explanation, res.Suggestion
	}
	recent := rt.changeAggregator().Collect(ctx, name, time.Now())
	resp.RecentChanges = &recent
	writeJSON(w, http.StatusOK, resp)
}

func mountTargets(svc *store.DesiredService) []string {
	// The platform mounts secret files itself, so a volume is never the fix there.
	out := []string{docker.SecretFilesMountDir, docker.SecretFilesDir()}
	for _, v := range svc.Volumes {
		out = append(out, v.ContainerPath)
	}
	for _, m := range svc.BindMounts {
		out = append(out, m.ContainerPath)
	}
	for _, f := range svc.Files {
		out = append(out, f.Path)
	}
	return out
}

// neverCreated reports whether the diagnosed state is a container that was never created.
func neverCreated(attempt *store.DeployAttempt, conds []reconcile.Condition) bool {
	if attempt != nil && attempt.Status != store.DeployAttemptStatusSucceeded {
		return failure.NeverCreated(attempt.Error, "")
	}
	return slices.ContainsFunc(conds, func(c reconcile.Condition) bool { return failure.NeverCreated("", c.Reason) })
}

// diagnosisInput gathers the signals the deterministic diagnosis reads for one attempt.
func (rt *Router) diagnosisInput(ctx context.Context, svc *store.DesiredService, attempt *store.DeployAttempt) (diagnose.Input, []reconcile.Condition, error) {
	name := svc.Name
	conditions, err := rt.deploys.GetConditions(ctx, applicationControllerName(name))
	if err != nil {
		return diagnose.Input{}, nil, err
	}

	// A build-phase failure means no container ever started, so the
	// runtime telemetry query would always come back empty; the real
	// error text (npm/pip/compiler output) lives in the persisted build
	// log instead.
	var recentLogs []string
	var logTimes []time.Time
	if attemptFailedDuringBuild(attempt) {
		recentLogs, logTimes = rt.diagnoseBuildLogEntries(ctx, name, attempt.ID)
	} else {
		recentLogs, logTimes = rt.diagnoseRecentLogEntries(ctx, name)
		if len(recentLogs) == 0 {
			recentLogs = rt.containerLogTail(ctx, svc)
		}
	}

	crashloop := rt.diagnoseCrashloop(ctx, name)
	// With no container created, logs and restart counts belong to another one.
	if neverCreated(attempt, conditions) {
		recentLogs, logTimes, crashloop = nil, nil, nil
	}

	in := diagnose.Input{
		ServiceName:    name,
		Attempt:        toAttemptSignal(attempt),
		Conditions:     toConditionSignals(conditions),
		Crashloop:      crashloop,
		RecentLogLines: recentLogs,
		LogTimes:       logTimes,
		CollectedAt:    time.Now().UTC(),
		Facts:          rt.diagnoseFacts(ctx, svc, attemptFailedDuringBuild(attempt)),
	}
	if attempt != nil && attempt.Status == store.DeployAttemptStatusFailed {
		in.Facts.ProviderOutage = rt.providerOutageNote(ctx)
	}
	return diagnose.OnlyOwnRejectedHosts(in, rt.appOwnHosts(ctx, svc)), conditions, nil
}

// appOwnHosts lists the names the app is really served on: its domains, its automatic address and its
// name under the apps base domain.
func (rt *Router) appOwnHosts(ctx context.Context, svc *store.DesiredService) []string {
	own := slices.Clone(svc.Domains)
	if host, ok := rt.autoHost(ctx, svc.Name); ok {
		own = append(own, host)
	}
	if host := appBaseHost(svc.Name, rt.appsBaseDomain(ctx)); host != "" {
		own = append(own, host)
	}
	return own
}

// resolveDiagnosisAttempt returns deployID's attempt if given (scoped to
// name, the same cross-app guard handleDeployLogStream already
// establishes), otherwise name's newest attempt, or nil if it has none
// yet: an app with no deploy history can still be diagnosed on its
// conditions and crashloop state alone.
func (rt *Router) resolveDiagnosisAttempt(ctx context.Context, name, deployID string) (*store.DeployAttempt, error) {
	if deployID != "" {
		attempt, err := rt.deployAttempts.GetDeployAttempt(ctx, deployID)
		if err != nil {
			return nil, err
		}
		if attempt.ServiceName != name {
			return nil, store.ErrDeployAttemptNotFound
		}
		return attempt, nil
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil {
		return nil, err
	}
	if len(attempts) == 0 {
		return nil, nil
	}
	return &attempts[0], nil
}

func toAttemptSignal(attempt *store.DeployAttempt) *diagnose.AttemptInput {
	if attempt == nil {
		return nil
	}
	at := attempt.StartedAt
	if attempt.FinishedAt != nil {
		at = *attempt.FinishedAt
	}
	return &diagnose.AttemptInput{Status: attempt.Status, Error: attempt.Error, At: at}
}

func toConditionSignals(conditions []reconcile.Condition) []diagnose.ConditionInput {
	out := make([]diagnose.ConditionInput, 0, len(conditions))
	for _, c := range conditions {
		out = append(out, diagnose.ConditionInput{Type: c.Type, Status: string(c.Status), Reason: c.Reason, Message: c.Message, At: c.LastTransitionTime})
	}
	return out
}

// diagnoseCrashloop is best-effort: no alertRules configured, no
// crashloop rule for this app, or a lookup failure all just mean this
// one signal is unavailable, never a reason to fail the whole
// diagnosis.
func (rt *Router) diagnoseCrashloop(ctx context.Context, name string) *diagnose.CrashloopInput {
	if rt.alertRules == nil {
		return nil
	}
	rules, err := rt.alertRules.ListRulesForResource(ctx, resourceIDForApp(name))
	if err != nil {
		rt.logger.Warn("api: diagnose app: list alert rules failed", slog.String("error", err.Error()), slog.String("name", name))
		return nil
	}
	for _, rule := range rules {
		if rule.Kind != alerting.KindCrashloop {
			continue
		}
		restartCount := 0
		if rule.LastValue != nil {
			restartCount = int(*rule.LastValue)
		}
		return &diagnose.CrashloopInput{
			Firing:                rule.Firing,
			RestartCount:          restartCount,
			RestartCountThreshold: rule.RestartCountThreshold,
			RestartWindow:         rule.RestartWindow.String(),
		}
	}
	return nil
}

// diagnoseRecentLogs is best-effort, same reasoning as diagnoseCrashloop:
// no telemetry configured or a query failure just means the log-based
// signatures (OOM, dependency failures) have nothing to match against.
func (rt *Router) diagnoseRecentLogs(ctx context.Context, name string) []string {
	lines, _ := rt.diagnoseRecentLogEntries(ctx, name)
	return lines
}

// diagnoseRecentLogEntries is diagnoseRecentLogs with the time of each line.
func (rt *Router) diagnoseRecentLogEntries(ctx context.Context, name string) ([]string, []time.Time) {
	if rt.telemetry == nil {
		return nil, nil
	}
	now := time.Now()
	entries, err := rt.telemetry.QueryLogs(ctx, resourceIDForApp(name), now.Add(-diagnosticLogWindow), now, "")
	if err != nil {
		rt.logger.Warn("api: diagnose app: query logs failed", slog.String("error", err.Error()), slog.String("name", name))
		return nil, nil
	}
	if len(entries) > diagnosticLogLines {
		entries = entries[len(entries)-diagnosticLogLines:]
	}
	lines := make([]string, 0, len(entries))
	times := make([]time.Time, 0, len(entries))
	for _, e := range entries {
		lines = append(lines, e.Message)
		times = append(times, e.Timestamp)
	}
	return lines, times
}

// buildStepErrorMarker is the literal substring internal/deploy.Pipeline
// wraps a build step's own error with (deploy.go's deployDockerfile and
// deployRailpack); its presence is the only signal available today for
// "this attempt failed before any container started," short of adding a
// dedicated phase column to store.DeployAttempt.
const buildStepErrorMarker = ": build: "

func attemptFailedDuringBuild(attempt *store.DeployAttempt) bool {
	return attempt != nil && attempt.Status == store.DeployAttemptStatusFailed && strings.Contains(attempt.Error, buildStepErrorMarker)
}

// diagnoseBuildLogs is best-effort, same reasoning as diagnoseRecentLogs:
// no deploy log store configured, no persisted log for this attempt, or a
// query failure all just mean the build-failure signatures have nothing
// to match against. QueryDeployLog returns attemptID's full log
// unwindowed, so the same line cap diagnosticLogLines applies to runtime
// logs is applied here too.
func (rt *Router) diagnoseBuildLogs(ctx context.Context, name, attemptID string) []string {
	lines, _ := rt.diagnoseBuildLogEntries(ctx, name, attemptID)
	return lines
}

// diagnoseBuildLogEntries is diagnoseBuildLogs with the time of each line.
func (rt *Router) diagnoseBuildLogEntries(ctx context.Context, name, attemptID string) ([]string, []time.Time) {
	if rt.deployLogStore == nil {
		return nil, nil
	}
	entries, err := rt.deployLogStore.QueryDeployLog(ctx, attemptID)
	if err != nil {
		rt.logger.Warn("api: diagnose app: query build log failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("deploy_attempt_id", attemptID))
		return nil, nil
	}
	if len(entries) > diagnosticLogLines {
		entries = entries[len(entries)-diagnosticLogLines:]
	}
	lines := make([]string, 0, len(entries))
	times := make([]time.Time, 0, len(entries))
	for _, e := range entries {
		lines = append(lines, e.Message)
		times = append(times, e.Timestamp)
	}
	return lines, times
}
