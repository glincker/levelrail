package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/outage"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// WithOutageWatch enables outage records and reports.
func WithOutageWatch(w *outage.Watcher) Option {
	// ref: 22bc7750d171
	return func(rt *Router) { rt.outages = w }
}

type outageResource struct {
	ID              string `json:"id"`
	Kind            string `json:"kind"`
	StartedAt       string `json:"started_at"`
	EndedAt         string `json:"ended_at"`
	DurationSeconds int64  `json:"duration_seconds"`
}

type outageTaskResource struct {
	ID       string `json:"id"`
	App      string `json:"app"`
	Schedule string `json:"schedule"`
}

type outageBackupResource struct {
	Database string `json:"database"`
	Schedule string `json:"schedule"`
}

type outageReportResource struct {
	outageResource
	AppsNotBack   []string               `json:"apps_not_back"`
	MissedTasks   []outageTaskResource   `json:"missed_tasks"`
	MissedBackups []outageBackupResource `json:"missed_backups"`
	// AppsUnknown means the saved app list is unreadable, so AppsNotBack proves nothing.
	AppsUnknown bool `json:"apps_unknown,omitempty"`
}

type outageListResource struct {
	Outages []outageResource `json:"outages"`
}

func (rt *Router) registerOutageRoutes(mux *http.ServeMux) {
	// Recorded power, restart and uplink outages.
	mux.HandleFunc("GET /api/v1/outages", rt.requireAbility(AbilityRoot, rt.handleListOutages))
	// What was not back or did not run after one outage; reruns use the normal job and backup routes.
	mux.HandleFunc("GET /api/v1/outages/{id}", rt.requireAbility(AbilityRoot, rt.handleGetOutage))
}

func toOutageResource(o store.Outage) outageResource {
	from, _ := time.Parse(time.RFC3339, o.StartedAt)
	to, _ := time.Parse(time.RFC3339, o.EndedAt)
	return outageResource{ID: o.ID, Kind: o.Kind, StartedAt: o.StartedAt, EndedAt: o.EndedAt, DurationSeconds: int64(to.Sub(from).Seconds())}
}

// outageRunningApps names the apps that are up now.
func (rt *Router) outageRunningApps(ctx context.Context) ([]string, error) {
	svcs, err := rt.routeHeads(ctx)
	if err != nil {
		return nil, err
	}
	buckets, err := rt.appStatusBuckets(ctx, svcs)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for name, b := range buckets {
		if b == appBucketRunning {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out, nil
}

// RunOutageWatch writes a heartbeat on the configured interval until ctx ends. It returns at once.
func (rt *Router) RunOutageWatch(ctx context.Context) {
	if rt.outages == nil || rt.runtimeSettings == nil {
		return
	}
	s := rt.runtimeSettings
	wait := func(ctx context.Context) time.Duration {
		return max(s.Duration(ctx, runtimesettings.KeyOutageInterval), time.Second)
	}
	footprint.AfterVar(ctx, 0, wait, func(ctx context.Context) {
		cfg := outage.Config{
			Targets: strings.FieldsFunc(s.String(ctx, runtimesettings.KeyOutageProbeTargets), func(r rune) bool { return r == ',' || r == ' ' }),
			MinGap:  s.Duration(ctx, runtimesettings.KeyOutageMinGap),
		}
		running, err := rt.outageRunningApps(ctx)
		if err == nil {
			err = rt.outages.Beat(ctx, time.Now(), cfg, running)
		}
		if err != nil && ctx.Err() == nil {
			rt.logger.Warn("api: outage watch failed", slog.String("error", err.Error()))
		}
	})
}

func (rt *Router) handleListOutages(w http.ResponseWriter, r *http.Request) {
	res := outageListResource{Outages: []outageResource{}}
	if rt.outages != nil {
		list, err := rt.outages.Store.ListOutages(r.Context())
		if err != nil {
			rt.internalError(w, "api: outages: list failed", err)
			return
		}
		for _, o := range list {
			res.Outages = append(res.Outages, toOutageResource(o))
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleGetOutage(w http.ResponseWriter, r *http.Request) {
	if rt.outages == nil {
		writeError(w, http.StatusNotImplemented, "outage records are not configured on this control plane")
		return
	}
	list, err := rt.outages.Store.ListOutages(r.Context())
	if err != nil {
		rt.internalError(w, "api: outages: list failed", err)
		return
	}
	i := slices.IndexFunc(list, func(o store.Outage) bool { return o.ID == r.PathValue("id") })
	if i < 0 {
		writeError(w, http.StatusNotFound, "outage not found")
		return
	}
	o := list[i]
	res := outageReportResource{outageResource: toOutageResource(o), AppsNotBack: []string{}, MissedTasks: []outageTaskResource{}, MissedBackups: []outageBackupResource{}}
	var before []string
	if err := json.Unmarshal([]byte(o.RunningBefore), &before); err != nil {
		rt.logger.Warn("api: outages: unreadable app list", slog.String("error", err.Error()))
		res.AppsUnknown = true
	}
	running, err := rt.outageRunningApps(r.Context())
	if err != nil {
		rt.internalError(w, "api: outages: read app status failed", err)
		return
	}
	for _, app := range before {
		if !slices.Contains(running, app) {
			res.AppsNotBack = append(res.AppsNotBack, app)
		}
	}
	from, _ := time.Parse(time.RFC3339, o.StartedAt)
	to, _ := time.Parse(time.RFC3339, o.EndedAt)
	tasks, backups, err := rt.outages.Missed(r.Context(), from, to)
	if err != nil {
		rt.internalError(w, "api: outages: find missed jobs failed", err)
		return
	}
	for _, t := range tasks {
		res.MissedTasks = append(res.MissedTasks, outageTaskResource{ID: t.ID, App: t.App, Schedule: t.Schedule})
	}
	for _, b := range backups {
		res.MissedBackups = append(res.MissedBackups, outageBackupResource{Database: b.Database, Schedule: b.Schedule})
	}
	writeJSON(w, http.StatusOK, res)
}
