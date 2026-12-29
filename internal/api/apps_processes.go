package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type processAPIStore interface {
	GetServiceProcesses(ctx context.Context, service string) (map[string]spec.Process, error)
	SwapServiceProcesses(ctx context.Context, service string, old, next map[string]spec.Process) (bool, error)
	IsPreviewService(ctx context.Context, service string) (bool, error)
	GetReleaseRun(ctx context.Context, service, image string) (*store.ReleaseRun, error)
	DeleteFailedReleaseRun(ctx context.Context, service, image string) (bool, error)
}

// preDeployRetryStore holds pre-deploy commands that were cut off and wait for a person.
type preDeployRetryStore interface {
	UnfinishedPreDeployRuns(ctx context.Context, service, releaseID string) ([]store.PreDeployContainerRun, error)
	ClearInterruptedPreDeployRuns(ctx context.Context, service, releaseID string) (bool, error)
}

// interruptedPreDeploy is the release entry for an app whose pre-deploy command was cut off, nil otherwise.
func (rt *Router) interruptedPreDeploy(ctx context.Context, svc *store.DesiredService) (*appReleaseResource, error) {
	hs, ok := rt.apps.(preDeployRetryStore)
	if !ok || svc.Hooks == nil || svc.Hooks.PreDeploy == "" {
		return nil, nil
	}
	runs, err := hs.UnfinishedPreDeployRuns(ctx, svc.Name, application.NameImage(*svc))
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		if run.NeedsRetry() {
			return &appReleaseResource{
				Command: []string{svc.Hooks.PreDeploy}, Status: store.ReleaseFailed,
				Output: "It is not known whether the pre-deploy command finished, it may be half applied. Check the data, then retry.",
			}, nil
		}
	}
	return nil, nil
}

type appProcessResource struct {
	Name     string   `json:"name"`
	Command  []string `json:"command,omitempty"`
	Replicas int      `json:"replicas"`
	// Running is the live container count, absent when the app's node cannot be read.
	Running *int `json:"running,omitempty"`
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

// fillRunning leaves the counts absent when the node cannot be read, so an
// unreachable worker never shows as stopped.
func (rt *Router) fillRunning(ctx context.Context, svc *store.DesiredService, procs []appProcessResource) {
	states, err := rt.listProcessContainers(ctx, svc)
	if err != nil {
		rt.logger.Debug("api: app processes: running counts unavailable", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return
	}
	running := map[string]int{}
	for _, s := range states {
		if s.Running {
			running[s.process]++
		}
	}
	for i := range procs {
		n := running[procs[i].Name]
		procs[i].Running = &n
	}
}

// processContainer is a live container with the process it runs.
type processContainer struct {
	docker.ContainerState
	process string
}

// listProcessContainers lists svc's web and worker containers on its own node.
func (rt *Router) listProcessContainers(ctx context.Context, svc *store.DesiredService) ([]processContainer, error) {
	lister, err := rt.exposureLister(svc.NodeID)
	if err != nil {
		return nil, err
	}
	if lister == nil {
		return nil, errors.New("container listing is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
	defer cancel()
	states, err := lister.ListByPrefix(ctx, svc.Name)
	if err != nil {
		return nil, err
	}
	var out []processContainer
	for _, s := range states {
		if application.OwnsContainer(svc.Name, s.Name) {
			out = append(out, processContainer{s, spec.ProcessWeb})
		} else if proc, ok := application.WorkerProcess(svc.Name, s.Name); ok {
			out = append(out, processContainer{s, proc})
		}
	}
	return out, nil
}

type scaleProcessRequest struct {
	Replicas *int `json:"replicas"`
}

// loadAppProcesses writes the error response itself and reports ok false.
func (rt *Router) loadAppProcesses(w http.ResponseWriter, r *http.Request) (processAPIStore, *store.DesiredService, map[string]spec.Process, bool) {
	// ref: be27c8755926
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
	rt.fillRunning(r.Context(), svc, out.Processes)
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
	if out.Release == nil || out.Release.Status != store.ReleaseFailed {
		cut, err := rt.interruptedPreDeploy(r.Context(), svc)
		if err != nil {
			rt.internalError(w, "api: app processes: pre-deploy query failed", err, slog.String("name", svc.Name))
			return
		}
		if cut != nil {
			out.Release = cut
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
	if *req.Replicas > 0 {
		preview, err := ps.IsPreviewService(r.Context(), svc.Name)
		if err != nil {
			rt.internalError(w, "api: scale process: preview check failed", err, slog.String("name", svc.Name))
			return
		}
		if preview {
			writeError(w, http.StatusConflict, "preview environments do not run worker processes")
			return
		}
	}
	p.Replicas = req.Replicas
	next := maps.Clone(procs)
	next[proc] = p
	delta, err := workerGrowth(svc.Resources, procs, svc.Resources, next)
	if err != nil {
		rt.internalError(w, "api: scale process: reservation failed", err, slog.String("name", svc.Name))
		return
	}
	if !delta.Unlimited() {
		release, ok := rt.admitQuotaOrWrite(w, r, svc.ProjectID, store.ResourceOwner{}, delta)
		if !ok {
			return
		}
		defer release()
	}
	swapped, err := ps.SwapServiceProcesses(r.Context(), svc.Name, procs, next)
	if err != nil {
		rt.internalError(w, "api: scale process failed", err, slog.String("name", svc.Name))
		return
	}
	if !swapped {
		writeError(w, http.StatusConflict, "processes changed while scaling, try again")
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: svc.Name, Kind: store.AppEventRestart, Title: "Scaled process " + proc})
	writeJSON(w, http.StatusOK, appProcessResource{Name: proc, Command: p.Command, Replicas: *p.Replicas})
}

// handleRetryAppRelease handles POST /api/v1/apps/{name}/processes/release/retry.
func (rt *Router) handleRetryAppRelease(w http.ResponseWriter, r *http.Request) {
	// A retry rolls the app out, so it passes the same checks as a restart.
	if rt.refuseRestart(w, r, r.PathValue("name")) {
		return
	}
	ps, svc, _, ok := rt.loadAppProcesses(w, r)
	if !ok {
		return
	}
	cleared, err := ps.DeleteFailedReleaseRun(r.Context(), svc.Name, application.NameImage(*svc))
	if err != nil {
		rt.internalError(w, "api: retry release failed", err, slog.String("name", svc.Name))
		return
	}
	if hs, ok := rt.apps.(preDeployRetryStore); ok {
		hook, err := hs.ClearInterruptedPreDeployRuns(r.Context(), svc.Name, application.NameImage(*svc))
		if err != nil {
			rt.internalError(w, "api: retry pre-deploy command failed", err, slog.String("name", svc.Name))
			return
		}
		cleared = cleared || hook
	}
	if !cleared {
		writeError(w, http.StatusConflict, "no failed release for the current image")
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: svc.Name, Kind: store.AppEventRestart, Title: "Retried release command"})
	// The desired row did not change, so nothing else would lift the failure backoff.
	rt.nudgeController(application.ControllerName(svc.Name))
	w.WriteHeader(http.StatusAccepted)
}

// workerGrowth is how much more memory and CPU the next workers reserve.
func workerGrowth(prevRes *store.ServiceResources, prev map[string]spec.Process, nextRes *store.ServiceResources, next map[string]spec.Process) (quota.Amounts, error) {
	pm, pc, err := store.WorkerReservation(prevRes, prev)
	if err != nil {
		return quota.Amounts{}, err
	}
	nm, nc, err := store.WorkerReservation(nextRes, next)
	if err != nil {
		return quota.Amounts{}, err
	}
	return growth(quota.Amounts{MemoryBytes: pm, NanoCPUs: pc}, quota.Amounts{MemoryBytes: nm, NanoCPUs: nc}), nil
}

// AdmitProcessQuota gates the worker reservation a deploy adds. Call release after the save.
func (rt *Router) AdmitProcessQuota(ctx context.Context, desired store.DesiredService) (func(), error) {
	noop := func() {}
	ps, ok := rt.apps.(processAPIStore)
	db := rt.quotaDB()
	if !ok || db == nil {
		return noop, nil
	}
	stored, err := ps.GetServiceProcesses(ctx, desired.Name)
	if err != nil {
		return nil, err
	}
	next := stored
	if desired.ProcessUpdate != nil {
		next = *desired.ProcessUpdate
	}
	if len(next) == 0 {
		return noop, nil
	}
	project, prevRes := desired.ProjectID, desired.Resources
	cur, err := rt.apps.GetDesiredService(ctx, desired.Name)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		return nil, err
	}
	if cur != nil {
		prevRes = cur.Resources
	}
	owner, err := db.OwnerOfApp(ctx, desired.Name)
	if err != nil {
		return nil, err
	}
	if owner != nil {
		project = owner.ProjectID
	}
	delta, err := workerGrowth(prevRes, stored, desired.Resources, next)
	if err != nil || delta.Unlimited() {
		return noop, err
	}
	release, denial, err := rt.admitQuota(ctx, project, delta)
	if err != nil {
		return nil, fmt.Errorf("check worker quota: %w", err)
	}
	if denial != nil {
		return nil, fmt.Errorf("quota exceeded: %s", denial.message())
	}
	return release, nil
}
