package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const conditionalPromoteMaxHealthy = 7 * 24 * time.Hour

// conditionalPromotionStore is satisfied by *store.DB.
type conditionalPromotionStore interface {
	SaveConditionalPromotion(ctx context.Context, id string, healthy time.Duration, at time.Time) error
	GetConditionalPromotionHealthy(ctx context.Context, id string) (time.Duration, bool, error)
}

type conditionalPromoteRequest struct {
	To             string `json:"to"`
	Target         string `json:"target,omitempty"`
	RunAt          string `json:"run_at"`
	HealthyMinutes int    `json:"healthy_minutes"`
	IncludeEnv     bool   `json:"include_env,omitempty"`
	Confirm        bool   `json:"confirm,omitempty"`
}

// handleConditionalPromote schedules a promotion that runs only if the app stays healthy.
// handleConditionalPromote handles POST /api/v1/apps/{name}/promote/conditional: promote at
// run_at only if this app stays healthy until then.
func (rt *Router) handleConditionalPromote(w http.ResponseWriter, r *http.Request) {
	// ref: e3a0ce76f9f0
	name := r.PathValue("name")
	cs, ok := rt.scheduledDeploys.(conditionalPromotionStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "conditional promotions are not configured on this control plane")
		return
	}
	req, ok := decodeJSON[conditionalPromoteRequest](w, r, 1<<12)
	if !ok {
		return
	}
	healthy := time.Duration(req.HealthyMinutes) * time.Minute
	if healthy < 0 || healthy > conditionalPromoteMaxHealthy {
		writeError(w, http.StatusBadRequest, "healthy_minutes must be between 0 and 10080")
		return
	}
	if strings.TrimSpace(req.RunAt) == "" {
		writeError(w, http.StatusBadRequest, "run_at is required")
		return
	}
	sched, ok := rt.promotionScheduleFor(w, r, req.RunAt, false)
	if !ok {
		return
	}
	res, ok := rt.resolvePromotion(w, r, name, req.To, req.Target)
	if !ok {
		return
	}
	if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusForbidden, "your account lacks the required ability on the target app (needs "+AbilityDeploy+")"), appRef(res.target.Name)) {
		return
	}
	if promoteNeedsConfirmation(res.env, req.Confirm) {
		writeEnvironmentConfirmationRequired(w, res.env)
		return
	}
	image, releaseID := rt.promotionHoldImage(r.Context(), res.source, rt.promotionRelease(r.Context(), res.source))
	refusal, err := rt.scheduledPromotionRefusal(r.Context(), *sched, res, image, sched.runAt)
	if err != nil {
		rt.internalError(w, "api: conditional promotion: check failed", err, slog.String("source", name))
		return
	}
	if refusal.reason != "" {
		writeError(w, refusal.status, refusal.reason)
		return
	}
	gateTarget := envContractTarget(&res.target)
	if req.IncludeEnv {
		applyPromoteEnv(gateTarget, res.source, buildPromoteDiff(res.source, res.target))
	}
	if _, ok := rt.envContractDeployGuard(w, r, gateTarget, false); !ok {
		return
	}
	created, err := rt.saveScheduledPromotion(r, *sched, res, image, releaseID, req.IncludeEnv, "")
	if err != nil {
		rt.internalError(w, "api: conditional promotion failed", err, slog.String("source", name))
		return
	}
	if err := cs.SaveConditionalPromotion(r.Context(), created.ID, healthy, time.Now()); err != nil {
		// Without its condition the promotion would run unchecked, so it is canceled.
		if _, cerr := rt.scheduledDeploys.CancelScheduledDeploy(r.Context(), created.ServiceName, created.ID, time.Now()); cerr != nil {
			err = errors.Join(err, cerr)
		}
		rt.internalError(w, "api: conditional promotion: save condition failed", err, slog.String("source", name))
		return
	}
	out := toScheduledDeployResource(created)
	writeJSON(w, http.StatusAccepted, deployTriggerResult{Scheduled: &out})
}

// CheckPromotionCondition says why a waiting promotion may no longer run; it satisfies
// scheduledeploy.ConditionCheck.
func (rt *Router) CheckPromotionCondition(ctx context.Context, c store.ConditionalPromotion) (string, error) {
	source, err := rt.apps.GetDesiredService(ctx, c.Deploy.SourceApp)
	if errors.Is(err, store.ErrServiceNotFound) {
		return "the source app no longer exists", nil
	}
	if err != nil {
		return "", fmt.Errorf("load source app: %w", err)
	}
	blockers, err := rt.promoteBlockers(ctx, *source)
	if err != nil {
		return "", err
	}
	if len(blockers) > 0 {
		return strings.Join(blockers, "; "), nil
	}
	if !rt.sourceRunsScheduledImage(ctx, *source, c.Deploy) {
		return "the source app was redeployed since this was scheduled", nil
	}
	return "", nil
}

// conditionalPromotionRefusal is the run time check: the conditions once more, plus the healthy time.
func (rt *Router) conditionalPromotionRefusal(ctx context.Context, d store.ScheduledDeploy) (string, error) {
	cs, ok := rt.scheduledDeploys.(conditionalPromotionStore)
	if !ok {
		return "", nil
	}
	healthy, ok, err := cs.GetConditionalPromotionHealthy(ctx, d.ID)
	if err != nil || !ok {
		return "", err
	}
	why, err := rt.CheckPromotionCondition(ctx, store.ConditionalPromotion{Deploy: d})
	if err != nil || why != "" || healthy < time.Second {
		return why, err
	}
	st, ok := rt.apps.(PromoteSoakStore)
	if !ok {
		return "", errors.New("this store cannot measure healthy time")
	}
	s, err := EvaluatePromoteSoak(ctx, st, d.SourceApp, healthy, time.Now())
	if err != nil {
		return "", err
	}
	if s.RemainingSeconds > 0 {
		return fmt.Sprintf("the source app has not been healthy for %s", healthy), nil
	}
	return "", nil
}
