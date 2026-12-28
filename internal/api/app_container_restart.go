package api

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/rolloutpolicy"
	"github.com/glincker/levelrail/internal/store"
)

type restartedContainerResource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// handleRestartAppContainer handles POST /api/v1/apps/{name}/containers/{id}/restart: it stops and starts
// one running replica in place. The reconciler starts a stopped container and never recreates it for that,
// so losing the race between the two calls is harmless.
func (rt *Router) handleRestartAppContainer(w http.ResponseWriter, r *http.Request) {
	// ref: d982b4b0cd72
	name, ref := r.PathValue("name"), r.PathValue("id")
	// Same gates as restarting the whole app: lock, target kind, stopped, offline, protected environment.
	if rt.refuseRestart(w, r, name) {
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: restart container: load app", err, slog.String("name", name))
		return
	}
	// A sidecar shares the app container's network, which a bare stop and start would break.
	if len(svc.Sidecars) > 0 {
		writeError(w, http.StatusConflict, "this app has sidecars, so restart the whole app instead")
		return
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "container control is not configured for this app's node")
		return
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		rt.logger.Warn("api: restart container: node runtime", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "app's node is not currently reachable")
		return
	}
	// Held through stop and start, so two restarts cannot both pass the budget on the same count.
	defer lockAppName(name)()
	target, states, found, err := findOwnedContainer(r.Context(), runtime, svc.Name, ref)
	if err != nil {
		rt.logger.Warn("api: restart container: list", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "app's node is not currently reachable")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "container not found for this app")
		return
	}
	// A stopped one can be a retained earlier release, which must not come back to life.
	if !target.Running {
		writeError(w, http.StatusConflict, "this instance is not running; the platform starts it on its own")
		return
	}
	if rt.refuseInstanceBudget(w, r, *svc, target, states) {
		return
	}

	// A client that goes away must not leave the instance stopped.
	ctx := context.WithoutCancel(r.Context())
	if err := runtime.Stop(ctx, target.ID, application.StopGraceFromEnv(os.Getenv)); err != nil {
		rt.internalError(w, "api: restart container: stop", err, slog.String("name", name), slog.String("container", target.Name))
		return
	}
	if err := runtime.Start(ctx, target.ID); err != nil {
		rt.nudgeReconciler()
		rt.internalError(w, "api: restart container: start", err, slog.String("name", name), slog.String("container", target.Name))
		return
	}
	rt.nudgeReconciler()
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventRestart, Title: "Restarted one instance", Detail: target.Name})
	writeJSON(w, http.StatusOK, restartedContainerResource{ID: shortContainerID(target.ID), Name: target.Name})
}

// findOwnedContainer resolves ref (name, id or short id) among the containers app owns, never any other,
// and returns all of the owned ones too.
func findOwnedContainer(parent context.Context, runtime docker.Runtime, app, ref string) (target docker.ContainerState, owned []docker.ContainerState, found bool, err error) {
	ctx, cancel := context.WithTimeout(parent, dockerInspectTimeout)
	defer cancel()
	states, err := runtime.ListByPrefix(ctx, app+"-")
	if err != nil {
		return target, nil, false, err
	}
	for _, s := range states {
		s.Name = strings.TrimPrefix(s.Name, "/")
		if !application.OwnsContainer(app, s.Name) {
			continue
		}
		owned = append(owned, s)
		if s.Name == ref || s.ID == ref || shortContainerID(s.ID) == ref {
			target, found = s, true
		}
	}
	return target, owned, found, nil
}

// refuseInstanceBudget holds one stopped instance to the app's minimum, which the whole app restart
// skips for strategies that start the new set first. Only ready containers of the current release count.
func (rt *Router) refuseInstanceBudget(w http.ResponseWriter, r *http.Request, svc store.DesiredService, target docker.ContainerState, owned []docker.ContainerState) bool {
	if r.URL.Query().Get("force") == "true" {
		return false
	}
	pol, err := rt.rolloutPolicy(r.Context(), svc.Name)
	if err != nil {
		return false
	}
	release := application.ReleaseKey(svc.Name, application.ContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce))
	available, removing := 0, 0
	for _, c := range owned {
		ready := c.Running && !c.Paused && (c.Health == "" || c.Health == "healthy")
		if !ready || application.ReleaseKey(svc.Name, c.Name) != release {
			continue
		}
		available++
		// Stopping one that is not ready takes nothing away.
		if c.ID == target.ID {
			removing = 1
		}
	}
	replicas := max(svc.Replicas, store.DefaultReplicas)
	return writeDisruption(w, rolloutpolicy.Guard(svc.Name, disruptionRestart, pol, rolloutpolicy.OSEnv, replicas, available, removing))
}
