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
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	releaseGroupMaxApps        = 20
	releaseGroupDefaultTimeout = 300
	releaseGroupMaxTimeout     = 1800
	releaseGroupRunsShown      = 30
)

var (
	releaseGroupNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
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
}

func (rt *Router) releaseGroups(w http.ResponseWriter) (releaseGroupStore, bool) {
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
	if !rt.authorizeGroupApps(w, r, ability, groups[i].Apps) {
		return nil, store.ReleaseGroup{}, false
	}
	return s, groups[i], true
}

func (rt *Router) authorizeGroupApps(w http.ResponseWriter, r *http.Request, ability string, apps []string) bool {
	refs := make([]resourceRef, 0, len(apps))
	for _, a := range apps {
		refs = append(refs, appRef(a))
	}
	return rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusForbidden, "your account lacks the "+ability+" ability on every app of this group"), refs...)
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
	visible, err := rt.visibleAppNames(r)
	if err != nil {
		rt.internalError(w, "api: list release groups: visibility", err)
		return
	}
	out := []releaseGroupResource{}
	for _, g := range groups {
		if visible != nil && slices.ContainsFunc(g.Apps, func(a string) bool { return !slices.Contains(visible, a) }) {
			continue
		}
		res := releaseGroupResource{Name: g.Name, Apps: g.Apps, HealthTimeoutSeconds: g.HealthTimeoutSeconds}
		runs, err := s.ListReleaseGroupRuns(r.Context(), g.Name, 1)
		if err != nil {
			rt.internalError(w, "api: list release groups: runs", err)
			return
		}
		if len(runs) > 0 {
			last := toReleaseGroupRun(runs[0])
			res.LastRun = &last
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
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
	out := make([]releaseGroupRunResource, 0, len(runs))
	for _, run := range runs {
		out = append(out, toReleaseGroupRun(run))
	}
	writeJSON(w, http.StatusOK, out)
}

// releaseGroupPreflight refuses the whole run before anything changes.
func (rt *Router) releaseGroupPreflight(ctx context.Context, app, image string) (previous, refusal string, err error) {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return "", "unknown app", nil
	}
	if err != nil {
		return "", "", err
	}
	if msg, err := rt.releaseGroupGates(ctx, *svc); err != nil || msg != "" {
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
	if msg, err := rt.releaseGroupGates(ctx, *svc); err != nil || msg != "" {
		return msg, err
	}
	return groupImageRefusal(svc.Image, step), nil
}

// releaseGroupGates are the refusals a deploy and a rollback of a group share.
func (rt *Router) releaseGroupGates(ctx context.Context, svc store.DesiredService) (string, error) {
	if _, protected, err := rt.scheduledDeployEnvironment(ctx, svc); err != nil {
		return "", err
	} else if protected {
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
	if rt.hasRunningDeployAttempt(ctx, svc.Name) {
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

// handleStartReleaseGroupRun deploys a release group in order.
// handleStartReleaseGroupRun handles POST /api/v1/release-groups/{name}/runs: deploy the
// group in order, and restore it if any app does not become healthy.
func (rt *Router) handleStartReleaseGroupRun(w http.ResponseWriter, r *http.Request) {
	s, g, ok := rt.releaseGroup(w, r, AbilityDeploy)
	if !ok {
		return
	}
	req, ok := decodeJSON[startReleaseGroupRequest](w, r, 1<<14)
	if !ok {
		return
	}
	for app := range req.Images {
		if !slices.Contains(g.Apps, app) {
			writeError(w, http.StatusBadRequest, app+" is not in this group")
			return
		}
	}
	var steps []deploy.GroupStep
	for _, app := range g.Apps {
		image := strings.TrimSpace(req.Images[app])
		if image == "" {
			continue
		}
		previous, refusal, err := rt.releaseGroupPreflight(r.Context(), app, image)
		if err != nil {
			rt.internalError(w, "api: release group: check app", err, slog.String("name", app))
			return
		}
		if refusal != "" {
			writeError(w, http.StatusConflict, app+": "+refusal)
			return
		}
		steps = append(steps, deploy.GroupStep{App: app, Image: image, Previous: previous, Status: deploy.GroupPending})
	}
	if len(steps) == 0 {
		writeError(w, http.StatusBadRequest, "images must name at least one app of the group")
		return
	}
	rt.launchReleaseGroupRun(w, r, s, g, steps, false)
}

// handleRollbackReleaseGroupRun restores every app a run changed to what it ran before it.
func (rt *Router) handleRollbackReleaseGroupRun(w http.ResponseWriter, r *http.Request) {
	s, g, ok := rt.releaseGroup(w, r, AbilityDeploy)
	if !ok {
		return
	}
	run, err := s.GetReleaseGroupRun(r.Context(), g.Name, r.PathValue("id"))
	if err != nil {
		rt.internalError(w, "api: release group rollback: load run", err)
		return
	}
	if run == nil {
		writeError(w, http.StatusNotFound, "run not found")
		return
	}
	var steps []deploy.GroupStep
	for _, st := range toReleaseGroupRun(*run).Steps {
		if st.Status == deploy.GroupHealthy && st.Previous != "" && slices.Contains(g.Apps, st.App) {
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

func (rt *Router) launchReleaseGroupRun(w http.ResponseWriter, r *http.Request, s releaseGroupStore, g store.ReleaseGroup, steps []deploy.GroupStep, rollback bool) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		rt.internalError(w, "api: release group: run id", err)
		return
	}
	run := store.ReleaseGroupRun{ID: "rgr_" + hex.EncodeToString(raw), Group: g.Name, Status: deploy.GroupRunRunning, Actor: rt.actorLabel(r), CreatedAt: time.Now()}
	releaseGroupStart.Lock()
	defer releaseGroupStart.Unlock()
	last, err := s.ListReleaseGroupRuns(r.Context(), g.Name, 1)
	if err != nil {
		rt.internalError(w, "api: release group: last run", err)
		return
	}
	if len(last) > 0 && last[0].Status == deploy.GroupRunRunning {
		writeError(w, http.StatusConflict, "a run of this group is already in progress")
		return
	}
	// The run outlives the request but keeps who asked for it.
	ctx := context.WithoutCancel(r.Context())
	save := func(all []deploy.GroupStep) {
		b, err := json.Marshal(all)
		if err != nil {
			return
		}
		run.Steps = string(b)
		if err := s.SaveReleaseGroupRun(ctx, run); err != nil {
			rt.logger.Warn("api: release group: save run", slog.String("run", run.ID), slog.String("error", err.Error()))
		}
	}
	save(steps)
	started := toReleaseGroupRun(run)
	target := releaseGroupTarget{rt: rt, timeout: time.Duration(g.HealthTimeoutSeconds) * time.Second, asked: rollback}
	go func() { //nolint:gosec // the run outlives the request
		if rollback {
			run.Status = deploy.RestoreGroup(ctx, target, steps, save, steps)
		} else {
			run.Status = deploy.RunGroup(ctx, target, steps, save)
		}
		run.FinishedAt = time.Now()
		save(steps)
		rt.nudgeReconciler()
	}()
	writeJSON(w, http.StatusAccepted, started)
}

// releaseGroupTarget deploys through the same path a manual image deploy uses.
type releaseGroupTarget struct {
	rt      *Router
	timeout time.Duration
	// asked is a rollback a person requested. A run undoing its own failure skips the freeze and
	// approval gates, or a freeze that starts midway would keep the broken release up.
	asked bool
}

// Deploy checks again right before the step: earlier steps can take many minutes.
func (t releaseGroupTarget) Deploy(ctx context.Context, s deploy.GroupStep) (string, error) {
	current, refusal, err := t.rt.releaseGroupPreflight(ctx, s.App, s.Image)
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
