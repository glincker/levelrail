package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

type rebuildScheduleStore interface {
	GetAppRebuildSchedule(ctx context.Context, app string) (store.AppRebuildSchedule, bool, error)
	SaveAppRebuildSchedule(ctx context.Context, s store.AppRebuildSchedule) error
	DeleteAppRebuildSchedule(ctx context.Context, app string) error
}

type rebuildScheduleResource struct {
	Enabled    bool      `json:"enabled"`
	Cron       string    `json:"cron,omitempty"`
	Timezone   string    `json:"timezone,omitempty"`
	NextFireAt time.Time `json:"next_fire_at,omitzero"`
	LastFired  time.Time `json:"last_fired_at,omitzero"`
	LastResult string    `json:"last_result,omitempty"`
}

// TriggerScheduledRebuild deploys the connected branch's latest commit without cache and with fresh base images.
func (rt *Router) TriggerScheduledRebuild(ctx context.Context, app string) (string, error) {
	// ref: 827518a33126
	gs, err := rt.gitSources.GetGitSource(ctx, app)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return "", fmt.Errorf("no git source connected for %q", app)
	}
	if err != nil {
		return "", err
	}
	return rt.triggerGitDeploy(context.WithValue(ctx, forceFreshKey{}, true), app, gs.Branch, store.DeployAttemptSourceSchedule)
}

func (rt *Router) rebuildScheduleStore(w http.ResponseWriter, r *http.Request) (rebuildScheduleStore, string, bool) {
	name := r.PathValue("name")
	st, ok := rt.apps.(rebuildScheduleStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "rebuild schedules are not configured on this control plane")
		return nil, name, false
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, name, false
	} else if err != nil {
		rt.internalError(w, "api: rebuild schedule: load app", err, slog.String("name", name))
		return nil, name, false
	}
	return st, name, true
}

func rebuildResource(s store.AppRebuildSchedule, found bool) rebuildScheduleResource {
	if !found {
		return rebuildScheduleResource{}
	}
	return rebuildScheduleResource{Enabled: true, Cron: s.Cron, Timezone: s.Timezone, NextFireAt: s.NextFireAt, LastFired: s.LastFired, LastResult: s.LastResult}
}

// handleGetRebuildSchedule returns an app's weekly rebuild schedule.
func (rt *Router) handleGetRebuildSchedule(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.rebuildScheduleStore(w, r)
	if !ok {
		return
	}
	s, found, err := st.GetAppRebuildSchedule(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: rebuild schedule: read", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, rebuildResource(s, found))
}

// handleSetRebuildSchedule saves an app's weekly rebuild schedule.
func (rt *Router) handleSetRebuildSchedule(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.rebuildScheduleStore(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[struct {
		Cron     string `json:"cron"`
		Timezone string `json:"timezone"`
	}](w, r, 1024)
	if !ok {
		return
	}
	if req.Timezone == "" {
		req.Timezone = "UTC"
	}
	sched, err := cronexpr.Parse(req.Cron)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cron: "+err.Error())
		return
	}
	loc, err := time.LoadLocation(req.Timezone)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unknown timezone")
		return
	}
	if _, err := rt.gitSources.GetGitSource(r.Context(), name); errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusConflict, "this app has no git source to rebuild from")
		return
	} else if err != nil {
		rt.internalError(w, "api: rebuild schedule: git source", err, slog.String("name", name))
		return
	}
	s := store.AppRebuildSchedule{AppName: name, Cron: req.Cron, Timezone: req.Timezone,
		NextFireAt: cronexpr.NextInLocation(sched, time.Now(), loc)}
	if err := st.SaveAppRebuildSchedule(r.Context(), s); err != nil {
		rt.internalError(w, "api: rebuild schedule: save", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, rebuildResource(s, true))
}

// handleDeleteRebuildSchedule removes an app's weekly rebuild schedule.
func (rt *Router) handleDeleteRebuildSchedule(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.rebuildScheduleStore(w, r)
	if !ok {
		return
	}
	if err := st.DeleteAppRebuildSchedule(r.Context(), name); err != nil {
		rt.internalError(w, "api: rebuild schedule: delete", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, rebuildScheduleResource{})
}
