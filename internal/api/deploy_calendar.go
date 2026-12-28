package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

const (
	deployCalendarRelease   = "release"
	deployCalendarScheduled = "scheduled"
	deployCalendarFreeze    = "freeze"

	deployCalendarDefaultRange = 31 * 24 * time.Hour
	deployCalendarMaxRange     = 100 * 24 * time.Hour
	deployCalendarMaxReleases  = 1000
	deployCalendarMaxSpans     = 200
	deployCalendarEventLength  = 15 * time.Minute
)

type deployCalendarEvent struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// App is empty for a freeze that covers more than one app.
	App    string    `json:"app"`
	Status string    `json:"status"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
}

type deployCalendarResponse struct {
	From      time.Time             `json:"from"`
	To        time.Time             `json:"to"`
	Events    []deployCalendarEvent `json:"events"`
	Truncated bool                  `json:"truncated"`
}

// handleDeployCalendar lists releases, scheduled deploys and freezes.
// handleDeployCalendar handles GET /api/v1/deployments/calendar?from=&to=: past releases,
// scheduled deploys and freezes in one list, limited to apps the caller can read.
func (rt *Router) handleDeployCalendar(w http.ResponseWriter, r *http.Request) {
	// ref: f5e218a21e34
	now := time.Now().UTC()
	from, to := now.Add(-deployCalendarDefaultRange/2), now.Add(deployCalendarDefaultRange/2)
	for key, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		raw := r.URL.Query().Get(key)
		if raw == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, key+" must be an RFC3339 time")
			return
		}
		*dst = t.UTC()
	}
	if !to.After(from) || to.Sub(from) > deployCalendarMaxRange {
		writeError(w, http.StatusBadRequest, "to must be after from, at most 100 days apart")
		return
	}
	visible, err := rt.visibleAppNames(r)
	if err != nil {
		rt.internalError(w, "api: deploy calendar: visibility", err)
		return
	}
	out := deployCalendarResponse{From: from, To: to, Events: []deployCalendarEvent{}}
	if ds, ok := rt.deployAttempts.(deploymentStore); ok {
		rows, next, err := ds.ListDeployments(r.Context(), store.DeploymentFilter{Since: from, Until: to, VisibleApps: visible, Limit: deployCalendarMaxReleases})
		if err != nil {
			rt.internalError(w, "api: deploy calendar: releases", err)
			return
		}
		out.Truncated = next != ""
		for _, d := range rows {
			a := d.Attempt
			end := a.StartedAt.Add(deployCalendarEventLength)
			if a.FinishedAt != nil {
				end = *a.FinishedAt
			}
			out.Events = append(out.Events, deployCalendarEvent{ID: a.ID, Kind: deployCalendarRelease, Title: a.ServiceName, App: a.ServiceName, Status: d.Status, Start: a.StartedAt, End: end})
		}
	}
	canRead := func(app string) bool { return visible == nil || slices.Contains(visible, app) }
	planned, err := rt.plannedDeployEvents(r.Context(), canRead, from, to)
	if err != nil {
		rt.internalError(w, "api: deploy calendar: planned", err)
		return
	}
	out.Events = append(out.Events, planned...)
	sort.SliceStable(out.Events, func(i, j int) bool { return out.Events[i].Start.Before(out.Events[j].Start) })
	writeJSON(w, http.StatusOK, out)
}

// plannedDeployEvents is pending scheduled deploys and freeze occurrences in [from, to).
func (rt *Router) plannedDeployEvents(ctx context.Context, canRead func(string) bool, from, to time.Time) ([]deployCalendarEvent, error) {
	var out []deployCalendarEvent
	if rt.scheduledDeploys != nil {
		list, err := rt.scheduledDeploys.ListScheduledDeploys(ctx, "", []string{store.ScheduledDeployPending}, 0)
		if err != nil {
			return nil, fmt.Errorf("list scheduled deploys: %w", err)
		}
		for _, d := range list {
			if d.RunAt.Before(from) || !d.RunAt.Before(to) || !canRead(d.ServiceName) {
				continue
			}
			out = append(out, deployCalendarEvent{ID: d.ID, Kind: deployCalendarScheduled, Title: d.ServiceName, App: d.ServiceName, Status: d.Status, Start: d.RunAt, End: d.RunAt.Add(deployCalendarEventLength)})
		}
	}
	freezes, err := rt.freezeCalendarEvents(ctx, canRead, from, to)
	if err != nil {
		return nil, err
	}
	return append(out, freezes...), nil
}

func (rt *Router) freezeCalendarEvents(ctx context.Context, canRead func(string) bool, from, to time.Time) ([]deployCalendarEvent, error) {
	if rt.deploySafety == nil {
		return nil, nil
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	scopes := []string{store.DeployFreezeScopeGlobal, store.DeployFreezeScopeVacation}
	appOf := map[string]string{}
	for _, s := range services {
		if canRead(s.Name) {
			scope := store.DeployFreezeScopeApp(s.Name)
			scopes, appOf[scope] = append(scopes, scope), s.Name
		}
	}
	var out []deployCalendarEvent
	add := func(id, title, app string, spans []deploy.FreezeSpan) {
		for _, s := range spans {
			out = append(out, deployCalendarEvent{ID: fmt.Sprintf("%s-%d", id, s.Start.Unix()), Kind: deployCalendarFreeze, Title: title, App: app, Start: s.Start.UTC(), End: s.End.UTC()})
		}
	}
	windows, err := rt.deploySafety.ListDeployFreezeWindows(ctx, scopes...)
	if err != nil {
		return nil, fmt.Errorf("list freeze windows: %w", err)
	}
	for _, w := range windows {
		spans, err := deploy.WindowSpans(w, from, to, deployCalendarMaxSpans)
		if err != nil {
			rt.logger.Warn("api: deploy calendar skipped a freeze window", slog.String("id", w.ID), slog.String("error", err.Error()))
			continue
		}
		add(w.ID, w.Reason, appOf[w.Scope], spans)
	}
	named, ok := rt.deploySafety.(deployFreezeStore)
	if !ok {
		return out, nil
	}
	list, err := named.ListDeployFreezes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list named freezes: %w", err)
	}
	for _, f := range list {
		spans, err := deploy.NamedSpans(f, from, to, deployCalendarMaxSpans)
		if err != nil {
			rt.logger.Warn("api: deploy calendar skipped a named freeze", slog.String("id", f.ID), slog.String("error", err.Error()))
			continue
		}
		add(f.ID, f.Name, "", spans)
	}
	return out, nil
}

// calendarDeployEvents puts scheduled deploys and freezes into the caller's revocable iCal feed.
func (rt *Router) calendarDeployEvents(ctx context.Context, v calendarViewer, now time.Time) ([]calendarEvent, error) {
	planned, err := rt.plannedDeployEvents(ctx, v.canRead, now.Add(-calendarFeedHistory), now.Add(calendarFeedHorizon))
	if err != nil {
		return nil, err
	}
	out := make([]calendarEvent, 0, len(planned))
	for _, e := range planned {
		summary := "Scheduled deploy: " + e.Title
		if e.Kind == deployCalendarFreeze {
			// Named and instance wide freezes are not shown to team scoped users.
			if e.App == "" && !v.instance {
				continue
			}
			summary = "Deploy freeze: " + e.Title
		}
		out = append(out, calendarEvent{UID: "deploy-" + e.ID, Summary: summary, Description: e.App, Start: e.Start, End: e.End})
	}
	return out, nil
}
