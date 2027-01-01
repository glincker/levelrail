package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/rolloutpolicy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// rolloutResource is GET /api/v1/apps/{name}/rollout: the saved policy,
// what it resolves to for the current replica count, and live progress.
type rolloutResource struct {
	App      string                  `json:"app"`
	Strategy string                  `json:"strategy"`
	Replicas int                     `json:"replicas"`
	Policy   rolloutpolicy.Policy    `json:"policy"`
	Resolved rolloutpolicy.Resolved  `json:"resolved"`
	Progress *rolloutpolicy.Progress `json:"progress"`
}

// handleGetRollout handles GET /api/v1/apps/{name}/rollout.
func (rt *Router) handleGetRollout(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: rollout: load app failed", err, slog.String("name", name))
		return
	}
	pol, err := rt.rolloutPolicy(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: rollout: load policy failed", err, slog.String("name", name))
		return
	}
	replicas := max(svc.Replicas, store.DefaultReplicas)
	res := rolloutResource{
		App: name, Strategy: svc.Strategy, Replicas: replicas, Policy: pol,
		Resolved: rolloutpolicy.Resolve(pol, rolloutpolicy.OSEnv, replicas),
	}
	if p, ok := rolloutpolicy.Lookup(name); ok {
		res.Progress = &p
	}
	writeJSON(w, http.StatusOK, res)
}

// rolloutPolicyWriter is what an app store needs to persist a rollout policy.
type rolloutPolicyWriter interface {
	SetRolloutPolicy(ctx context.Context, p store.RolloutPolicy) error
	DeleteRolloutPolicy(ctx context.Context, serviceName string) error
}

// rolloutPolicyUpdate shadows the timing fields so an omitted one keeps its saved value.
type rolloutPolicyUpdate struct {
	rolloutpolicy.Policy
	ProgressDeadline *string `json:"progress_deadline,omitempty"`
	MinReady         *string `json:"min_ready,omitempty"`
	DrainDelay       *string `json:"drain_delay,omitempty"`
}

func (u rolloutPolicyUpdate) merge(prev rolloutpolicy.Policy) rolloutpolicy.Policy {
	out := u.Policy
	out.ProgressDeadline, out.MinReady, out.DrainDelay = prev.ProgressDeadline, prev.MinReady, prev.DrainDelay
	if u.ProgressDeadline != nil {
		out.ProgressDeadline = *u.ProgressDeadline
	}
	if u.MinReady != nil {
		out.MinReady = *u.MinReady
	}
	if u.DrainDelay != nil {
		out.DrainDelay = *u.DrainDelay
	}
	return out
}

// handlePutRollout handles PUT /api/v1/apps/{name}/rollout: it replaces the
// saved replica budget; omitted timing fields stay as saved.
func (rt *Router) handlePutRollout(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	w2, ok := rt.apps.(rolloutPolicyWriter)
	if !ok {
		writeError(w, http.StatusNotImplemented, "rollout policies are not available")
		return
	}
	var upd rolloutPolicyUpdate
	if !decodeReq(w, r, &upd) {
		return
	}
	prev, err := rt.rolloutPolicy(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: set rollout policy: load failed", err, slog.String("name", name))
		return
	}
	req := upd.merge(prev)
	if err := (&spec.Rollout{MaxSurge: req.MaxSurge, MaxUnavailable: req.MaxUnavailable, MinAvailable: req.MinAvailable, ProgressDeadline: req.ProgressDeadline, MinReady: req.MinReady, DrainDelay: req.DrainDelay}).Validate(name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !rt.appExists(w, r, name) {
		return
	}
	err = w2.SetRolloutPolicy(r.Context(), store.RolloutPolicy{ServiceName: name, MaxSurge: req.MaxSurge, MaxUnavailable: req.MaxUnavailable, MinAvailable: req.MinAvailable, ProgressDeadline: req.ProgressDeadline, MinReady: req.MinReady, DrainDelay: req.DrainDelay})
	if err != nil {
		rt.internalError(w, "api: set rollout policy failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, req)
}

// handleDeleteRollout handles DELETE /api/v1/apps/{name}/rollout: the app
// goes back to the env defaults.
func (rt *Router) handleDeleteRollout(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	w2, ok := rt.apps.(rolloutPolicyWriter)
	if !ok {
		writeError(w, http.StatusNotImplemented, "rollout policies are not available")
		return
	}
	if !rt.appExists(w, r, name) {
		return
	}
	if err := w2.DeleteRolloutPolicy(r.Context(), name); err != nil {
		rt.internalError(w, "api: clear rollout policy failed", err, slog.String("name", name))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePauseRollout handles POST /api/v1/apps/{name}/rollout/pause: the
// rolling deploy stops before its next wave until it is resumed.
func (rt *Router) handlePauseRollout(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !rt.appExists(w, r, name) {
		return
	}
	p, ok := rolloutpolicy.RequestPause(name)
	if !ok {
		writeError(w, http.StatusConflict, "no rolling deploy is in progress for this app")
		return
	}
	rt.persistRolloutProgress(r.Context(), name, p)
	writeJSON(w, http.StatusOK, p)
}

// handleResumeRollout handles POST /api/v1/apps/{name}/rollout/resume.
func (rt *Router) handleResumeRollout(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !rt.appExists(w, r, name) {
		return
	}
	p, ok := rolloutpolicy.Resume(name)
	if !ok {
		writeError(w, http.StatusConflict, "this app's rollout is not paused")
		return
	}
	rt.persistRolloutProgress(r.Context(), name, p)
	writeJSON(w, http.StatusOK, p)
}

// handleAbortRollout handles POST /api/v1/apps/{name}/rollout/abort: rolls the
// app back to the newest succeeded deploy before the current one, which also
// ends a paused hold because the hold is tied to the release being rolled out.
func (rt *Router) handleAbortRollout(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !rt.appExists(w, r, name) {
		return
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: rollout abort: list deploys failed", err, slog.String("name", name))
		return
	}
	for i, a := range attempts {
		if i == 0 || a.Status != store.DeployAttemptStatusSucceeded {
			continue
		}
		r.SetPathValue("deployId", a.ID)
		rt.handleRollbackToDeploy(w, r)
		return
	}
	writeError(w, http.StatusConflict, "no earlier succeeded deploy to roll back to")
}

// persistRolloutProgress keeps a pause across a restart; a failed save only
// costs that, so it is logged and not returned.
func (rt *Router) persistRolloutProgress(ctx context.Context, name string, p rolloutpolicy.Progress) {
	ps, ok := rt.apps.(application.RolloutProgressStore)
	if !ok {
		return
	}
	raw, err := json.Marshal(p)
	if err == nil {
		err = ps.SaveRolloutProgress(ctx, name, raw)
	}
	if err != nil {
		rt.logger.Warn("api: rollout progress not saved", slog.String("name", name), slog.String("error", err.Error()))
	}
}

func (rt *Router) rolloutPolicy(ctx context.Context, name string) (rolloutpolicy.Policy, error) {
	src, ok := rt.apps.(application.RolloutPolicySource)
	if !ok {
		return rolloutpolicy.Policy{}, nil
	}
	p, _, err := src.GetRolloutPolicy(ctx, name)
	if err != nil {
		return rolloutpolicy.Policy{}, err
	}
	return rolloutpolicy.Policy{MaxSurge: p.MaxSurge, MaxUnavailable: p.MaxUnavailable, MinAvailable: p.MinAvailable, ProgressDeadline: p.ProgressDeadline, MinReady: p.MinReady, DrainDelay: p.DrainDelay}, nil
}

// Voluntary disruptions the min_available budget guards.
const (
	disruptionRestart = "restart"
	disruptionStop    = "stop"
	disruptionDrain   = "node drain"
)

// checkDisruption refuses action on svc when it would take more replicas
// down at once than rollout.min_available allows; ?force=true overrides.
func (rt *Router) checkDisruption(r *http.Request, svc store.DesiredService, action string) error {
	if r.URL.Query().Get("force") == "true" {
		return nil
	}
	pol, err := rt.rolloutPolicy(r.Context(), svc.Name)
	if err != nil {
		return nil //nolint:nilerr // an unreadable budget must not block an operator's own action
	}
	replicas := max(svc.Replicas, store.DefaultReplicas)
	removing := replicas
	if action == disruptionRestart {
		res := rolloutpolicy.Resolve(pol, rolloutpolicy.OSEnv, replicas)
		switch svc.Strategy {
		case spec.StrategyBlueGreen, spec.StrategyCanary, "":
			removing = 0 // the new set is proven ready before the old one retires
		case spec.StrategyRolling:
			removing = res.MaxUnavailable
		}
	}
	return rolloutpolicy.Guard(svc.Name, action, pol, rolloutpolicy.OSEnv, replicas, replicas, removing)
}

// writeDisruption writes 409 for a budget breach and reports whether it did.
func writeDisruption(w http.ResponseWriter, err error) bool {
	var de *rolloutpolicy.DisruptionError
	if !errors.As(err, &de) {
		return false
	}
	writeError(w, http.StatusConflict, de.Error()+" (or retry with force=true to override)")
	return true
}

// refuseDrainBudget writes 409 when draining the node would stop an app
// below its min_available (500 if its apps cannot be listed), and reports whether it wrote.
func (rt *Router) refuseDrainBudget(w http.ResponseWriter, r *http.Request) bool {
	services, err := rt.apps.ListDesiredServicesByNode(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.internalError(w, "api: drain node: list apps failed", err, slog.String("node_id", r.PathValue("id")))
		return true
	}
	for _, svc := range services {
		if svc.Suspended {
			continue
		}
		if writeDisruption(w, rt.checkDisruption(r, svc, disruptionDrain)) {
			return true
		}
	}
	return false
}
