package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagejob"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// imageJobRun is a job this process runs, with what it takes from the quotas.
type imageJobRun struct {
	projectID   string
	envID       string
	memoryBytes int64
	nanoCPUs    int64
	cancel      context.CancelCauseFunc
}

type imageJobGuard struct {
	mu   sync.Mutex
	runs map[string]*imageJobRun
}

var imageJobRuns = &imageJobGuard{runs: map[string]*imageJobRun{}}

// reserve takes a slot, refusing once limit jobs of the project run.
func (g *imageJobGuard) reserve(id string, run *imageJobRun, limit int) bool {
	// ref: c7ad76012469
	g.mu.Lock()
	defer g.mu.Unlock()
	active := 0
	for _, r := range g.runs {
		if r.projectID == run.projectID {
			active++
		}
	}
	if active >= limit {
		return false
	}
	g.runs[id] = run
	return true
}

// running lists the current jobs. A run never changes once it is reserved.
func (g *imageJobGuard) running() []*imageJobRun {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Collect(maps.Values(g.runs))
}

// imageJobQuotaUsage totals what running image jobs hold in one quota scope. The team is looked up now,
// because a project can move while its job runs; a deleted project no longer counts for any team.
func imageJobQuotaUsage(ctx context.Context, db quotaStore, scope, scopeID string) (quota.Amounts, error) {
	var used quota.Amounts
	for _, run := range imageJobRuns.running() {
		owner := run.projectID
		switch scope {
		case quota.ScopeEnvironment:
			owner = run.envID
		case quota.ScopeTeam:
			team, err := db.TeamOfProject(ctx, run.projectID)
			if errors.Is(err, store.ErrProjectNotFound) {
				continue
			}
			if err != nil {
				return quota.Amounts{}, err
			}
			owner = team
		}
		if owner == scopeID {
			used.MemoryBytes += run.memoryBytes
			used.NanoCPUs += run.nanoCPUs
		}
	}
	return used, nil
}

func (g *imageJobGuard) release(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.runs, id)
}

func (g *imageJobGuard) holds(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.runs[id]
	return ok
}

func (g *imageJobGuard) cancel(id string) bool {
	g.mu.Lock()
	run, ok := g.runs[id]
	g.mu.Unlock()
	if ok {
		run.cancel(imagejob.ErrCancelled)
	}
	return ok
}

// imageJobEnvironment resolves the environment the job counts against. A job has no approval flow, so
// an environment that holds deploys for approval refuses it, also when it is only the project default.
func (rt *Router) imageJobEnvironment(w http.ResponseWriter, r *http.Request, projectID, envID string) (store.Environment, bool) {
	ctx := r.Context()
	fail := func(err error) (store.Environment, bool) {
		rt.internalError(w, "api: start image job: load environment failed", err, slog.String("project_id", projectID))
		return store.Environment{}, false
	}
	named := envID != ""
	if named && (!rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "environment_id does not exist in this project"), environmentRef(envID))) {
		return store.Environment{}, false
	}
	if named && !rt.authorizeCreateEnvironment(ctx, envID, projectID) {
		writeError(w, http.StatusBadRequest, "environment_id does not exist in this project")
		return store.Environment{}, false
	}
	if !named {
		s, ok := rt.defaultEnvStore()
		if !ok {
			return fail(errors.New("store has no default environments"))
		}
		var err error
		if envID, err = s.DefaultEnvironmentID(ctx, projectID); err != nil {
			return fail(err)
		}
		if envID == "" {
			return store.Environment{}, true
		}
	}
	env, err := rt.environments.GetEnvironment(ctx, envID)
	if err != nil {
		return fail(err)
	}
	if rt.deployNeedsApproval(ctx, env) {
		writeCodedError(w, http.StatusConflict, errCodeImageJobEnvironment, "environment "+env.Name+" needs approval for every change, and an image job cannot wait for one; choose another environment")
		return store.Environment{}, false
	}
	return env, true
}

// imageJobNotFrozen refuses during a freeze. There is no override: a job can wait for the end.
func (rt *Router) imageJobNotFrozen(w http.ResponseWriter, r *http.Request, projectID string, env store.Environment) bool {
	if rt.deploySafety == nil {
		return true
	}
	st, err := deploy.CheckProjectFreeze(r.Context(), rt.deploySafety, projectID, env, time.Now())
	if err != nil {
		rt.internalError(w, "api: start image job: check freeze failed", err, slog.String("project_id", projectID))
		return false
	}
	if st.Frozen || st.Locked {
		writeError(w, http.StatusLocked, (&deploy.FrozenError{Status: st}).Error())
		return false
	}
	return true
}

type imageJobLimits struct {
	memoryMB, cpuMillis int
	timeout             time.Duration
}

func (l imageJobLimits) memoryBytes() int64 { return int64(l.memoryMB) << 20 }
func (l imageJobLimits) nanoCPUs() int64    { return int64(l.cpuMillis) * 1_000_000 }

// imageJobLimits takes each limit from the request, then the environment, then the settings. A job
// always has limits, and asking for more than the ceiling is refused.
func (rt *Router) imageJobLimits(w http.ResponseWriter, r *http.Request, envID string, req createImageJobRequest) (imageJobLimits, bool) {
	ctx := r.Context()
	maxMemory := rt.runtimeSettings.Int(ctx, runtimesettings.KeyImageJobsMaxMemoryLimitMB)
	maxCPU := rt.runtimeSettings.Int(ctx, runtimesettings.KeyImageJobsMaxCPULimitMillis)
	if req.MemoryLimitMB > maxMemory || req.CPULimitMillis > maxCPU {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("an image job may use at most %d MB of memory and %g CPU cores (settings %s and %s)",
			maxMemory, float64(maxCPU)/1000, runtimesettings.KeyImageJobsMaxMemoryLimitMB, runtimesettings.KeyImageJobsMaxCPULimitMillis))
		return imageJobLimits{}, false
	}
	l := imageJobLimits{memoryMB: req.MemoryLimitMB, cpuMillis: req.CPULimitMillis}
	defaults := rt.environmentResourceDefaults(ctx, envID)
	if l.memoryMB == 0 {
		l.memoryMB = int(defaults.MemoryBytes >> 20)
	}
	if l.memoryMB == 0 {
		l.memoryMB = rt.runtimeSettings.Int(ctx, runtimesettings.KeyImageJobsMemoryLimitMB)
	}
	if l.cpuMillis == 0 {
		l.cpuMillis = int(defaults.NanoCPUs / 1_000_000)
	}
	if l.cpuMillis == 0 {
		l.cpuMillis = rt.runtimeSettings.Int(ctx, runtimesettings.KeyImageJobsCPULimitMillis)
	}
	l.memoryMB, l.cpuMillis = min(l.memoryMB, maxMemory), min(l.cpuMillis, maxCPU)
	l.timeout = time.Duration(req.TimeoutSeconds) * time.Second
	if req.TimeoutSeconds == 0 {
		l.timeout = rt.imageJobSeconds(ctx, runtimesettings.KeyImageJobsTimeoutSeconds)
	}
	l.timeout = min(l.timeout, rt.imageJobSeconds(ctx, runtimesettings.KeyImageJobsMaxTimeoutSeconds))
	return l, true
}

// imageJobRepoAllowed keeps images of the built-in registry with callers who can see the app that owns
// them. An unknown owner is refused too, since the image may be of a deleted app of another team.
func (rt *Router) imageJobRepoAllowed(w http.ResponseWriter, r *http.Request, image string) bool {
	if rt.registry == nil {
		return true
	}
	settings, err := rt.registry.GetRegistrySettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: start image job: read registry settings failed", err)
		return false
	}
	if settings.Host == "" || docker.Normalize(settings.Host) != docker.NormalizeImage(docker.RegistryHost(image)) || rt.callerHasAbility(r, AbilityRoot) {
		return true
	}
	repo := docker.UnpinImageRef(image)
	owner, err := rt.apps.ImageRepoOwner(r.Context(), normalizeImageRepo(repo))
	if err != nil {
		rt.internalError(w, "api: start image job: look up image owner failed", err)
		return false
	}
	const refusal = "this image is in the built-in registry and is not an image of an app you can access"
	if owner == "" {
		writeError(w, http.StatusForbidden, refusal)
		return false
	}
	return rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusForbidden, refusal), appRef(owner))
}

// imageJobPolicy applies the deploy policy and the signature rules of the project and environment.
// There is no override here, and rules about serving apps (health checks, replicas) do not apply.
func (rt *Router) imageJobPolicy(w http.ResponseWriter, r *http.Request, projectID, envID, image string, limits imageJobLimits) bool {
	ctx := r.Context()
	set, err := rt.effectivePolicy(ctx, projectID, envID)
	if err != nil {
		rt.internalError(w, "api: start image job: load policy failed", err, slog.String("project_id", projectID))
		return false
	}
	subject := policy.Subject{
		Image: image, MemoryBytes: limits.memoryBytes(), NanoCPUs: limits.nanoCPUs(), HasReadiness: true, Replicas: 1,
		Signature: rt.signatureVerdict(ctx, set, image),
	}
	if blocking := policy.Blocking(rt.evaluatePolicy(ctx, "", set, subject)); len(blocking) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, policyViolationBody{
			Error: blocking[0].Message + ". " + blocking[0].NextAction, Code: policy.CodeViolation, Violations: blocking,
		})
		return false
	}
	if status, msg := rt.enforceImageSignatureApp(imagesig.WithProjectID(ctx, projectID), "", image, ""); status != 0 {
		writeError(w, status, msg)
		return false
	}
	return true
}
