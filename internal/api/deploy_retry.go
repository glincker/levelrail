package api

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploylog"
	"github.com/glincker/levelrail/internal/deploytrace"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// retryJitter is a var so a test can fix the spread.
var retryJitter = rand.Float64 //nolint:gosec,forbidigo // backoff spread, not a secret

// fullSHARe matches a full SHA-1 or SHA-256 commit id; a tag or branch name is not a stable thing to retry.
var fullSHARe = lazyre.New(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

type preDeployRanChecker interface {
	PreDeployRanSince(ctx context.Context, service string, since time.Time) (bool, error)
}

// retryWaiting reports whether a queued attempt is an automatic retry whose backoff has not ended.
func retryWaiting(a store.DeployAttempt, now time.Time) bool {
	// ref: d606fe4d382c
	hr, ok := queuedRequest(a)
	return ok && hr.Retry != nil && now.Before(hr.Retry.NextAt)
}

// scheduleAutoRetry queues one delayed retry of a failed git deploy when the
// failure is an allow listed network or rate limit class. It never runs the
// deploy itself: the retry waits in the normal queue, behind freeze windows
// and every newer deploy, and a protected environment is never retried. It
// reports whether a retry was queued.
func (rt *Router) scheduleAutoRetry(ctx context.Context, id, errMsg string) bool {
	if rt.deploySafety == nil || rt.apps == nil || rt.gitSources == nil || !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyDeploysAutoRetry) {
		return false
	}
	limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeploysAutoRetryMax)
	if limit <= 0 {
		return false
	}
	a, err := rt.deployAttempts.GetDeployAttempt(ctx, id)
	if err != nil || a.Status != store.DeployAttemptStatusFailed || !rebuildableSources[a.Source] {
		return false
	}
	count := 0
	var firstAt time.Time
	if hr, ok := queuedRequest(*a); ok && hr.Retry != nil {
		count, firstAt = hr.Retry.Attempt, hr.Retry.FirstAt
	}
	if count >= limit {
		return false
	}
	if firstAt.IsZero() {
		firstAt = time.Now()
	}
	f, ok := failure.Classify(failure.Input{App: a.ServiceName, DeployID: a.ID, Status: store.DeployAttemptStatusFailed, Error: errMsg, At: time.Now()}, failure.Options{})
	if !ok || !failure.AutoRetryAllowed(f.Code) || slices.Contains(f.AlsoMatched, failure.CodeRegistryAuthFailed) {
		return false
	}
	if why := rt.retryRefusal(ctx, *a); why != "" {
		rt.logger.Info("api: deploy retry: not retrying", slog.String("attempt_id", a.ID), slog.String("name", a.ServiceName), slog.String("why", why))
		return false
	}
	return rt.queueRetry(ctx, *a, count+1, limit, f.Code, firstAt)
}

// retryRefusal names why a failed attempt is not retried, or returns "".
func (rt *Router) retryRefusal(ctx context.Context, a store.DeployAttempt) string {
	if rt.emergencyLockedNow(ctx) {
		return "emergency lock"
	}
	if !fullSHARe.MatchString(a.CommitSHA) || !strings.HasSuffix(a.Image, ":"+a.CommitSHA) {
		return "commit not recorded"
	}
	// Without the trigger order a retry could not be ordered against newer deploys.
	if rt.deploySafety != nil && a.Sequence == 0 {
		return "deploy order not recorded"
	}
	if rt.failedAtOrAfterDeploy(ctx, a.ID) {
		return "failed after the build"
	}
	// A retry must never run a migration twice, so a pre-deploy command that ran for this attempt ends retrying.
	if c, ok := rt.deployAttempts.(preDeployRanChecker); ok {
		ran, err := c.PreDeployRanSince(ctx, a.ServiceName, a.StartedAt)
		if err != nil || ran {
			return "pre-deploy command ran"
		}
	}
	// A protected environment needs a person's approval per deploy, and a retry must not mint one.
	if _, protected, err := rt.protectedEnvironmentOf(ctx, a.ServiceName); err != nil || protected {
		return "protected environment"
	}
	gs, err := rt.gitSources.GetGitSource(ctx, a.ServiceName)
	if err != nil || gs == nil || gs.ComposePath != "" || len(gs.Services) > 0 {
		return "no single git source"
	}
	return ""
}

// failedAtOrAfterDeploy reports whether the attempt reached the deploy step, where a pre-deploy
// command may already have started (its record only appears on success).
func (rt *Router) failedAtOrAfterDeploy(ctx context.Context, id string) bool {
	for _, r := range rt.allTraceRows(ctx, id) {
		switch r.Step {
		case "detecting", "building", "pushing", "failed", deploylog.StepStaticPhase, deploytrace.StepBuildStage,
			deploytrace.StepResolveDigest, deploytrace.StepRegistryAuth, deploytrace.StepImagePull, deploytrace.StepImagePullLayer, deploytrace.StepImageInspect:
		default:
			return true
		}
	}
	return false
}

// retryStartRefusal re-checks, when a retry is due, what could have changed while it waited.
// A freeze window or emergency lock only keep it waiting; a protected environment ends it.
func (rt *Router) retryStartRefusal(ctx context.Context, a store.DeployAttempt) string {
	if _, protected, err := rt.protectedEnvironmentOf(ctx, a.ServiceName); err != nil || protected {
		return "protected environment"
	}
	return ""
}

// dropRetry ends a waiting retry that will not run and sends the failure notice that was held back.
func (rt *Router) dropRetry(ctx context.Context, a store.DeployAttempt) {
	if rt.deployNotifier == nil || a.RerunOf == "" {
		return
	}
	orig, err := rt.deployAttempts.GetDeployAttempt(ctx, a.RerunOf)
	if err != nil || orig.Status != store.DeployAttemptStatusFailed {
		return
	}
	rt.deployNotifier.Dispatch(ctx, resourceIDForApp(orig.ServiceName), alerting.DeployOutcome{
		AppName: orig.ServiceName, Image: orig.Image, Succeeded: false, Error: orig.Error, AttemptID: orig.ID,
	})
}

// retryDroppedIfWaiting sends the held back notice when a canceled attempt was a waiting retry.
func (rt *Router) retryDroppedIfWaiting(ctx context.Context, a store.DeployAttempt) {
	if hr, ok := queuedRequest(a); ok && hr.Retry != nil {
		rt.dropRetry(ctx, a)
	}
}

func (rt *Router) newerAttemptThan(ctx context.Context, name, id string, at time.Time) (store.DeployAttempt, bool) {
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil {
		return store.DeployAttempt{}, true
	}
	for _, o := range attempts {
		if o.ID != id && o.StartedAt.After(at) {
			return o, true
		}
	}
	return store.DeployAttempt{}, false
}

func (rt *Router) queueRetry(ctx context.Context, a store.DeployAttempt, n, limit int, code string, firstAt time.Time) bool {
	base := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeploysAutoRetryBackoffSeconds)) * time.Second
	maxWait := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeploysAutoRetryMaxWaitSeconds)) * time.Second
	cooldown := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeploysAutoRetryCooldown)) * time.Second
	inFlight := rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeploysAutoRetryMaxInFlight)
	next := time.Now().Add(deploy.RetryDelay(n, base, retryJitter()))
	svc, err := rt.apps.GetDesiredService(ctx, a.ServiceName)
	if err != nil {
		return false
	}
	registry := docker.RegistryHost(a.Image)
	hr := deploy.HeldRequest{
		Kind: deploy.HeldKindGit, CheckoutRef: a.CommitSHA, CommitLabel: a.CommitSHA, CommitSHA: a.CommitSHA, Branch: a.Branch,
		Sequence: a.Sequence, LostImage: deploy.IsLostImageRebuild(a),
		Retry: &deploy.RetryInfo{Attempt: n, Max: limit, Code: code, FirstAt: firstAt},
	}
	rctx := withRerunOf(context.WithoutCancel(ctx), a.ID)
	rt.gitEnqueueMu.Lock()
	defer rt.gitEnqueueMu.Unlock()
	if rt.waitingRetries(rctx) >= inFlight {
		rt.logger.Info("api: deploy retry: not retrying", slog.String("attempt_id", a.ID), slog.String("why", "too many retries waiting"))
		return false
	}
	if rt.retryRegistryNext == nil {
		rt.retryRegistryNext = map[string]time.Time{}
	}
	// Retries on one registry start at least a cooldown apart, so an outage is not hammered all at once.
	if last := rt.retryRegistryNext[registry]; cooldown > 0 && next.Before(last.Add(cooldown)) {
		next = last.Add(cooldown)
	}
	if next.Sub(firstAt) > maxWait {
		rt.logger.Info("api: deploy retry: not retrying", slog.String("attempt_id", a.ID), slog.String("why", "retry wait limit reached"))
		return false
	}
	hr.Retry.NextAt = next
	rt.buildStartMu.Lock()
	if _, newer := rt.newerAttemptThan(rctx, a.ServiceName, a.ID, a.StartedAt); newer || rt.startingDeploys[a.ServiceName] > 0 {
		rt.buildStartMu.Unlock()
		return false
	}
	id, err := rt.saveQueuedDeploy(rctx, *svc, a.Source, a.Image, hr)
	rt.buildStartMu.Unlock()
	if err != nil {
		rt.logger.Warn("api: deploy retry: queue failed", slog.String("attempt_id", a.ID), slog.String("error", err.Error()))
		return false
	}
	rt.retryRegistryNext[registry] = next
	rt.logger.Info("api: deploy retry: queued", slog.String("name", a.ServiceName), slog.String("attempt_id", a.ID), slog.String("retry_id", id), slog.Int("attempt", n), slog.String("code", code))
	return true
}

// waitingRetries counts automatic retries still queued, across all apps.
func (rt *Router) waitingRetries(ctx context.Context) int {
	queued, err := rt.deploySafety.ListQueuedDeployAttempts(ctx)
	if err != nil {
		return 0
	}
	n := 0
	for _, q := range queued {
		if hr, ok := queuedRequest(q); ok && hr.Retry != nil {
			n++
		}
	}
	return n
}

// retryObsolete supersedes a waiting retry once any newer deploy of the app exists.
func (rt *Router) retryObsolete(ctx context.Context, a store.DeployAttempt) bool {
	newer, ok := rt.newerAttemptThan(ctx, a.ServiceName, a.ID, a.StartedAt)
	if !ok {
		return false
	}
	moved, err := rt.deploySafety.SupersedeQueuedDeployAttempt(ctx, a.ID, newer.ID, time.Now())
	if err != nil {
		rt.logger.Warn("api: deploy retry: supersede failed", slog.String("attempt_id", a.ID), slog.String("error", err.Error()))
	} else if moved {
		rt.dropRetry(ctx, a)
	}
	return true
}

// retryResource is the wire shape of an automatic retry on an attempt.
type retryResource struct {
	Attempt int        `json:"attempt"`
	Max     int        `json:"max"`
	Code    string     `json:"code"`
	NextAt  *time.Time `json:"next_at,omitempty"`
}

func retryResourceOf(a store.DeployAttempt, now time.Time) *retryResource {
	hr, ok := queuedRequest(a)
	if !ok || hr.Retry == nil {
		return nil
	}
	r := &retryResource{Attempt: hr.Retry.Attempt, Max: hr.Retry.Max, Code: hr.Retry.Code}
	if a.Status == store.DeployAttemptStatusQueued && now.Before(hr.Retry.NextAt) {
		t := hr.Retry.NextAt
		r.NextAt = &t
	}
	return r
}
