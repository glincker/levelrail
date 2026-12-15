package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

type deployFreezeStore interface {
	deploy.NamedFreezeStore
	GetDeployFreeze(ctx context.Context, id string) (*store.DeployFreeze, error)
	SaveDeployFreeze(ctx context.Context, f store.DeployFreeze) error
	DeleteDeployFreeze(ctx context.Context, id string) error
}

type deployFreezeRequest struct {
	Name            string    `json:"name"`
	Kind            string    `json:"kind"`
	StartsAt        time.Time `json:"starts_at"`
	EndsAt          time.Time `json:"ends_at"`
	Weekdays        []int     `json:"weekdays"`
	StartTime       string    `json:"start_time"`
	DurationMinutes int       `json:"duration_minutes"`
	Timezone        string    `json:"timezone"`
	Scope           string    `json:"scope"`
	Environment     string    `json:"environment"`
	Apps            []string  `json:"apps"`
	Reason          string    `json:"reason"`
	Enabled         *bool     `json:"enabled,omitempty"`
}

type deployFreezeActive struct {
	Frozen bool                `json:"frozen"`
	Until  time.Time           `json:"until,omitzero"`
	Freeze *store.DeployFreeze `json:"freeze,omitempty"`
}

func (rt *Router) deployFreezes(w http.ResponseWriter) (deployFreezeStore, bool) {
	// ref: 8151839ba224
	s, ok := rt.deploySafety.(deployFreezeStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "deploy freezes are not configured on this control plane")
		return nil, false
	}
	return s, true
}

func (rt *Router) buildDeployFreeze(w http.ResponseWriter, r *http.Request, req deployFreezeRequest) (store.DeployFreeze, bool) {
	f := store.DeployFreeze{Name: strings.TrimSpace(req.Name), Kind: req.Kind, StartsAt: req.StartsAt.UTC(), EndsAt: req.EndsAt.UTC(),
		Weekdays: req.Weekdays, StartTime: req.StartTime, DurationMinutes: req.DurationMinutes, Timezone: req.Timezone,
		Scope: req.Scope, Environment: strings.TrimSpace(req.Environment), Apps: req.Apps, Reason: strings.TrimSpace(req.Reason),
		Enabled: req.Enabled == nil || *req.Enabled}
	if f.Timezone == "" {
		f.Timezone = "UTC"
	}
	if f.Scope == "" {
		f.Scope = store.FreezeScopeAll
	}
	if f.Weekdays == nil {
		f.Weekdays = []int{}
	}
	if f.Apps == nil {
		f.Apps = []string{}
	}
	if f.Kind == store.FreezeKindOnce {
		f.Weekdays, f.StartTime, f.DurationMinutes = []int{}, "", 0
	} else {
		f.StartsAt, f.EndsAt = time.Time{}, time.Time{}
	}
	slices.Sort(f.Weekdays)
	f.Weekdays = slices.Compact(f.Weekdays)
	if err := deploy.ValidateNamedFreeze(f); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return f, false
	}
	if f.Scope != store.FreezeScopeApps {
		f.Apps = []string{}
	} else {
		f.Environment = ""
		for _, app := range f.Apps {
			if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusBadRequest, "unknown app"), appRef(app)) {
				return f, false
			}
		}
	}
	return f, true
}

func (rt *Router) freezeSaveError(w http.ResponseWriter, msg string, err error) {
	if strings.Contains(err.Error(), "UNIQUE constraint failed: deploy_freezes.name") {
		writeError(w, http.StatusConflict, "a freeze with this name already exists")
		return
	}
	rt.internalError(w, msg, err)
}

func (rt *Router) handleListDeployFreezes(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deployFreezes(w)
	if !ok {
		return
	}
	list, err := s.ListDeployFreezes(r.Context())
	if err != nil {
		rt.internalError(w, "api: list deploy freezes", err)
		return
	}
	if list == nil {
		list = []store.DeployFreeze{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (rt *Router) handleGetDeployFreeze(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deployFreezes(w)
	if !ok {
		return
	}
	f, err := s.GetDeployFreeze(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrDeployFreezeNotFound) {
		writeError(w, http.StatusNotFound, "unknown freeze")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get deploy freeze", err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (rt *Router) handleCreateDeployFreeze(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deployFreezes(w)
	if !ok {
		return
	}
	var req deployFreezeRequest
	if !decodeReq(w, r, &req) {
		return
	}
	f, ok := rt.buildDeployFreeze(w, r, req)
	if !ok {
		return
	}
	id, err := onCallID("dfz_")
	if err != nil {
		rt.internalError(w, "api: create deploy freeze: id", err)
		return
	}
	f.ID, f.CreatedBy = id, rt.pipelineActor(r)
	if err := s.SaveDeployFreeze(r.Context(), f); err != nil {
		rt.freezeSaveError(w, "api: create deploy freeze", err)
		return
	}
	saved, err := s.GetDeployFreeze(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: create deploy freeze: reload", err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (rt *Router) handleUpdateDeployFreeze(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deployFreezes(w)
	if !ok {
		return
	}
	existing, err := s.GetDeployFreeze(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrDeployFreezeNotFound) {
		writeError(w, http.StatusNotFound, "unknown freeze")
		return
	}
	if err != nil {
		rt.internalError(w, "api: update deploy freeze", err)
		return
	}
	var req deployFreezeRequest
	if !decodeReq(w, r, &req) {
		return
	}
	f, ok := rt.buildDeployFreeze(w, r, req)
	if !ok {
		return
	}
	f.ID, f.CreatedBy, f.CreatedAt = existing.ID, existing.CreatedBy, existing.CreatedAt
	if err := s.SaveDeployFreeze(r.Context(), f); err != nil {
		rt.freezeSaveError(w, "api: update deploy freeze", err)
		return
	}
	saved, err := s.GetDeployFreeze(r.Context(), existing.ID)
	if err != nil {
		rt.internalError(w, "api: update deploy freeze: reload", err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (rt *Router) handleDeleteDeployFreeze(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deployFreezes(w)
	if !ok {
		return
	}
	err := s.DeleteDeployFreeze(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrDeployFreezeNotFound) {
		writeError(w, http.StatusNotFound, "unknown freeze")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete deploy freeze", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleActiveDeployFreeze answers for the app and environment named in the query; an app
// with no env query is matched against its own environment.
func (rt *Router) handleActiveDeployFreeze(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deployFreezes(w)
	if !ok {
		return
	}
	app, env := r.URL.Query().Get("app"), r.URL.Query().Get("env")
	if app != "" && !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "unknown app"), appRef(app)) {
		return
	}
	list, err := s.ListDeployFreezes(r.Context())
	if err != nil {
		rt.internalError(w, "api: active deploy freeze", err)
		return
	}
	t := deploy.FreezeTarget{App: app, EnvID: env, EnvName: env}
	if app != "" && env == "" {
		if t.EnvID, t.EnvName, err = s.AppEnvironment(r.Context(), app); err != nil {
			rt.internalError(w, "api: active deploy freeze: environment", err)
			return
		}
	}
	f, until, found := deploy.ActiveNamedFreeze(list, t, time.Now())
	out := deployFreezeActive{Frozen: found}
	if found {
		out.Until, out.Freeze = until, &f
	}
	writeJSON(w, http.StatusOK, out)
}
