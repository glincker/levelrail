package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type processAPIStore interface {
	GetServiceProcesses(ctx context.Context, service string) (map[string]spec.Process, error)
	SaveServiceProcesses(ctx context.Context, service, newImage string, p map[string]spec.Process) error
	GetReleaseRun(ctx context.Context, service, image string) (*store.ReleaseRun, error)
	DeleteFailedReleaseRun(ctx context.Context, service, image string) (bool, error)
}

type appProcessResource struct {
	Name     string   `json:"name"`
	Command  []string `json:"command,omitempty"`
	Replicas int      `json:"replicas"`
}

type appReleaseResource struct {
	Command []string `json:"command"`
	// Status is pending, running, succeeded, failed or skipped, for the desired image.
	Status string `json:"status"`
	Output string `json:"output,omitempty"`
}

type appProcessesResource struct {
	Processes []appProcessResource `json:"processes"`
	Release   *appReleaseResource  `json:"release,omitempty"`
}

type scaleProcessRequest struct {
	Replicas *int `json:"replicas"`
}

// loadAppProcesses writes the error response itself and reports ok false.
func (rt *Router) loadAppProcesses(w http.ResponseWriter, r *http.Request) (processAPIStore, *store.DesiredService, map[string]spec.Process, bool) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, nil, nil, false
	}
	if err != nil {
		rt.internalError(w, "api: app processes: get service failed", err, slog.String("name", name))
		return nil, nil, nil, false
	}
	ps, ok := rt.apps.(processAPIStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "processes are not available")
		return nil, nil, nil, false
	}
	procs, err := ps.GetServiceProcesses(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: app processes: query failed", err, slog.String("name", name))
		return nil, nil, nil, false
	}
	return ps, svc, procs, true
}

// handleGetAppProcesses handles GET /api/v1/apps/{name}/processes.
func (rt *Router) handleGetAppProcesses(w http.ResponseWriter, r *http.Request) {
	ps, svc, procs, ok := rt.loadAppProcesses(w, r)
	if !ok {
		return
	}
	out := appProcessesResource{Processes: []appProcessResource{{Name: spec.ProcessWeb, Command: svc.Command, Replicas: max(svc.Replicas, 1)}}}
	for _, n := range spec.WorkerNames(procs) {
		p := appProcessResource{Name: n, Command: procs[n].Command, Replicas: 1}
		if procs[n].Replicas != nil {
			p.Replicas = *procs[n].Replicas
		}
		out.Processes = append(out.Processes, p)
	}
	if release, has := procs[spec.ProcessRelease]; has {
		out.Release = &appReleaseResource{Command: release.Command, Status: "pending"}
		run, err := ps.GetReleaseRun(r.Context(), svc.Name, application.NameImage(*svc))
		if err != nil {
			rt.internalError(w, "api: app processes: release query failed", err, slog.String("name", svc.Name))
			return
		}
		if run != nil {
			out.Release.Status, out.Release.Output = run.Status, run.Output
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleScaleAppProcess handles PUT /api/v1/apps/{name}/processes/{process}.
// The next app.yaml deploy that declares processes sets the count again.
func (rt *Router) handleScaleAppProcess(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[scaleProcessRequest](w, r, 4<<10, decodeStrict())
	if !ok {
		return
	}
	if req.Replicas == nil || *req.Replicas < 0 {
		writeError(w, http.StatusBadRequest, "replicas must be zero or more")
		return
	}
	if err := rt.checkReplicaCap(r.Context(), *req.Replicas); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ps, svc, procs, ok := rt.loadAppProcesses(w, r)
	if !ok {
		return
	}
	proc := r.PathValue("process")
	p, found := procs[proc]
	if !found || proc == spec.ProcessWeb || proc == spec.ProcessRelease {
		writeError(w, http.StatusNotFound, "worker process not found, scale web with the app's replicas")
		return
	}
	p.Replicas = req.Replicas
	procs[proc] = p
	if err := ps.SaveServiceProcesses(r.Context(), svc.Name, svc.Image, procs); err != nil {
		rt.internalError(w, "api: scale process failed", err, slog.String("name", svc.Name))
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: svc.Name, Kind: store.AppEventRestart, Title: "Scaled process " + proc})
	writeJSON(w, http.StatusOK, appProcessResource{Name: proc, Command: p.Command, Replicas: *p.Replicas})
}

// handleRetryAppRelease handles POST /api/v1/apps/{name}/processes/release/retry.
func (rt *Router) handleRetryAppRelease(w http.ResponseWriter, r *http.Request) {
	ps, svc, _, ok := rt.loadAppProcesses(w, r)
	if !ok {
		return
	}
	cleared, err := ps.DeleteFailedReleaseRun(r.Context(), svc.Name, application.NameImage(*svc))
	if err != nil {
		rt.internalError(w, "api: retry release failed", err, slog.String("name", svc.Name))
		return
	}
	if !cleared {
		writeError(w, http.StatusConflict, "no failed release for the current image")
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: svc.Name, Kind: store.AppEventRestart, Title: "Retried release command"})
	w.WriteHeader(http.StatusAccepted)
}
