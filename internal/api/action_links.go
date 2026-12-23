package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

// WithActionLinks enables the signed Roll back and Mute links in chat messages; nil keeps the routes answering 404.
func WithActionLinks(l *alerting.ActionLinks) Option {
	// ref: f75792c876bb
	return func(rt *Router) { rt.actionLinks = l }
}

type actionLinkResource struct {
	Action    string    `json:"action"`
	App       string    `json:"app"`
	Ref       string    `json:"ref"`
	ExpiresAt time.Time `json:"expires_at"`
	// TargetDeployID and TargetImage name the release a rollback link returns to; empty for mute links and when there is nothing to roll back.
	TargetDeployID string `json:"target_deploy_id,omitempty"`
	TargetImage    string `json:"target_image,omitempty"`
}

type actionLinkRequest struct {
	Token string `json:"token"`
}

var errNoRollbackTarget = errors.New("nothing to roll back: this deploy is not what the app runs now")

// rollbackTargetFor finds the release that was live before the failed deploy, but only while that deploy still made the app's current state.
func (rt *Router) rollbackTargetFor(ctx context.Context, app, failedID string) (id, image string, err error) {
	if rt.deployAttempts == nil || rt.apps == nil {
		return "", "", errNoRollbackTarget
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return "", "", errNoRollbackTarget
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return "", "", err
	}
	sort.SliceStable(attempts, func(i, j int) bool { return attempts[i].StartedAt.After(attempts[j].StartedAt) })
	var failed *store.DeployAttempt
	for i := range attempts {
		if attempts[i].ID == failedID {
			failed = &attempts[i]
			break
		}
	}
	if failed == nil || unpinnedRef(failed.Image) != unpinnedRef(svc.Image) {
		return "", "", errNoRollbackTarget
	}
	for _, a := range attempts {
		if a.ID != failed.ID && a.Status == store.DeployAttemptStatusSucceeded && a.Image != "" &&
			a.StartedAt.Before(failed.StartedAt) && unpinnedRef(a.Image) != unpinnedRef(svc.Image) {
			return a.ID, a.Image, nil
		}
	}
	return "", "", errNoRollbackTarget
}

// withTarget fills the rollback target on a verified link; mute links pass through.
func (rt *Router) withTarget(ctx context.Context, res actionLinkResource) (actionLinkResource, error) {
	if res.Action != alerting.ActionLinkRollback {
		return res, nil
	}
	id, image, err := rt.rollbackTargetFor(ctx, res.App, res.Ref)
	res.TargetDeployID, res.TargetImage = id, image
	return res, err
}

func (rt *Router) registerActionLinkRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/apps/{name}/action-links/inspect", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleInspectActionLink))
	// The ability is the one the follow-up action needs, so the redeem is refused for a caller who could not perform it.
	mux.HandleFunc("POST /api/v1/apps/{name}/action-links/rollback/redeem", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleRedeemActionLink(alerting.ActionLinkRollback)))
	mux.HandleFunc("POST /api/v1/apps/{name}/action-links/mute/redeem", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleRedeemActionLink(alerting.ActionLinkMute)))
}

// writeActionLinkError gives one plain message per failure and never says which check failed beyond expired or used.
func writeActionLinkError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, alerting.ErrActionLinkExpired):
		writeError(w, http.StatusGone, "this link has expired")
	case errors.Is(err, alerting.ErrActionLinkUsed):
		writeError(w, http.StatusGone, "this link was already used")
	case errors.Is(err, alerting.ErrActionLinkOff):
		writeError(w, http.StatusNotFound, "action links are turned off")
	case errors.Is(err, alerting.ErrActionLinkUnavailable):
		w.Header().Set("Retry-After", "5")
		writeError(w, http.StatusServiceUnavailable, "this link could not be checked right now, try again in a moment")
	default:
		writeError(w, http.StatusBadRequest, "this link is not valid")
	}
}

// The token travels in the body so it stays out of access logs and referrers.
func (rt *Router) handleInspectActionLink(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[actionLinkRequest](w, r, 1<<12)
	if !ok {
		return
	}
	c, err := rt.actionLinks.Verify(r.Context(), req.Token)
	if err != nil || c.App != r.PathValue("name") {
		if err == nil {
			err = alerting.ErrActionLinkInvalid
		}
		writeActionLinkError(w, err)
		return
	}
	// A missing target is not an error here: the page shows the plain message and offers no button.
	res, _ := rt.withTarget(r.Context(), actionLinkResource{Action: c.Action, App: c.App, Ref: c.Ref, ExpiresAt: c.Expires})
	writeJSON(w, http.StatusOK, res)
}

// Redeeming spends the link and returns its target; the dashboard then calls the normal rollback or silence endpoint.
func (rt *Router) handleRedeemActionLink(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, ok := decodeJSON[actionLinkRequest](w, r, 1<<12)
		if !ok {
			return
		}
		c, err := rt.actionLinks.Verify(r.Context(), req.Token)
		if err == nil && (c.Action != action || c.App != r.PathValue("name")) {
			err = alerting.ErrActionLinkInvalid
		}
		if err != nil {
			writeActionLinkError(w, err)
			return
		}
		// Resolved before the link is spent, so a refusal leaves it usable once the state changes.
		res, terr := rt.withTarget(r.Context(), actionLinkResource{Action: c.Action, App: c.App, Ref: c.Ref, ExpiresAt: c.Expires})
		if errors.Is(terr, errNoRollbackTarget) {
			writeError(w, http.StatusConflict, terr.Error())
			return
		}
		if terr != nil {
			rt.internalError(w, "api: action link: resolve rollback target failed", terr)
			return
		}
		if _, err = rt.actionLinks.Consume(r.Context(), req.Token); err != nil {
			writeActionLinkError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}
