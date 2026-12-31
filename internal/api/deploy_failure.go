package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

const latestDeployID = "latest"

func failureOptions() failure.Options {
	opts := failure.OptionsFromEnv(os.LookupEnv)
	opts.SuggestFixes = suggestBuildFixes
	return opts
}

func suggestBuildFixes(step, output string) []failure.Fix {
	var out []failure.Fix
	for _, f := range pipeline.SuggestBuildFixes(step, output) {
		out = append(out, failure.Fix{Code: f.Code, Kind: f.Kind, Target: f.Target, Hint: f.Hint, Match: f.Match})
	}
	return out
}

func (rt *Router) failingStep(id string) string {
	if rt.deployRecorder == nil {
		return ""
	}
	if sum, ok := rt.deployRecorder.StepSummaryFor(id); ok {
		return sum.FailingStep
	}
	return ""
}

func attemptFailureInput(a store.DeployAttempt, failingStep string) failure.Input {
	at := a.StartedAt
	if a.FinishedAt != nil {
		at = *a.FinishedAt
	}
	return failure.Input{
		App: a.ServiceName, DeployID: a.ID, Status: a.Status, Reason: a.Reason,
		Error: a.Error, FailingStep: failingStep, At: at,
	}
}

// attachFailure sets res.Failure from the attempt row alone, with no log or
// condition lookups, so list endpoints stay cheap.
func (rt *Router) attachFailure(res *deployAttemptResource, a store.DeployAttempt) {
	if a.Status != store.DeployAttemptStatusFailed && a.Status != store.DeployAttemptStatusHeld && a.Status != store.DeployAttemptStatusRefused {
		return
	}
	if f, ok := failure.Classify(attemptFailureInput(a, rt.failingStep(a.ID)), failureOptions()); ok {
		res.Failure = &f
	}
}

// rolloutFailureCondition returns the failing condition a succeeded attempt's
// rollout hit after the attempt finished, if any.
func rolloutFailureCondition(a store.DeployAttempt, conds []reconcile.Condition) *failure.Condition {
	if a.Status != store.DeployAttemptStatusSucceeded || a.FinishedAt == nil {
		return nil
	}
	for _, c := range conds {
		if failure.RolloutFailureReasons[c.Reason] && !c.LastTransitionTime.Before(*a.FinishedAt) {
			return &failure.Condition{Reason: c.Reason, Message: c.Message}
		}
	}
	for _, c := range conds {
		if c.Reason == application.ReasonCompletionTimeout && !c.LastTransitionTime.Before(*a.FinishedAt) && !completedSince(conds, c.LastTransitionTime) {
			return &failure.Condition{Reason: c.Reason, Message: c.Message}
		}
	}
	// A serving attempt already rolled out; a later crash loop is steady state, not this deploy's result.
	if a.RolloutState == store.RolloutStateServing {
		return nil
	}
	limit := failure.RolloutCrashLoopRestarts(os.LookupEnv)
	for _, c := range conds {
		if failure.IsRolloutCrashLoop(c.Reason, c.Message, limit) && !c.LastTransitionTime.Before(*a.FinishedAt) {
			return &failure.Condition{Reason: c.Reason, Message: c.Message}
		}
	}
	return nil
}

// completedSince lets a one-shot that finishes after its CompletionTimeout flip the rollout back to done.
func completedSince(conds []reconcile.Condition, t time.Time) bool {
	for _, c := range conds {
		if c.Reason == application.ReasonCompleted && !c.LastTransitionTime.Before(t) {
			return true
		}
	}
	return false
}

const imagePullMarker = "docker: pull image"

// registryPullDenied reads only the control plane's own error text. Failure.Code also
// matches app log lines, so it cannot prove the registry refused a pull.
func registryPullDenied(a store.DeployAttempt, conds []reconcile.Condition, newest bool) bool {
	text := a.Error
	if newest {
		if c := rolloutFailureCondition(a, conds); c != nil {
			// Hook and readiness messages can carry app output, a create failure does not.
			if c.Reason != "CreateFailed" {
				return false
			}
			text = c.Message
		}
	}
	i := strings.Index(text, imagePullMarker)
	return i >= 0 && reconcile.PullReason(text[i:]) == "RegistryAuthDenied"
}

// controlPlaneCause is the failure code proven by the control plane's own text: the
// attempt's error, or the create failure of its rollout. App logs never count. Only
// causes a retry can fix are reported.
func controlPlaneCause(a store.DeployAttempt, conds []reconcile.Condition, newest bool) string {
	in := failure.Input{Status: a.Status, Error: a.Error, Reason: a.Reason}
	// The buildah and ko drivers append build output to their error, so it is not ours.
	if strings.Contains(a.Error, "buildah: build failed:") || strings.Contains(a.Error, "ko: build failed:") {
		return ""
	}
	switch a.Status {
	case store.DeployAttemptStatusFailed, store.DeployAttemptStatusRefused:
	case store.DeployAttemptStatusSucceeded:
		c := rolloutFailureCondition(a, conds)
		if !newest || c == nil || c.Reason != "CreateFailed" {
			return ""
		}
		in = failure.Input{Status: store.DeployAttemptStatusFailed, Error: c.Message}
	default:
		return ""
	}
	f, ok := failure.Classify(in, failureOptions())
	if !ok || slices.Contains(f.AlsoMatched, failure.CodeRegistryAuthFailed) {
		return ""
	}
	if !f.Retryable && f.Code != failure.CodeDiskFull && f.Code != failure.CodeNodeOutOfRoom {
		return ""
	}
	return f.Code
}

// classifyAttempt classifies attempt with the full signal set: build or
// runtime logs, the crashloop state and, for the app's newest attempt, the
// current rollout conditions.
func (rt *Router) classifyAttempt(ctx context.Context, a store.DeployAttempt, conds []reconcile.Condition, newest bool) (*failure.Failure, bool) {
	in := attemptFailureInput(a, rt.failingStep(a.ID))
	if newest {
		in.Condition = rolloutFailureCondition(a, conds)
	}
	if in.Status != store.DeployAttemptStatusFailed && in.Status != store.DeployAttemptStatusHeld && in.Status != store.DeployAttemptStatusRefused && in.Condition == nil {
		return nil, false
	}
	if attemptFailedDuringBuild(&a) {
		in.LogLines = rt.diagnoseBuildLogs(ctx, a.ServiceName, a.ID)
	} else if in.Status == store.DeployAttemptStatusFailed || in.Condition != nil {
		in.LogLines = rt.releaseLogLines(ctx, a)
		// The stored stream mixes in the previous release's lines; the exit
		// capture holds only the failing container's output.
		if lines := rt.attemptExitLines(ctx, a); len(lines) > 0 {
			in.LogLines = lines
		}
	}
	if newest {
		if c := rt.diagnoseCrashloop(ctx, a.ServiceName); c != nil {
			in.Crashloop = c.Firing
		}
	}
	f, ok := failure.Classify(in, failureOptions())
	if !ok {
		return nil, false
	}
	return &f, true
}

func (rt *Router) attemptExitLines(ctx context.Context, a store.DeployAttempt) []string {
	if rt.deployExits == nil {
		return nil
	}
	e, err := rt.deployExits.GetDeployExit(ctx, a.ServiceName, a.ID)
	if err != nil || e == nil {
		return nil
	}
	lines := make([]string, 0, len(e.LogTail))
	for _, l := range e.LogTail {
		lines = append(lines, l.Message)
	}
	return lines
}

// deployRead is one attempt with what presenting it needs from the rest of the history.
type deployRead struct {
	attempt       store.DeployAttempt
	newest        bool
	waiting       []store.DeployAttempt
	chainPosition int
}

// loadDeployRead answers from bounded reads; a store without them reads the history.
func (rt *Router) loadDeployRead(ctx context.Context, name, id string) (deployRead, error) {
	p, ok := rt.deployAttempts.(deployAttemptPager)
	if !ok {
		attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
		if err != nil {
			return deployRead{}, err
		}
		for i, a := range attempts {
			if a.ID == id || (id == latestDeployID && i == 0) {
				return deployRead{attempt: a, newest: i == 0, waiting: attempts, chainPosition: rerunChainPositions(attempts)(a.ID)}, nil
			}
		}
		return deployRead{}, store.ErrDeployAttemptNotFound
	}
	latest, err := p.LatestDeployAttempt(ctx, name)
	if err != nil {
		return deployRead{}, err
	}
	if id == latestDeployID {
		id = latest.ID
	}
	// The paged rows carry no snapshot, so the asked row is read whole.
	a, err := rt.deployAttempts.GetDeployAttempt(ctx, id)
	if err != nil {
		return deployRead{}, err
	}
	if a.ServiceName != name {
		return deployRead{}, store.ErrDeployAttemptNotFound
	}
	out := deployRead{attempt: *a, newest: a.ID == latest.ID}
	if a.Status == store.DeployAttemptStatusQueued || a.Status == store.DeployAttemptStatusHeld {
		if out.waiting, err = p.ListWaitingDeployAttempts(ctx, name); err != nil {
			return deployRead{}, err
		}
	}
	var lookupErr error
	out.chainPosition = store.RerunChainPosition(a.ID, func(cur string) string {
		if cur == a.ID {
			return a.RerunOf
		}
		parent, err := p.DeployAttemptRerunOf(ctx, cur)
		if err != nil {
			lookupErr = err
		}
		return parent
	}, envIntDefault(envRerunChainMaxDepth, defaultRerunChainMaxDepth))
	return out, lookupErr
}

// handleGetDeploy handles GET /api/v1/apps/{name}/deploys/{deployId}: one
// deploy attempt with its structured failure, if it did not succeed.
// deployId may be "latest".
func (rt *Router) handleGetDeploy(w http.ResponseWriter, r *http.Request) {
	name, id := r.PathValue("name"), r.PathValue("deployId")
	if !rt.requireReadableApp(w, r, name) {
		return
	}
	ctx := r.Context()

	if _, err := rt.apps.GetDesiredService(ctx, name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: get deploy: load app", err)
		return
	}
	got, err := rt.loadDeployRead(ctx, name, id)
	if errors.Is(err, store.ErrDeployAttemptNotFound) {
		writeError(w, http.StatusNotFound, "deploy attempt not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get deploy: load attempt", err)
		return
	}
	a, newest := got.attempt, got.newest
	conds, err := rt.deploys.GetConditions(ctx, applicationControllerName(name))
	if err != nil {
		rt.logger.Warn("api: get deploy: load conditions failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("deploy_id", a.ID))
	}

	res := toDeployAttemptResource(a)
	res.Pinned = rt.pinnedDeploys(ctx, name)[a.ID]
	res.Note = rt.deployNotes(ctx, a.ID)[a.ID]
	res.ChainPosition = got.chainPosition
	rt.applyWait(ctx, &res, a, got.waiting)
	applyDeployOutcome(&res, a, newest, conds)
	res.Phase = res.Status
	res.Status = presentedDeployStatus(a.Status, res.Outcome)
	if f, ok := rt.classifyAttempt(ctx, a, conds, newest); ok {
		res.Failure = f
		res.RegistryPullDenied = registryPullDenied(a, conds, newest)
		res.ControlPlaneCause = controlPlaneCause(a, conds, newest)
	}
	if rt.deployExits != nil {
		if e, err := rt.deployExits.GetDeployExit(ctx, name, a.ID); err != nil {
			rt.logger.Warn("api: get deploy: load exit capture failed", slog.String("error", err.Error()), slog.String("deploy_id", a.ID))
		} else {
			res.Exit = toDeployExitResource(e)
		}
	}
	res.Provenance = rt.deployProvenance(ctx, a)
	writeJSON(w, http.StatusOK, res)
}

// diagnoseFailure classifies the attempt diagnose already loaded, reusing the
// logs and crashloop state it collected. With no failed attempt, a firing
// crashloop or failing rollout condition still yields a failure.
func (rt *Router) diagnoseFailure(attempt *store.DeployAttempt, conds []reconcile.Condition, din diagnose.Input) *failure.Failure {
	in := failure.Input{Crashloop: din.Crashloop != nil && din.Crashloop.Firing, LogLines: din.RecentLogLines, At: time.Now()}
	if attempt != nil {
		in = attemptFailureInput(*attempt, rt.failingStep(attempt.ID))
		in.Crashloop = din.Crashloop != nil && din.Crashloop.Firing
		in.LogLines = din.RecentLogLines
		in.Condition = rolloutFailureCondition(*attempt, conds)
	} else {
		in.App = din.ServiceName
	}
	if in.Status == "" && in.Condition == nil && in.Crashloop {
		in.Status = store.DeployAttemptStatusFailed
	}
	f, ok := failure.Classify(in, failureOptions())
	if !ok {
		return nil
	}
	return &f
}

// rolloutConditions loads the app's rollout conditions; a failed lookup only
// loses the rollout half of an outcome, so it is logged and skipped.
func (rt *Router) rolloutConditions(ctx context.Context, name string) []reconcile.Condition {
	if rt.deploys == nil {
		return nil
	}
	conds, err := rt.deploys.GetConditions(ctx, applicationControllerName(name))
	if err != nil {
		rt.logger.Warn("api: load rollout conditions failed", slog.String("error", err.Error()), slog.String("name", name))
	}
	return conds
}
