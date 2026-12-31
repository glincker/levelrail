package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	bulkActionRedeploy       = "redeploy"
	bulkActionRestart        = "restart"
	bulkActionStop           = "stop"
	bulkActionStart          = "start"
	bulkActionAddTag         = "add-tag"
	bulkActionRemoveTag      = "remove-tag"
	bulkActionSetEnvironment = "set-environment"
	bulkActionMoveToProject  = "move-to-project"
	bulkActionDelete         = "delete"
	bulkActionScale          = "scale"
	bulkActionRollback       = "rollback"
	// bulkActionRebuildBase rebuilds apps whose base image moved; no selector means every such app.
	bulkActionRebuildBase = "rebuild-base-image"
	// bulkActionApplyPending restarts apps with saved changes waiting, with the checks of the single route.
	bulkActionApplyPending = "apply-pending"

	bulkStatusOK       = "ok"
	bulkStatusWouldRun = "would_apply"
	bulkStatusDenied   = "denied"
	bulkStatusNotFound = "not_found"
	bulkStatusSkipped  = "skipped"
	bulkStatusError    = "error"
)

// bulkActionAbility maps each action to the ability each app must grant,
// matching the single-app route the action mirrors.
var bulkActionAbility = map[string]string{
	bulkActionRedeploy:       AbilityDeploy,
	bulkActionRestart:        AbilityDeploy,
	bulkActionStop:           AbilityDeploy,
	bulkActionStart:          AbilityDeploy,
	bulkActionAddTag:         AbilityWrite,
	bulkActionRemoveTag:      AbilityWrite,
	bulkActionSetEnvironment: AbilityWrite,
	bulkActionMoveToProject:  AbilityWrite,
	bulkActionDelete:         AbilityWrite,
	bulkActionScale:          AbilityWrite,
	bulkActionRollback:       AbilityDeploy,
	bulkActionRebuildBase:    AbilityDeploy,
	bulkActionSetMemory:      AbilityWrite,
	bulkActionSetCPU:         AbilityWrite,
	bulkActionSetEnv:         AbilityWrite,
	bulkActionApplyPending:   AbilityDeploy,
	bulkActionUpdateImage:    AbilityDeploy,
}

type bulkAppsRequest struct {
	Action string `json:"action"`
	// Names lists target apps; Tag and Environment select by filter when Names is empty.
	Names       []string `json:"names,omitempty"`
	Tag         string   `json:"tag,omitempty"`
	Environment string   `json:"environment,omitempty"`
	// Project selects every app in this project ID; it combines with Tag and Environment.
	Project string `json:"project,omitempty"`
	// Value is the tag, environment ID or name, or project ID the action applies.
	Value  string `json:"value,omitempty"`
	DryRun bool   `json:"dry_run,omitempty"`
	// ConfirmNames must equal the resolved target list for delete.
	ConfirmNames []string `json:"confirm_names,omitempty"`
	// ConfirmCount must equal the resolved target count for a large disruptive action.
	ConfirmCount int `json:"confirm_count,omitempty"`
	// BatchSize runs targets in waves of this many apps; 0 keeps one parallel pass.
	BatchSize int `json:"batch_size,omitempty"`
	// PauseSeconds waits between waves, capped by the bulk.max_pause_seconds setting.
	PauseSeconds int `json:"pause_seconds,omitempty"`
	// HaltOnFail stops before the next wave once a wave has an error; the rest are skipped.
	HaltOnFail bool `json:"halt_on_fail,omitempty"`
	// Replicas is the count scale sets on apps without an autoscale policy.
	Replicas *int `json:"replicas,omitempty"`
	// MinReplicas and MaxReplicas are the bounds scale sets on apps with an autoscale policy.
	MinReplicas *int `json:"min_replicas,omitempty"`
	MaxReplicas *int `json:"max_replicas,omitempty"`
	// MemoryBytes, NanoCPUs and EnvKey with EnvValue are what set-memory, set-cpu and set-env apply.
	MemoryBytes *int64  `json:"memory_bytes,omitempty"`
	NanoCPUs    *int64  `json:"nano_cpus,omitempty"`
	EnvKey      string  `json:"env_key,omitempty"`
	EnvValue    *string `json:"env_value,omitempty"`
}

type bulkAppResult struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	// Before and After are the old and new value for set-memory, set-cpu and set-env, also on a dry run.
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

type bulkAppsResponse struct {
	Action  string          `json:"action"`
	DryRun  bool            `json:"dry_run"`
	Results []bulkAppResult `json:"results"`
	Counts  map[string]int  `json:"counts"`
}

func envIntDefault(key string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
		return n
	}
	return def
}

// bulkLimit reads one bulk limit setting; without a settings service it falls back to the registered default.
func (rt *Router) bulkLimit(ctx context.Context, key string) int {
	if rt.runtimeSettings == nil {
		return runtimesettings.ClampLimit(key, 0)
	}
	return rt.runtimeSettings.Limit(ctx, key)
}

// bulkPrincipal is the caller identity plus the IAM policies each app is
// checked against.
type bulkPrincipal struct {
	actorType, actorID string
	abilities          []string
	policies           []store.Policy
	scope              *resourceScope
}

func (p bulkPrincipal) allowed(ability, app string) bool {
	if p.scope != nil {
		return p.scope.authorize(p.abilities, p.policies, ability, resourcePrefixApp, app)
	}
	return authorizeResource(p.abilities, p.policies, ability, "app:"+app)
}

// handleBulkApps handles POST /api/v1/apps/bulk. Each app is authorized
// against the caller's IAM on its own: denied apps are reported per item and
// never fail the batch. Always answers 207 once the request itself is valid.
func (rt *Router) handleBulkApps(w http.ResponseWriter, r *http.Request) {
	var req bulkAppsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ability, ok := bulkActionAbility[req.Action]
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown action")
		return
	}
	if err := validateBulkValue(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Action == bulkActionRebuildBase && rt.baseImages == nil {
		writeError(w, http.StatusNotImplemented, "base image checks are not configured on this control plane")
		return
	}
	names, err := rt.resolveBulkTargets(r.Context(), req)
	if err != nil {
		rt.internalError(w, "api: bulk apps: resolve targets failed", err)
		return
	}
	everyRebuild := req.Action == bulkActionRebuildBase && len(req.Names) == 0 && req.Tag == "" && req.Environment == "" && req.Project == ""
	if everyRebuild {
		if names, err = rt.deployableBaseUpdates(r); err != nil {
			rt.internalError(w, "api: bulk apps: list base image updates failed", err)
			return
		}
	}
	if len(names) == 0 && !everyRebuild {
		writeError(w, http.StatusBadRequest, "no target apps: set names, tag, environment or project")
		return
	}
	if maxN := rt.bulkLimit(r.Context(), runtimesettings.KeyBulkMaxApps); len(names) > maxN {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("too many apps (%d, max %d)", len(names), maxN))
		return
	}
	if req.Action == bulkActionDelete && !req.DryRun && !sameNameSet(req.ConfirmNames, names) {
		writeError(w, http.StatusConflict, "delete requires confirm_names listing exactly the target apps")
		return
	}

	// Applying pending changes restarts, so it needs the same count confirm as a restart.
	confirmAs := req.Action
	if confirmAs == bulkActionApplyPending {
		confirmAs = bulkActionRestart
	}
	if !req.DryRun && bulkNeedsCountConfirm(confirmAs, len(names), rt.bulkLimit(r.Context(), runtimesettings.KeyBulkConfirmAbove)) && req.ConfirmCount != len(names) {
		writeError(w, http.StatusConflict, bulkCountConfirmMessage(confirmAs, len(names)))
		return
	}

	principal, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: bulk apps: resolve caller failed", err)
		return
	}

	results := rt.runBulkWaves(r.Context(), r, principal, ability, req, names)

	counts := map[string]int{}
	for _, res := range results {
		counts[res.Status]++
	}
	if !req.DryRun {
		rt.nudgeReconciler()
	}
	writeJSON(w, http.StatusMultiStatus, bulkAppsResponse{Action: req.Action, DryRun: req.DryRun, Results: results, Counts: counts})
}

// runBulkWaves applies the action in waves of req.BatchSize (all at once when 0), pausing
// between waves and, with HaltOnFail, skipping the remaining waves after a failed one.
func (rt *Router) runBulkWaves(ctx context.Context, r *http.Request, p bulkPrincipal, ability string, req bulkAppsRequest, names []string) []bulkAppResult {
	results := make([]bulkAppResult, len(names))
	size := req.BatchSize
	if size <= 0 || size > len(names) {
		size = len(names)
	}
	pause := time.Duration(min(max(req.PauseSeconds, 0), rt.bulkMaxPauseSeconds(ctx))) * time.Second
	for start := 0; start < len(names); start += size {
		end := min(start+size, len(names))
		if start > 0 && pause > 0 && !req.DryRun {
			select {
			case <-time.After(pause):
			case <-ctx.Done():
				bulkMarkSkipped(results, names, start, "stopped: request canceled during the pause between waves")
				return results
			}
		}
		rt.runBulkWave(ctx, r, p, ability, req, names, results, start, end)
		if req.HaltOnFail && end < len(names) && bulkWaveFailed(results[start:end]) {
			bulkMarkSkipped(results, names, end, "not started: an earlier wave failed (halt on fail)")
			break
		}
	}
	return results
}

func (rt *Router) runBulkWave(ctx context.Context, r *http.Request, p bulkPrincipal, ability string, req bulkAppsRequest, names []string, results []bulkAppResult, start, end int) {
	sem := make(chan struct{}, rt.bulkLimit(ctx, runtimesettings.KeyBulkConcurrency))
	var wg sync.WaitGroup
	for i := start; i < end; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = rt.applyBulkOne(ctx, r, p, ability, req, names[i])
		}()
	}
	wg.Wait()
}

func bulkWaveFailed(wave []bulkAppResult) bool {
	for _, res := range wave {
		if res.Status == bulkStatusError {
			return true
		}
	}
	return false
}

// bulkMarkSkipped fills every unset result from index from onward with a skipped row.
func bulkMarkSkipped(results []bulkAppResult, names []string, from int, msg string) {
	for i := from; i < len(results); i++ {
		results[i] = bulkAppResult{Name: names[i], Status: bulkStatusSkipped, Message: msg}
	}
}

func (rt *Router) bulkMaxPauseSeconds(ctx context.Context) int {
	if rt.runtimeSettings == nil {
		return 0
	}
	return rt.runtimeSettings.Int(ctx, runtimesettings.KeyBulkMaxPauseSeconds)
}

func validateBulkValue(req bulkAppsRequest) error {
	switch req.Action {
	case bulkActionAddTag, bulkActionRemoveTag:
		if _, err := validateTagName(req.Value); err != nil {
			return err
		}
	case bulkActionMoveToProject:
		if req.Value == "" {
			return errors.New("value (project id) is required")
		}
	case bulkActionScale:
		return validateBulkScale(req)
	case bulkActionSetMemory, bulkActionSetCPU, bulkActionSetEnv:
		return validateBulkResources(req)
	}
	return nil
}

func sameNameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(slices.Compact(x), slices.Compact(y))
}

func (rt *Router) resolveBulkTargets(ctx context.Context, req bulkAppsRequest) ([]string, error) {
	if len(req.Names) > 0 {
		names := slices.Clone(req.Names)
		slices.Sort(names)
		return slices.Compact(names), nil
	}
	if req.Tag == "" && req.Environment == "" && req.Project == "" {
		return nil, nil
	}
	fs, ok := rt.apps.(appFilterStore)
	if !ok {
		return nil, errNoFilteredList
	}
	f := store.AppListFilter{Environment: req.Environment, ProjectID: req.Project}
	if req.Tag != "" {
		f.Tags = []string{req.Tag}
	}
	return fs.ListAppNamesFiltered(ctx, f)
}

func (rt *Router) bulkPrincipal(r *http.Request) (bulkPrincipal, error) {
	pt, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return bulkPrincipal{}, err
	}
	policies, err := rt.principalPolicies(r.Context(), pt, pid)
	if err != nil {
		return bulkPrincipal{}, fmt.Errorf("list caller policies: %w", err)
	}
	scope, err := rt.newResourceScope(r.Context(), pt, pid, policies)
	if err != nil {
		return bulkPrincipal{}, err
	}
	actorType := "session"
	if pt == store.PrincipalTypeToken {
		actorType = "token"
	}
	return bulkPrincipal{actorType: actorType, actorID: pid, abilities: abilities, policies: policies, scope: scope}, nil
}

func (rt *Router) applyBulkOne(ctx context.Context, r *http.Request, p bulkPrincipal, ability string, req bulkAppsRequest, name string) bulkAppResult {
	if !p.allowed(ability, name) {
		return bulkAppResult{Name: name, Status: bulkStatusDenied, Message: "your account lacks the required ability on this app"}
	}
	if req.Action == bulkActionSetEnv || req.Action == bulkActionStart {
		defer lockAppName(name)()
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return bulkAppResult{Name: name, Status: bulkStatusNotFound, Message: "app not found"}
	}
	if err != nil {
		rt.logger.Error("api: bulk apps: load app failed", slog.String("error", err.Error()), slog.String("name", name))
		return bulkAppResult{Name: name, Status: bulkStatusError, Message: "internal error"}
	}
	if req.Action == bulkActionApplyPending {
		status, msg := rt.bulkApplyPending(ctx, r, *svc, req.DryRun)
		if status == bulkStatusOK {
			rt.recordBulkAudit(ctx, r, p, ability, req.Action, name)
		}
		return bulkAppResult{Name: name, Status: status, Message: msg}
	}
	// Before the dry run, so a preview shows the same skip as the real run.
	if bulkLockedActions[req.Action] {
		if err := rt.appLockError(ctx, name); err != nil {
			return bulkAppResult{Name: name, Status: bulkStatusSkipped, Message: err.Error()}
		}
	}
	if isBulkResourceAction(req.Action) {
		status, msg, before, after := rt.bulkResources(ctx, req, *svc, req.DryRun, rt.auditActorName(ctx, p.actorType, p.actorID, p.actorID))
		if status == bulkStatusOK && req.DryRun {
			status = bulkStatusWouldRun
		} else if status == bulkStatusOK {
			rt.recordBulkAudit(ctx, r, p, ability, req.Action, name)
		}
		return bulkAppResult{Name: name, Status: status, Message: msg, Before: before, After: after}
	}
	if req.Action == bulkActionUpdateImage {
		status, msg := rt.bulkUpdateImage(ctx, name, req.DryRun)
		if status == bulkStatusOK {
			rt.recordBulkAudit(context.WithoutCancel(ctx), r, p, ability, req.Action, name)
		}
		return bulkAppResult{Name: name, Status: status, Message: msg}
	}
	if req.Action == bulkActionRebuildBase {
		status, msg := rt.bulkRebuildBase(ctx, *svc, req.DryRun)
		if status == bulkStatusOK {
			// The rebuild is queued even if the caller hangs up, so its audit row must be too.
			rt.recordBulkAudit(context.WithoutCancel(ctx), r, p, ability, req.Action, name)
		}
		return bulkAppResult{Name: name, Status: status, Message: msg}
	}
	// Checked before the dry run so a preview shows the same skips as the real run.
	if req.Action == bulkActionRestart || req.Action == bulkActionStop {
		action := disruptionRestart
		if req.Action == bulkActionStop {
			action = disruptionStop
		}
		reason, err := rt.restartGuard(r, *svc, action)
		if err != nil {
			rt.logger.Error("api: bulk apps: protection check failed", slog.String("error", err.Error()), slog.String("name", name))
			return bulkAppResult{Name: name, Status: bulkStatusError, Message: "protection check failed"}
		}
		if reason != "" {
			return bulkAppResult{Name: name, Status: bulkStatusSkipped, Message: reason}
		}
	}
	if req.Action == bulkActionSetEnvironment && req.Value != "" {
		status, msg := rt.bulkEnvironmentRefusal(r, req.Value, *svc)
		if status != bulkStatusOK {
			return bulkAppResult{Name: name, Status: status, Message: msg}
		}
	}
	releases := false
	if req.Action == bulkActionStart {
		refusal, rel, err := rt.startGate(r, *svc)
		switch {
		case err != nil:
			rt.logger.Error("api: bulk apps: approval check failed", slog.String("error", err.Error()), slog.String("name", name))
			return bulkAppResult{Name: name, Status: bulkStatusError, Message: "approval check failed"}
		case !svc.Suspended && (rel || refusal != ""):
			return bulkAppResult{Name: name, Status: bulkStatusSkipped, Message: msgAlreadyRunning}
		case refusal != "":
			return bulkAppResult{Name: name, Status: bulkStatusSkipped, Message: refusal}
		}
		releases = rel
	}
	if releases {
		if why := rt.nodeBlockReason(ctx, svc.NodeID); why != "" {
			return bulkAppResult{Name: name, Status: bulkStatusSkipped, Message: nodeFullMessage(why)}
		}
	}
	if req.DryRun {
		msg := req.Action
		if releases {
			msg = "start, which releases its saved changes without approval"
		}
		return bulkAppResult{Name: name, Status: bulkStatusWouldRun, Message: msg}
	}
	if releases {
		if err := rt.detachReleasedCopy(ctx, name); err != nil {
			rt.logger.Error("api: bulk apps: release saved changes failed", slog.String("error", err.Error()), slog.String("name", name))
			return bulkAppResult{Name: name, Status: bulkStatusError, Message: "start failed"}
		}
	}
	status, msg := rt.runBulkAction(ctx, r, req, *svc)
	if status == bulkStatusOK {
		rt.recordBulkAudit(ctx, r, p, ability, req.Action, name)
		if releases {
			rt.auditStartRelease(r, name)
			msg = msgStartReleasedChanges
		}
	}
	return bulkAppResult{Name: name, Status: status, Message: msg}
}

func (rt *Router) runBulkAction(ctx context.Context, r *http.Request, req bulkAppsRequest, svc store.DesiredService) (status, message string) {
	fail := func(what string, err error) (string, string) {
		if msg, ok := deployRefusal(err); ok {
			return bulkStatusError, what + " refused: " + msg
		}
		rt.logger.Error("api: bulk apps: "+what+" failed", slog.String("error", err.Error()), slog.String("name", svc.Name), slog.String("action", req.Action))
		return bulkStatusError, what + " failed"
	}
	switch req.Action {
	case bulkActionRedeploy:
		if env, held, err := rt.protectedEnvironmentOf(ctx, svc.Name); err != nil {
			return fail("approval check", err)
		} else if held && !env.Protected {
			return bulkStatusSkipped, "needs deploy approval: redeploy it individually to go through approval"
		} else if held {
			return bulkStatusSkipped, "protected environment: redeploy it individually to go through approval"
		}
		refusal, contractDone := rt.envContractDeployRefusal(ctx, &svc, rt.eventActor(r))
		if refusal != "" {
			return bulkStatusSkipped, refusal
		}
		if _, err := rt.executeConfirmedDeploy(ctx, svc, svc.Image, confirmedDeployOptions{reason: "bulk redeploy"}); err != nil {
			return fail("redeploy", err)
		}
		contractDone()
	case bulkActionRestart:
		if err := rt.restartRequested(ctx, svc.Name, svc.Suspended); err != nil {
			return fail("restart", err)
		}
	case bulkActionStop, bulkActionStart:
		if req.Action == bulkActionStop {
			if err := rt.endSleepOnHandStop(ctx, svc.Name); err != nil {
				return fail("clear sleep", err)
			}
		}
		if err := rt.apps.UpdateServiceSuspended(ctx, svc.Name, req.Action == bulkActionStop); err != nil {
			return fail(req.Action, err)
		}
	case bulkActionAddTag:
		tagName, _ := validateTagName(req.Value)
		if _, err := rt.attachTagByName(ctx, svc.Name, tagName); errors.Is(err, errTooManyTags) {
			return bulkStatusSkipped, err.Error()
		} else if err != nil {
			return fail("add tag", err)
		}
	case bulkActionRemoveTag:
		tagName, _ := validateTagName(req.Value)
		tag, err := rt.tags.GetTagByName(ctx, tagName)
		if errors.Is(err, store.ErrTagNotFound) {
			return bulkStatusSkipped, "tag does not exist"
		}
		if err != nil {
			return fail("remove tag", err)
		}
		if err := rt.tags.DetachAppTag(ctx, tag.ID, svc.Name); errors.Is(err, store.ErrTagNotFound) {
			return bulkStatusSkipped, "tag not attached"
		} else if err != nil {
			return fail("remove tag", err)
		}
	case bulkActionSetEnvironment:
		return rt.bulkSetEnvironment(ctx, r, req.Value, svc)
	case bulkActionMoveToProject:
		return rt.bulkMoveToProject(ctx, r, req.Value, svc)
	case bulkActionDelete:
		// A bulk delete cannot be held for approval, so it skips what a single delete would refuse or hold.
		if st, ok := rt.apps.(appProtectionStore); ok {
			if p, err := st.GetAppProtection(ctx, svc.Name); err != nil {
				return fail("delete", err)
			} else if p != nil && p.Held {
				return bulkStatusSkipped, p.Reason
			} else if p != nil {
				return bulkStatusSkipped, "app is protected: unprotect it first"
			}
		}
		if _, protected, err := rt.protectedEnvironmentOf(ctx, svc.Name); err != nil {
			return fail("delete", err)
		} else if protected {
			return bulkStatusSkipped, "protected environment: delete it individually to go through approval"
		}
		if _, held, _ := rt.riskyAppGate(ctx, svc.EnvironmentID); held {
			return bulkStatusSkipped, "needs approval: delete it individually to go through approval"
		}
		if denied, err := rt.siteDeniedWithApp(r, svc); err != nil {
			return fail("delete", err)
		} else if denied != "" {
			return bulkStatusSkipped, deniedSiteMessage(denied)
		}
		if err := rt.clusterDeleteBlock(ctx, svc.Name); errors.Is(err, errAppOnCluster) {
			return bulkStatusSkipped, err.Error()
		} else if err != nil {
			return fail("delete", err)
		}
		if _, err := rt.deleteApp(ctx, svc.Name); err != nil {
			return fail("delete", err)
		}
	case bulkActionScale:
		return rt.bulkScale(ctx, req, svc)
	case bulkActionRollback:
		return rt.bulkRollback(ctx, r, svc)
	}
	return bulkStatusOK, ""
}

// bulkEnvironmentRefusal skips a target environment the caller may not write, answering as an unknown one.
func (rt *Router) bulkEnvironmentRefusal(r *http.Request, value string, svc store.DesiredService) (string, string) {
	missing := "no environment " + value + " in this app's project"
	env, ok := rt.resolveEnvironmentForApp(r.Context(), value, svc.ProjectID)
	if !ok {
		return bulkStatusSkipped, missing
	}
	denied, err := rt.firstDeniedRef(r, AbilityWrite, []resourceRef{environmentRef(env.ID)})
	if err != nil {
		rt.logger.Error("api: bulk apps: authorize environment failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
		return bulkStatusError, "environment check failed"
	}
	if denied != nil {
		return bulkStatusSkipped, missing
	}
	return bulkStatusOK, ""
}

func (rt *Router) bulkSetEnvironment(ctx context.Context, r *http.Request, value string, svc store.DesiredService) (string, string) {
	envID := ""
	var target store.Environment
	if value != "" {
		env, ok := rt.resolveEnvironmentForApp(ctx, value, svc.ProjectID)
		if !ok {
			return bulkStatusSkipped, "no environment " + value + " in this app's project"
		}
		envID, target = env.ID, env
	}
	// Leaving or entering a protected environment needs the single-app move's approval.
	if svc.EnvironmentID != envID {
		_, srcProtected, err := rt.protectedEnvironmentOf(ctx, svc.Name)
		if err != nil {
			rt.logger.Error("api: bulk apps: check protected environment failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
			return bulkStatusError, "protected environment check failed"
		}
		if srcProtected || rt.deployNeedsApproval(ctx, target) {
			return bulkStatusSkipped, "protected environment: move it individually to go through approval"
		}
	}
	if envID != svc.EnvironmentID {
		release, refused, err := rt.holdBindMountJoin(r.WithContext(ctx), svc.Name, "", envID)
		if err != nil {
			rt.logger.Error("api: bulk apps: check host mounts failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
			return bulkStatusError, "host mount check failed"
		}
		if refused {
			return bulkStatusSkipped, msgBindMountRun
		}
		defer release()
	}
	if err := rt.environments.SetServiceEnvironment(ctx, svc.Name, envID); err != nil {
		rt.logger.Error("api: bulk apps: set environment failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
		return bulkStatusError, "set environment failed"
	}
	rt.nudgeReconciler()
	return bulkStatusOK, ""
}

// resolveEnvironmentForApp finds value as an environment ID, or as a name
// within the app's own project (environments are project-scoped).
func (rt *Router) resolveEnvironmentForApp(ctx context.Context, value, projectID string) (store.Environment, bool) {
	if env, err := rt.environments.GetEnvironment(ctx, value); err == nil {
		return env, env.ProjectID == projectID
	}
	envs, err := rt.environments.ListEnvironmentsByProject(ctx, projectID)
	if err != nil {
		return store.Environment{}, false
	}
	for _, e := range envs {
		if e.Name == value {
			return e, true
		}
	}
	return store.Environment{}, false
}

func (rt *Router) bulkMoveToProject(ctx context.Context, r *http.Request, projectID string, svc store.DesiredService) (string, string) {
	if err := rt.authorizeProjectRef(r.WithContext(ctx), AbilityWrite, projectID); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			return bulkStatusSkipped, "unknown project"
		}
		return bulkStatusError, "project lookup failed"
	}
	if projectID != svc.ProjectID {
		release, refused, err := rt.holdBindMountJoin(r.WithContext(ctx), svc.Name, projectID, "")
		if err != nil {
			rt.logger.Error("api: bulk apps: check host mounts failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
			return bulkStatusError, "host mount check failed"
		}
		if refused {
			return bulkStatusSkipped, msgBindMountRun
		}
		defer release()
	}
	// Leaving the old project's environment is the same as leaving a protected one.
	env, leaves, err := rt.environmentLeftByProjectMove(ctx, svc, projectID)
	if err != nil {
		rt.logger.Error("api: bulk apps: load environment failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
		return bulkStatusError, "protected environment check failed"
	}
	if leaves && (env.Protected || rt.riskyDeployGate(ctx, env)) {
		return bulkStatusSkipped, "protected environment: move it individually to go through approval"
	}
	// Cleared before the project changes, so a failure on either write can be retried.
	if leaves {
		status, err := deploy.CheckFreeze(ctx, rt.deploySafety, svc.Name, time.Now())
		if err != nil {
			rt.logger.Error("api: bulk apps: check deploy freeze failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
			return bulkStatusError, "deploy freeze check failed"
		}
		if status.Frozen {
			return bulkStatusSkipped, "deploy freeze: move it out of its environment individually"
		}
		err = rt.applyEnvironmentMove(ctx, environmentMoveApp, svc.Name, "")
		if errors.Is(err, errBranchBusy) {
			return bulkStatusSkipped, msgDatabaseBusy
		}
		if err != nil {
			rt.logger.Error("api: bulk apps: clear environment before move failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
			return bulkStatusError, "clearing the old environment failed"
		}
	}
	if err := rt.apps.UpdateServiceProject(ctx, svc.Name, projectID); err != nil {
		rt.logger.Error("api: bulk apps: move to project failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
		return bulkStatusError, "move failed"
	}
	return bulkStatusOK, ""
}

// recordBulkAudit writes one audit row per app for an applied bulk action;
// the route-level audit only sees the single POST /apps/bulk.
func (rt *Router) recordBulkAudit(ctx context.Context, r *http.Request, p bulkPrincipal, ability, action, name string) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: bulk audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: p.actorType, ActorID: p.actorID,
		ActorName: rt.auditActorName(ctx, p.actorType, p.actorID, p.actorID),
		Ability:   ability, Method: http.MethodPost,
		Path:       "/api/v1/apps/" + name + "/bulk-" + action,
		StatusCode: http.StatusOK, RemoteAddr: clientIP(r),
		CreatedAt:  store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
	}
	if action == bulkActionDelete {
		entry.Method = http.MethodDelete
		entry.Path = "/api/v1/apps/" + name
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: bulk audit save failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}
