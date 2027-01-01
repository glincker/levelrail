package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

const (
	releaseGroupMaxApps        = 20
	releaseGroupDefaultTimeout = 300
	releaseGroupMaxTimeout     = 1800
	releaseGroupRunsShown      = 30
)

var (
	releaseGroupNamePattern = lazyre.New(`^[a-z0-9][a-z0-9-]{0,62}$`)
	releaseGroupPoll        = 2 * time.Second
	// releaseGroupStart keeps two requests from starting a run of the same group.
	releaseGroupStart sync.Mutex
)

type releaseGroupStore interface {
	SaveReleaseGroup(ctx context.Context, g store.ReleaseGroup) error
	ListReleaseGroups(ctx context.Context) ([]store.ReleaseGroup, error)
	DeleteReleaseGroup(ctx context.Context, name string) error
	SaveReleaseGroupRun(ctx context.Context, r store.ReleaseGroupRun) error
	ListReleaseGroupRuns(ctx context.Context, group string, limit int) ([]store.ReleaseGroupRun, error)
	GetReleaseGroupRun(ctx context.Context, group, id string) (*store.ReleaseGroupRun, error)
	GetReleaseGroupRunByID(ctx context.Context, id string) (*store.ReleaseGroupRun, error)
	InterruptReleaseGroupRuns(ctx context.Context, at time.Time) error
}

type releaseGroupRunResource struct {
	ID         string             `json:"id"`
	Status     string             `json:"status"`
	Actor      string             `json:"actor"`
	CreatedAt  time.Time          `json:"created_at"`
	FinishedAt *time.Time         `json:"finished_at"`
	Steps      []deploy.GroupStep `json:"steps"`
}

type releaseGroupResource struct {
	Name                 string                   `json:"name"`
	Apps                 []string                 `json:"apps"`
	HealthTimeoutSeconds int                      `json:"health_timeout_seconds"`
	LastRun              *releaseGroupRunResource `json:"last_run"`
}

type putReleaseGroupRequest struct {
	Apps                 []string `json:"apps"`
	HealthTimeoutSeconds int      `json:"health_timeout_seconds"`
}

type startReleaseGroupRequest struct {
	// Images maps an app to the image it ships; apps left out are not touched.
	Images map[string]string `json:"images"`
	// Refs maps an app to the git ref it is built from. An app is in one of the two maps.
	Refs map[string]string `json:"refs"`
}

func (rt *Router) releaseGroups(w http.ResponseWriter) (releaseGroupStore, bool) {
	// ref: b332e2c2333a
	s, ok := rt.gitSources.(releaseGroupStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "release groups are not configured on this control plane")
	}
	return s, ok
}

func toReleaseGroupRun(r store.ReleaseGroupRun) releaseGroupRunResource {
	out := releaseGroupRunResource{ID: r.ID, Status: r.Status, Actor: r.Actor, CreatedAt: r.CreatedAt, Steps: []deploy.GroupStep{}}
	_ = json.Unmarshal([]byte(r.Steps), &out.Steps)
	if !r.FinishedAt.IsZero() {
		out.FinishedAt = &r.FinishedAt
	}
	return out
}

// releaseGroup loads one group and requires the ability on every app in it.
func (rt *Router) releaseGroup(w http.ResponseWriter, r *http.Request, ability string) (releaseGroupStore, store.ReleaseGroup, bool) {
	s, ok := rt.releaseGroups(w)
	if !ok {
		return nil, store.ReleaseGroup{}, false
	}
	groups, err := s.ListReleaseGroups(r.Context())
	if err != nil {
		rt.internalError(w, "api: release group: load", err)
		return nil, store.ReleaseGroup{}, false
	}
	i := slices.IndexFunc(groups, func(g store.ReleaseGroup) bool { return g.Name == r.PathValue("name") })
	if i < 0 {
		writeError(w, http.StatusNotFound, "release group not found")
		return nil, store.ReleaseGroup{}, false
	}
	if rt.hideGroupFromTenant(w, r, ability, groups[i].Apps) || !rt.authorizeGroupApps(w, r, ability, groups[i].Apps) {
		return nil, store.ReleaseGroup{}, false
	}
	return s, groups[i], true
}

// hideGroupFromTenant answers a tenant's read of a group it cannot fully see as if the group
// did not exist, so another team's group names do not leak. It reports whether it answered.
func (rt *Router) hideGroupFromTenant(w http.ResponseWriter, r *http.Request, ability string, apps []string) bool {
	scope, ok := callerTeamScope(r.Context())
	if r.Method != http.MethodGet || (ok && (scope == nil || scope.instance)) {
		return false
	}
	denied, err := rt.firstDeniedRef(r, ability, appRefs(apps))
	if err != nil {
		rt.internalError(w, "api: release group: tenant access", err)
		return true
	}
	if denied != nil {
		writeError(w, http.StatusNotFound, "release group not found")
	}
	return denied != nil
}

// authorizeGroupApps requires the ability on every app, and for an agent every app within its limits:
// the route names only the group, so the agent gate has not seen the apps.
func (rt *Router) authorizeGroupApps(w http.ResponseWriter, r *http.Request, ability string, apps []string) bool {
	if !rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusForbidden, "your account lacks the "+ability+" ability on every app of this group"), appRefs(apps)...) {
		return false
	}
	allowed, err := rt.agentMayActOnApps(r, ability, groupAppPattern(r.Method), apps...)
	if err != nil {
		rt.internalError(w, "api: release group: agent access", err)
		return false
	}
	if !allowed {
		writeError(w, http.StatusForbidden, msgAgentEnvLimit)
	}
	return allowed
}

// groupAppPattern is the single app route a group request stands for.
func groupAppPattern(method string) string {
	if method == http.MethodGet || method == http.MethodHead {
		return "GET /api/v1/apps/{name}"
	}
	return "POST /api/v1/apps/{name}/deploys"
}

// releaseRunApps names the apps in a run's steps. A group can change after a run, so they are
// not always the group's apps.
func releaseRunApps(run store.ReleaseGroupRun) []string {
	var apps []string
	for _, st := range toReleaseGroupRun(run).Steps {
		apps = append(apps, st.App)
	}
	return apps
}

// releaseAppsVisible returns whether the caller, agents included, can read every one of some apps.
func (rt *Router) releaseAppsVisible(r *http.Request) (func(apps []string) (bool, error), error) {
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	return func(apps []string) (bool, error) {
		if slices.ContainsFunc(apps, func(a string) bool { return !canSee(a) }) {
			return false, nil
		}
		return rt.agentMayActOnApps(r, AbilityRead, groupAppPattern(http.MethodGet), apps...)
	}, nil
}

// releaseGroupRun loads the run in the path and requires the ability on every app it touched.
func (rt *Router) releaseGroupRun(w http.ResponseWriter, r *http.Request, s releaseGroupStore, g store.ReleaseGroup, ability string) (*store.ReleaseGroupRun, bool) {
	run, err := s.GetReleaseGroupRun(r.Context(), g.Name, r.PathValue("id"))
	if err != nil {
		rt.internalError(w, "api: release group: load run", err)
		return nil, false
	}
	if run == nil {
		writeError(w, http.StatusNotFound, "run not found")
		return nil, false
	}
	return run, rt.authorizeGroupApps(w, r, ability, releaseRunApps(*run))
}

// handleListReleaseGroups lists the groups whose apps the caller can all read.
func (rt *Router) handleListReleaseGroups(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.releaseGroups(w)
	if !ok {
		return
	}
	groups, err := s.ListReleaseGroups(r.Context())
	if err != nil {
		rt.internalError(w, "api: list release groups", err)
		return
	}
	visible, err := rt.releaseAppsVisible(r)
	if err != nil {
		rt.internalError(w, "api: list release groups: visibility", err)
		return
	}
	out := []releaseGroupResource{}
	for _, g := range groups {
		if ok, err := visible(g.Apps); err != nil {
			rt.internalError(w, "api: list release groups: agent access", err)
			return
		} else if !ok {
			continue
		}
		res := releaseGroupResource{Name: g.Name, Apps: g.Apps, HealthTimeoutSeconds: g.HealthTimeoutSeconds}
		runs, err := s.ListReleaseGroupRuns(r.Context(), g.Name, 1)
		if err != nil {
			rt.internalError(w, "api: list release groups: runs", err)
			return
		}
		if len(runs) > 0 {
			if ok, err := visible(releaseRunApps(runs[0])); err != nil {
				rt.internalError(w, "api: list release groups: agent access", err)
				return
			} else if ok {
				last := toReleaseGroupRun(runs[0])
				res.LastRun = &last
			}
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, pageQueryDefault(w, r, out, ctxListMaxLimit(r.Context())))
}

// handlePutReleaseGroup creates or replaces a group; apps deploy in the order given.
func (rt *Router) handlePutReleaseGroup(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.releaseGroups(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	req, ok := decodeJSON[putReleaseGroupRequest](w, r, 1<<13)
	if !ok {
		return
	}
	if req.HealthTimeoutSeconds == 0 {
		req.HealthTimeoutSeconds = releaseGroupDefaultTimeout
	}
	sorted := slices.Sorted(slices.Values(req.Apps))
	switch {
	case !releaseGroupNamePattern.MatchString(name):
		writeError(w, http.StatusBadRequest, "name must be lowercase letters, digits and dashes")
		return
	case len(req.Apps) == 0 || len(req.Apps) > releaseGroupMaxApps || len(slices.Compact(sorted)) != len(req.Apps):
		writeError(w, http.StatusBadRequest, fmt.Sprintf("apps must list 1 to %d different apps", releaseGroupMaxApps))
		return
	case req.HealthTimeoutSeconds < 10 || req.HealthTimeoutSeconds > releaseGroupMaxTimeout:
		writeError(w, http.StatusBadRequest, "health_timeout_seconds must be 10 to 1800")
		return
	}
	if !rt.authorizeGroupApps(w, r, AbilityDeploy, req.Apps) {
		return
	}
	groups, err := s.ListReleaseGroups(r.Context())
	if err != nil {
		rt.internalError(w, "api: put release group", err)
		return
	}
	// Replacing a group needs rights on what it holds now, too.
	for _, g := range groups {
		if g.Name == name && !rt.authorizeGroupApps(w, r, AbilityDeploy, g.Apps) {
			return
		}
	}
	for _, app := range req.Apps {
		if _, err := rt.apps.GetDesiredService(r.Context(), app); errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusBadRequest, "unknown app: "+app)
			return
		} else if err != nil {
			rt.internalError(w, "api: put release group: load app", err)
			return
		}
	}
	if err := s.SaveReleaseGroup(r.Context(), store.ReleaseGroup{Name: name, Apps: req.Apps, HealthTimeoutSeconds: req.HealthTimeoutSeconds}); err != nil {
		rt.internalError(w, "api: put release group", err)
		return
	}
	writeJSON(w, http.StatusOK, releaseGroupResource{Name: name, Apps: req.Apps, HealthTimeoutSeconds: req.HealthTimeoutSeconds})
}

// handleDeleteReleaseGroup removes a group and its history; apps are untouched.
func (rt *Router) handleDeleteReleaseGroup(w http.ResponseWriter, r *http.Request) {
	s, g, ok := rt.releaseGroup(w, r, AbilityDeploy)
	if !ok {
		return
	}
	last, err := s.ListReleaseGroupRuns(r.Context(), g.Name, 1)
	if err != nil {
		rt.internalError(w, "api: delete release group: last run", err)
		return
	}
	if len(last) > 0 && releaseRunActive(last[0].Status) {
		writeError(w, http.StatusConflict, "a run of this group is in progress, cancel it or wait for it")
		return
	}
	if err := s.DeleteReleaseGroup(r.Context(), g.Name); err != nil {
		rt.internalError(w, "api: delete release group", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleListReleaseGroupRuns returns a group's history, newest first.
func (rt *Router) handleListReleaseGroupRuns(w http.ResponseWriter, r *http.Request) {
	s, g, ok := rt.releaseGroup(w, r, AbilityRead)
	if !ok {
		return
	}
	runs, err := s.ListReleaseGroupRuns(r.Context(), g.Name, releaseGroupRunsShown)
	if err != nil {
		rt.internalError(w, "api: list release group runs", err)
		return
	}
	visible, err := rt.releaseAppsVisible(r)
	if err != nil {
		rt.internalError(w, "api: list release group runs: visibility", err)
		return
	}
	out := make([]releaseGroupRunResource, 0, len(runs))
	for _, run := range runs {
		if ok, err := visible(releaseRunApps(run)); err != nil {
			rt.internalError(w, "api: list release group runs: agent access", err)
			return
		} else if ok {
			out = append(out, toReleaseGroupRun(run))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// releaseGroupPreflight refuses the whole run before anything changes. approved says an approval
// covers this member, which lifts only the protected environment refusal.
func (rt *Router) releaseGroupPreflight(ctx context.Context, app, image string, approved bool) (previous, refusal string, err error) {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return "", "unknown app", nil
	}
	if err != nil {
		return "", "", err
	}
	if msg, err := rt.releaseGroupGates(ctx, *svc, approved); err != nil || msg != "" {
		return "", msg, err
	}
	candidate := *svc
	candidate.Image = image
	if st, msg := rt.checkServiceImageRepo(ctx, candidate); st != 0 {
		return "", msg, nil
	}
	if msg, err := rt.deployPolicyRefusal(ctx, candidate); err != nil || msg != "" {
		return "", msg, err
	}
	if st, msg := rt.enforceImageSignatureFor(ctx, app, image); st != 0 {
		return "", msg, nil
	}
	if _, refusal, err := rt.migrationLintVerdict(ctx, candidate); err != nil {
		return "", "the migration safety check mode could not be read", nil
	} else if refusal != "" {
		return "", refusal, nil
	}
	return svc.Image, "", nil
}

// releaseGroupRollbackRefusal holds a rollback someone asked for to the gates of a single app rollback,
// and to the image the run left: anything newer is not this run's to undo.
func (rt *Router) releaseGroupRollbackRefusal(ctx context.Context, step deploy.GroupStep) (string, error) {
	svc, err := rt.apps.GetDesiredService(ctx, step.App)
	if errors.Is(err, store.ErrServiceNotFound) {
		return "unknown app", nil
	}
	if err != nil {
		return "", err
	}
	if msg, err := rt.releaseGroupGates(ctx, *svc, false); err != nil || msg != "" {
		return msg, err
	}
	return groupImageRefusal(svc.Image, step), nil
}

// releaseGroupGates are the refusals a deploy and a rollback of a group share.
func (rt *Router) releaseGroupGates(ctx context.Context, svc store.DesiredService, approved bool) (string, error) {
	if _, protected, err := rt.scheduledDeployEnvironment(ctx, svc); err != nil {
		return "", err
	} else if protected && !approved {
		return "it is in a protected environment, which needs its own approval", nil
	}
	if frozen, reason, err := rt.freezeCheck(ctx, svc.Name); err != nil {
		return "", err
	} else if frozen {
		return "deploy freeze: " + reason, nil
	}
	if msg := rt.appProtectedReason(ctx, svc.Name); msg != "" {
		return msg, nil
	}
	if running, err := rt.runningDeployAttempt(ctx, svc.Name); err != nil {
		return "", err
	} else if running {
		return "a deploy is already running", nil
	}
	return "", nil
}

// groupImageRefusal refuses to undo an image the run did not deploy. A step without a digest matches any
// digest of its tag.
func groupImageRefusal(current string, step deploy.GroupStep) string {
	if current == step.Previous || step.Deployed != "" && (current == step.Deployed || docker.UnpinImageRef(current) == step.Deployed) {
		return ""
	}
	return "it was deployed again since this run, roll it back on its own"
}

// handleStartReleaseGroupRun releases a group: build the members that name a git ref,
// wait for approval where an environment is protected, then deploy the group
// in order and restore it if any app does not become healthy.
func (rt *Router) handleStartReleaseGroupRun(w http.ResponseWriter, r *http.Request) {
	s, g, ok := rt.releaseGroup(w, r, AbilityDeploy)
	if !ok {
		return
	}
	req, ok := decodeJSON[startReleaseGroupRequest](w, r, 1<<14)
	if !ok {
		return
	}
	for _, m := range []map[string]string{req.Images, req.Refs} {
		for app := range m {
			if !slices.Contains(g.Apps, app) {
				writeError(w, http.StatusBadRequest, app+" is not in this group")
				return
			}
		}
	}
	var steps []deploy.GroupStep
	sources := map[string]releaseBuildSource{}
	needsApproval := false
	for _, app := range g.Apps {
		image, ref := strings.TrimSpace(req.Images[app]), strings.TrimSpace(req.Refs[app])
		if image == "" && ref == "" {
			continue
		}
		if image != "" && ref != "" {
			writeError(w, http.StatusBadRequest, app+": give an image or a git ref, not both")
			return
		}
		step := deploy.GroupStep{App: app, Image: image, Ref: ref, Status: deploy.GroupPending}
		svc, err := rt.apps.GetDesiredService(r.Context(), app)
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusConflict, app+": unknown app")
			return
		}
		if err != nil {
			rt.internalError(w, "api: release group: load app", err, slog.String("name", app))
			return
		}
		_, protected, err := rt.scheduledDeployEnvironment(r.Context(), *svc)
		if err != nil {
			rt.internalError(w, "api: release group: environment", err, slog.String("name", app))
			return
		}
		step.NeedsApproval, needsApproval = protected, needsApproval || protected
		step.Previous = svc.Image
		var refusal string
		if ref != "" {
			src, ok := rt.releaseBuildSourceFor(w, r, *svc)
			if !ok {
				return
			}
			sources[app] = src
			refusal, err = rt.releaseGroupGates(r.Context(), *svc, true)
		} else {
			_, refusal, err = rt.releaseGroupPreflight(r.Context(), app, image, protected)
		}
		if err != nil {
			rt.internalError(w, "api: release group: check app", err, slog.String("name", app))
			return
		}
		if refusal != "" {
			writeError(w, http.StatusConflict, app+": "+refusal)
			return
		}
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		writeError(w, http.StatusBadRequest, "images or refs must name at least one app of the group")
		return
	}
	if needsApproval && rt.deployApprovals == nil {
		writeError(w, http.StatusConflict, "this group has an app in a protected environment and approvals are not configured")
		return
	}
	if len(sources) > 0 || needsApproval {
		rt.launchReleaseGroupBuild(w, r, s, g, steps, sources)
		return
	}
	rt.launchReleaseGroupRun(w, r, s, g, steps, false)
}

// releaseStepRestorable reports a step that may still run what the run shipped. A restart leaves
// the step it cut short as deploying, and a failed restore leaves it failed.
func releaseStepRestorable(st deploy.GroupStep) bool {
	if st.Previous == "" {
		return false
	}
	switch st.Status {
	case deploy.GroupHealthy, deploy.GroupDeploying:
		return true
	default:
		return st.Status == deploy.GroupFailed && st.Deployed != ""
	}
}

// handleRollbackReleaseGroupRun restores every app a run changed to what it ran before it.
func (rt *Router) handleRollbackReleaseGroupRun(w http.ResponseWriter, r *http.Request) {
	s, g, ok := rt.releaseGroup(w, r, AbilityDeploy)
	if !ok {
		return
	}
	run, ok := rt.releaseGroupRun(w, r, s, g, AbilityDeploy)
	if !ok {
		return
	}
	var steps []deploy.GroupStep
	for _, st := range toReleaseGroupRun(*run).Steps {
		if releaseStepRestorable(st) && slices.Contains(g.Apps, st.App) {
			// Runs saved before deployed_image existed only know the image that was asked for.
			step := deploy.GroupStep{App: st.App, Image: st.Previous, Previous: st.Previous, Deployed: cmp.Or(st.Deployed, st.Image), Status: deploy.GroupHealthy}
			refusal, err := rt.releaseGroupRollbackRefusal(r.Context(), step)
			if err != nil {
				rt.internalError(w, "api: release group rollback: check app", err, slog.String("name", st.App))
				return
			}
			if refusal != "" {
				writeError(w, http.StatusConflict, st.App+": "+refusal)
				return
			}
			steps = append(steps, step)
		}
	}
	if len(steps) == 0 {
		writeError(w, http.StatusConflict, "this run changed nothing that can be restored")
		return
	}
	rt.launchReleaseGroupRun(w, r, s, g, steps, true)
}

func releaseRunActive(status string) bool {
	return status == deploy.GroupRunRunning || status == deploy.GroupRunBuilding || status == deploy.GroupRunWaiting
}

// newReleaseGroupRun saves a run in status unless the group already has one in progress.
func (rt *Router) newReleaseGroupRun(w http.ResponseWriter, r *http.Request, s releaseGroupStore, g store.ReleaseGroup, status string, steps []deploy.GroupStep) (store.ReleaseGroupRun, bool) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		rt.internalError(w, "api: release group: run id", err)
		return store.ReleaseGroupRun{}, false
	}
	run := store.ReleaseGroupRun{ID: "rgr_" + hex.EncodeToString(raw), Group: g.Name, Status: status, Actor: rt.actorLabel(r), CreatedAt: time.Now()}
	releaseGroupStart.Lock()
	defer releaseGroupStart.Unlock()
	last, err := s.ListReleaseGroupRuns(r.Context(), g.Name, 1)
	if err != nil {
		rt.internalError(w, "api: release group: last run", err)
		return run, false
	}
	if len(last) > 0 && releaseRunActive(last[0].Status) {
		writeError(w, http.StatusConflict, "a run of this group is already in progress")
		return run, false
	}
	if err := rt.saveReleaseRun(r.Context(), s, &run, steps); err != nil {
		rt.internalError(w, "api: release group: start run", err)
		return run, false
	}
	return run, true
}

// saveReleaseRun logs its own failure. Nothing may be deployed or released on a state that was not saved.
func (rt *Router) saveReleaseRun(ctx context.Context, s releaseGroupStore, run *store.ReleaseGroupRun, steps []deploy.GroupStep) error {
	b, err := json.Marshal(steps)
	if err == nil {
		run.Steps = string(b)
		err = s.SaveReleaseGroupRun(context.WithoutCancel(ctx), *run)
	}
	if err != nil {
		rt.logger.Error("api: release group: save run", slog.String("run", run.ID), slog.String("error", err.Error()))
		return fmt.Errorf("the run could not be saved: %w", err)
	}
	return nil
}

func (rt *Router) launchReleaseGroupRun(w http.ResponseWriter, r *http.Request, s releaseGroupStore, g store.ReleaseGroup, steps []deploy.GroupStep, rollback bool) {
	run, ok := rt.newReleaseGroupRun(w, r, s, g, deploy.GroupRunRunning, steps)
	if !ok {
		return
	}
	started := toReleaseGroupRun(run)
	// The run outlives the request but keeps who asked for it.
	rt.rolloutReleaseGroup(context.WithoutCancel(r.Context()), s, g, run, steps, rollback)
	writeJSON(w, http.StatusAccepted, started)
}

// rolloutReleaseGroup deploys (or restores) the steps in the background and records each change.
func (rt *Router) rolloutReleaseGroup(ctx context.Context, s releaseGroupStore, g store.ReleaseGroup, run store.ReleaseGroupRun, steps []deploy.GroupStep, rollback bool) {
	save := func(all []deploy.GroupStep) error { return rt.saveReleaseRun(ctx, s, &run, all) }
	target := releaseGroupTarget{rt: rt, timeout: time.Duration(g.HealthTimeoutSeconds) * time.Second, asked: rollback,
		onAttempt: func(app, id string) {
			for i := range steps {
				if steps[i].App == app {
					steps[i].AttemptID = id
				}
			}
		}}
	go func() { //nolint:gosec // the run outlives the request
		defer safego.RecoverThen("release group run", func() {
			run.Status, run.FinishedAt = deploy.GroupRunFailed, time.Now()
			_ = save(steps)
		})
		if rollback {
			run.Status = deploy.RestoreGroup(ctx, target, steps, save, steps)
		} else {
			run.Status = deploy.RunGroup(ctx, target, steps, save)
		}
		run.FinishedAt = time.Now()
		_ = save(steps)
		rt.nudgeReconciler()
	}()
}

// releaseGroupTarget deploys through the same path a manual image deploy uses.
type releaseGroupTarget struct {
	rt      *Router
	timeout time.Duration
	// asked is a rollback a person requested. A run undoing its own failure skips the freeze and
	// approval gates, or a freeze that starts midway would keep the broken release up.
	asked bool
	// onAttempt records which deploy attempt a step created.
	onAttempt func(app, id string)
}

// Deploy checks again right before the step: earlier steps can take many minutes.
func (t releaseGroupTarget) Deploy(ctx context.Context, s deploy.GroupStep) (string, error) {
	if s.Rev != 0 {
		svc, err := t.rt.apps.GetDesiredService(ctx, s.App)
		if err != nil {
			return "", fmt.Errorf("load app: %w", err)
		}
		if svc.Rev != s.Rev {
			return "", errors.New("it was edited after approval was asked, start a new run")
		}
	}
	// Members approved earlier may have been recreated while the run waited for the rest.
	if s.ApprovalID != "" {
		a, err := t.rt.deployApprovals.GetDeployApproval(ctx, s.ApprovalID)
		if err != nil {
			return "", fmt.Errorf("load approval: %w", err)
		}
		if err := t.rt.checkApprovalTarget(ctx, a); err != nil {
			return "", err
		}
	}
	if err := t.rt.releaseImageUnchanged(ctx, s); err != nil {
		return "", err
	}
	current, refusal, err := t.rt.releaseGroupPreflight(ctx, s.App, s.Image, s.Approved)
	if err != nil {
		return "", err
	}
	if refusal == "" && current != s.Previous {
		refusal = "it was deployed again since this run started"
	}
	if refusal != "" {
		return "", errors.New(refusal)
	}
	return t.apply(ctx, s.App, s.Image, false)
}

func (t releaseGroupTarget) Restore(ctx context.Context, s deploy.GroupStep) error {
	svc, err := t.rt.apps.GetDesiredService(ctx, s.App)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	refusal := groupImageRefusal(svc.Image, s)
	if t.asked {
		if refusal, err = t.rt.releaseGroupRollbackRefusal(ctx, s); err != nil {
			return err
		}
	}
	if refusal != "" {
		return errors.New(refusal)
	}
	if svc.Image == s.Previous {
		return nil
	}
	_, err = t.apply(ctx, s.App, s.Previous, true)
	return err
}

// apply returns the image the app was saved with, also when it then does not become healthy.
func (t releaseGroupTarget) apply(ctx context.Context, app, image string, rollback bool) (string, error) {
	rt := t.rt
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return "", fmt.Errorf("load app: %w", err)
	}
	next := *svc
	next.Image = image
	refusal, contractDone := rt.envContractDeployRefusal(ctx, &next, appEventActorSystem)
	if refusal != "" {
		return "", errors.New(refusal)
	}
	var attemptID string
	updated, err := rt.executeConfirmedDeploy(ctx, *svc, image, confirmedDeployOptions{reason: "release group", attemptID: &attemptID, rollback: rollback})
	if err != nil {
		return "", err
	}
	contractDone()
	if t.onAttempt != nil && !rollback {
		t.onAttempt(app, attemptID)
	}
	rt.nudgeReconciler()
	return updated.Image, t.waitHealthy(ctx, app, attemptID)
}

func (t releaseGroupTarget) waitHealthy(ctx context.Context, app, attemptID string) error {
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	tick := time.NewTicker(releaseGroupPoll)
	defer tick.Stop()
	for {
		attempt, latest, found, err := t.rt.findDeployAttempt(ctx, app, attemptID)
		if err == nil && found {
			conds, cerr := t.rt.deploys.GetConditions(ctx, applicationControllerName(app))
			if cerr == nil {
				switch outcome := computeDeployOutcome(attempt, latest, conds); outcome {
				case OutcomeHealthy, OutcomeStopped:
					return nil
				case OutcomeInProgress:
				default:
					return fmt.Errorf("deploy %s: %s", outcome, deployOutcomeReason(attempt, outcome, conds))
				}
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("not healthy after %s", t.timeout)
		case <-tick.C:
		}
	}
}

// findDeployAttempt returns attempt id of app, or its newest one when id is not in the history.
func (rt *Router) findDeployAttempt(ctx context.Context, app, id string) (attempt store.DeployAttempt, latest, found bool, err error) {
	n := 0
	err = rt.walkDeployAttempts(ctx, app, func(a store.DeployAttempt) bool {
		match := a.ID == id
		if n == 0 || match {
			attempt, latest, found = a, n == 0, true
		}
		n++
		return match
	})
	return attempt, latest, found, err
}

// RecoverReleaseGroupRuns closes runs a restart interrupted; nothing is retried.
func (rt *Router) RecoverReleaseGroupRuns(ctx context.Context) {
	s, ok := rt.gitSources.(releaseGroupStore)
	if !ok {
		return
	}
	if err := s.InterruptReleaseGroupRuns(ctx, time.Now()); err != nil {
		rt.logger.Warn("api: release groups: close interrupted runs", slog.String("error", err.Error()))
	}
}
