package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/store"
)

type autoPromoteLast struct {
	At             string `json:"at"`
	TargetApp      string `json:"target_app"`
	Result         string `json:"result"`
	Detail         string `json:"detail,omitempty"`
	ApprovalID     string `json:"approval_id,omitempty"`
	ApprovalStatus string `json:"approval_status,omitempty"`
}

type autoPromoteResource struct {
	App             string       `json:"app"`
	Enabled         bool         `json:"enabled"`
	TargetApp       string       `json:"target_app,omitempty"`
	Environment     string       `json:"environment,omitempty"`
	NeedsApproval   bool         `json:"needs_approval"`
	RequiredSeconds int64        `json:"required_seconds"`
	Soak            *PromoteSoak `json:"soak,omitempty"`
	// Waiting is why the current release has not moved yet, empty when it is about to.
	Waiting string           `json:"waiting,omitempty"`
	Detail  string           `json:"detail,omitempty"`
	Last    *autoPromoteLast `json:"last,omitempty"`
}

type autoPromoteRequest struct {
	Enabled *bool  `json:"enabled"`
	Target  string `json:"target,omitempty"`
}

const (
	autoPromoteWaitNoTarget = "no_target"
	autoPromoteWaitGaveUp   = "gave_up"
)

func (rt *Router) autoPromoteStore(w http.ResponseWriter) (autoPromoteStore, bool) {
	// ref: 7fcb4ae1f2ca
	st, ok := rt.apps.(autoPromoteStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "auto-promote is not available")
	}
	return st, ok
}

// handleGetAutoPromote reports the switch, the current release's soak and the last automatic promotion.
func (rt *Router) handleGetAutoPromote(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if st, ok := rt.autoPromoteStore(w); ok {
		rt.writeAutoPromote(w, r, st, name)
	}
}

// handlePutAutoPromote turns auto-promote on or off; turning it on needs deploy on the target too.
func (rt *Router) handlePutAutoPromote(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	st, ok := rt.autoPromoteStore(w)
	if !ok {
		return
	}
	var req autoPromoteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return
	}
	cur, err := st.GetAppAutoPromote(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: auto-promote: load failed", err, slog.String("name", name))
		return
	}
	next := store.AppAutoPromote{AppName: name}
	if cur != nil {
		next = *cur
	}
	next.Enabled = *req.Enabled
	if next.Enabled {
		res, ok := rt.resolvePromotion(w, r, name, promoteNextEnvironment, req.Target)
		if !ok {
			return
		}
		if res.target.EnvironmentID != res.env.ID {
			writePromoteRefusal(w, http.StatusBadRequest, "auto_promote_target_wrong_environment", res.env.Name, "target app "+res.target.Name+" is not in "+res.env.Name+", the next environment after this app's own")
			return
		}
		source, err := rt.environments.GetEnvironment(r.Context(), res.source.EnvironmentID)
		if err != nil {
			rt.internalError(w, "api: auto-promote: load environment failed", err, slog.String("name", name))
			return
		}
		if productionLike(source) {
			writePromoteRefusal(w, http.StatusBadRequest, "auto_promote_production_source", source.Name, "auto-promote is only for apps in a non-production environment")
			return
		}
		if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusForbidden, "your account lacks the required ability on the target app (needs "+AbilityDeploy+")"), appRef(res.target.Name)) {
			return
		}
		if rt.refuseBindMountRun(w, r, res.target.BindMounts, true) {
			return
		}
		actorType, actorID, actorName, ok := rt.currentActor(r)
		if !ok || (actorType != store.PrincipalTypeUser && actorType != store.PrincipalTypeToken) {
			writePromoteRefusal(w, http.StatusForbidden, "auto_promote_credential", res.env.Name, "auto-promote must be turned on by a user or an API token")
			return
		}
		next.TargetApp, next.EnabledByType, next.EnabledByID, next.EnabledByName = res.target.Name, actorType, actorID, actorName
		allowed, err := rt.autoPromoteAllowed(r.Context(), next, res.env.ID)
		if err != nil {
			rt.internalError(w, "api: auto-promote: check caller failed", err, slog.String("name", name))
			return
		}
		if !allowed {
			writePromoteRefusal(w, http.StatusForbidden, "auto_promote_credential", res.env.Name, "this credential cannot keep promoting on its own; use a user account or a non-agent token with deploy on both apps")
			return
		}
	}
	if err := st.SaveAppAutoPromote(r.Context(), next); err != nil {
		rt.internalError(w, "api: auto-promote: save failed", err, slog.String("name", name))
		return
	}
	title := "Auto-promote turned off"
	if next.Enabled {
		title = "Auto-promote turned on"
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventConfigChange, Title: title, Detail: next.TargetApp})
	rt.writeAutoPromote(w, r, st, name)
}

func (rt *Router) writeAutoPromote(w http.ResponseWriter, r *http.Request, st autoPromoteStore, name string) {
	ctx := r.Context()
	if _, err := rt.apps.GetDesiredService(ctx, name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	s, err := st.GetAppAutoPromote(ctx, name)
	if err != nil {
		rt.internalError(w, "api: auto-promote: load failed", err, slog.String("name", name))
		return
	}
	out := autoPromoteResource{App: name, RequiredSeconds: int64(rt.autoPromoteSoakRequired(ctx).Seconds())}
	if s == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	out.Enabled = s.Enabled
	if s.LastResult != "" {
		out.Last = &autoPromoteLast{At: s.LastAt, TargetApp: s.LastTarget, Result: s.LastResult, Detail: s.LastDetail, ApprovalID: s.LastApprovalID}
		if s.LastApprovalID != "" && rt.deployApprovals != nil {
			if a, err := rt.deployApprovals.GetDeployApproval(ctx, s.LastApprovalID); err == nil {
				out.Last.ApprovalStatus = rt.expireIfStale(ctx, a).Status
			}
		}
	}
	if s.Enabled {
		ev, err := rt.evaluateAutoPromote(ctx, st, *s)
		switch {
		case errors.Is(err, errAutoPromoteNoTarget):
			out.TargetApp, out.Waiting = s.TargetApp, autoPromoteWaitNoTarget
		case err != nil:
			rt.internalError(w, "api: auto-promote: evaluate failed", err, slog.String("name", name))
			return
		default:
			out.TargetApp, out.Environment, out.NeedsApproval = s.TargetApp, ev.res.env.Name, productionLike(ev.res.env)
			out.Soak, out.Detail = &ev.soak, ev.detail
			if ev.verdict.Action == core.AutoPromoteWait {
				out.Waiting = ev.verdict.Reason
			}
			if out.Waiting == core.AutoPromoteWaitDone && s.LastRelease == ev.release && s.LastResult == autoPromoteResultFailed {
				out.Waiting = autoPromoteWaitGaveUp
			}
		}
	}
	if err := rt.hideUnreadableTargets(r, s.TargetApp, &out); err != nil {
		rt.internalError(w, "api: auto-promote: authorize target failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// hideUnreadableTargets drops target details the caller could not list themselves. The last
// result belongs to the target of that run, which can differ from the current one.
func (rt *Router) hideUnreadableTargets(r *http.Request, target string, out *autoPromoteResource) error {
	c, err := rt.newRefCaller(r)
	if err != nil {
		return err
	}
	ok, err := rt.refAllowed(r.Context(), c, AbilityRead, appRef(target))
	if err != nil {
		return err
	}
	if !ok {
		out.TargetApp, out.Environment, out.Detail = "", "", ""
	}
	if out.Last == nil {
		return nil
	}
	seen := false
	if out.Last.TargetApp != "" {
		if seen, err = rt.refAllowed(r.Context(), c, AbilityRead, appRef(out.Last.TargetApp)); err != nil {
			return err
		}
	}
	if !seen {
		out.Last.TargetApp, out.Last.Detail, out.Last.ApprovalID, out.Last.ApprovalStatus = "", "", "", ""
	}
	return nil
}
