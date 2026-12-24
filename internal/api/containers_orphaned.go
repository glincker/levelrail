package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/orphans"
)

func lookupSystemContainer(name string, containers []docker.ContainerState) (docker.ContainerState, bool) {
	for _, c := range containers {
		if c.Name == name {
			return c, true
		}
	}
	return docker.ContainerState{}, false
}

// Re-derives orphaned status server-side rather than trusting the
// client: 404 if no such container, 409 if it's Levelrail-managed.
func (rt *Router) requireOrphanedContainer(w http.ResponseWriter, r *http.Request, name string) (docker.ContainerState, bool) {
	containers, err := rt.containers.ListByPrefix(r.Context(), "")
	if err != nil {
		rt.internalError(w, "api: look up container failed", err)
		return docker.ContainerState{}, false
	}
	c, found := lookupSystemContainer(name, containers)
	if !found {
		writeError(w, http.StatusNotFound, "container not found")
		return docker.ContainerState{}, false
	}
	desired, err := rt.loadOrphanDesired(r.Context())
	if err != nil {
		rt.internalError(w, "api: compute desired container names failed", err)
		return docker.ContainerState{}, false
	}
	if orphans.IsManaged(c, desired, "") {
		writeError(w, http.StatusConflict, "container is managed by Levelrail; manage it from its own app page instead")
		return docker.ContainerState{}, false
	}
	return c, true
}

// Matches every reconciler controller's own defaultStopTimeout.
const orphanedContainerStopTimeout = 10 * time.Second

func (rt *Router) handleOrphanedContainerAction(w http.ResponseWriter, r *http.Request, verb, pastTense string, do func(context.Context, string) error) {
	if rt.containers == nil || rt.orphanedContainers == nil {
		writeError(w, http.StatusNotImplemented, "container management is not configured on this control plane")
		return
	}
	name := r.PathValue("name")
	c, ok := rt.requireOrphanedContainer(w, r, name)
	if !ok {
		return
	}
	if rt.externalApps != nil {
		apps, err := rt.externalApps.ListExternalApps(r.Context())
		if err != nil {
			rt.internalError(w, "api: "+verb+" container: load external apps failed", err)
			return
		}
		if app := externalAppOf(apps, c); app != "" {
			writeError(w, http.StatusConflict, "container belongs to the external app "+app+"; use its page, or release it first")
			return
		}
	}
	if rt.refuseOwnStack(w, r, []docker.ContainerState{c}) {
		return
	}
	if err := do(r.Context(), c.ID); err != nil {
		rt.internalError(w, "api: "+verb+" orphaned container failed", err, slog.String("container", name))
		return
	}
	rt.logger.Info("api: "+pastTense+" orphaned container", slog.String("container", name))
	writeJSON(w, http.StatusOK, map[string]string{"status": pastTense})
}

func (rt *Router) handleStopOrphanedContainer(w http.ResponseWriter, r *http.Request) {
	rt.handleOrphanedContainerAction(w, r, "stop", "stopped", func(ctx context.Context, id string) error {
		return rt.orphanedContainers.Stop(ctx, id, orphanedContainerStopTimeout)
	})
}

func (rt *Router) handleRemoveOrphanedContainer(w http.ResponseWriter, r *http.Request) {
	rt.handleOrphanedContainerAction(w, r, "remove", "removed", func(ctx context.Context, id string) error {
		return rt.orphanedContainers.Remove(ctx, id, true)
	})
}

// handleClaimOrphanedContainer shows the running container, or its whole stack, as an external app.
// It only records: nothing is created, copied, restarted or recreated.
func (rt *Router) handleClaimOrphanedContainer(w http.ResponseWriter, r *http.Request) {
	if rt.containers == nil || rt.externalApps == nil {
		writeError(w, http.StatusNotImplemented, "container listing is not configured on this control plane")
		return
	}
	if !rt.externalAppCaller(w, r) {
		return
	}
	var req claimOrphanedContainerRequest
	if r.ContentLength != 0 && !decodeReq(w, r, &req) {
		return
	}
	if req.Name != "" {
		writeError(w, http.StatusBadRequest, "claim no longer makes a copy, so it takes no name; create an app from the image instead")
		return
	}
	c, ok := rt.requireOrphanedContainer(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	rt.adoptInPlace(w, r, adoptInPlaceRequest{Apply: true, Name: c.Name})
}

type claimOrphanedContainerRequest struct {
	// Name is refused: it named the copy this route used to make.
	Name string `json:"name,omitempty"`
}
