package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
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

// Mirrors web/src/components/CreateAppFields.tsx's own imageSlugFrom.
var appNameInvalidChars = regexp.MustCompile(`[^a-z0-9-]+`)

// Returns "" if nothing usable is left, callers then ask the operator for a name.
func deriveAppNameFromContainer(containerName string) string {
	slug := appNameInvalidChars.ReplaceAllString(strings.ToLower(containerName), "-")
	return strings.Trim(slug, "-")
}

const defaultClaimPort = 80

// The container's own first published port, so it doesn't silently become an app on 80.
func containerClaimPort(c docker.ContainerState) int {
	if len(c.Ports) > 0 && c.Ports[0].ContainerPort > 0 {
		return c.Ports[0].ContainerPort
	}
	return defaultClaimPort
}

type claimOrphanedContainerRequest struct {
	Name string `json:"name"`
	// AcceptLosses confirms that the copy gets none of the container's mounts.
	AcceptLosses bool `json:"accept_losses,omitempty"`
}

// createStoppedKey marks a create request whose app must not be started yet.
type createStoppedKey struct{}

// claimLostMounts lists the container paths a new copy would not get. A runtime that
// cannot inspect the host reports none.
func (rt *Router) claimLostMounts(ctx context.Context, c docker.ContainerState) ([]string, error) {
	runtime, ok := rt.localDockerRuntime()
	inspector, can := runtime.(docker.HostContainerInspector)
	if !ok || !can {
		return nil, nil
	}
	hosts, err := inspector.InspectHostContainers(ctx, adoptEnvSecret)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, h := range hosts {
		if h.ID != c.ID && strings.TrimPrefix(h.Name, "/") != c.Name {
			continue
		}
		for _, m := range h.Mounts {
			out = append(out, m.Target)
		}
	}
	return out, nil
}

// Creates a real app (build.type: image) from the container's own image,
// it does not adopt the container's live state. Reuses handleCreateApp
// directly instead of duplicating its validation/secrets/placement logic.
func (rt *Router) handleClaimOrphanedContainer(w http.ResponseWriter, r *http.Request) {
	if rt.containers == nil {
		writeError(w, http.StatusNotImplemented, "container listing is not configured on this control plane")
		return
	}
	name := r.PathValue("name")
	c, ok := rt.requireOrphanedContainer(w, r, name)
	if !ok {
		return
	}

	var req claimOrphanedContainerRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req) // no body, or a malformed one, just falls through to the derived name below
	}
	appName := strings.TrimSpace(req.Name)
	if appName == "" {
		appName = deriveAppNameFromContainer(c.Name)
	}
	if appName == "" {
		writeError(w, http.StatusBadRequest, "could not derive an app name from this container's name; provide one explicitly")
		return
	}

	lost, err := rt.claimLostMounts(r.Context(), c)
	if err != nil {
		rt.internalError(w, "api: claim container: read mounts failed", err, slog.String("container", name))
		return
	}
	if len(lost) > 0 && !req.AcceptLosses {
		// Host mounts are root only and never shown to agents; others learn only that some exist.
		where := "this container has mounted"
		if _, restricted := rt.restrictedAgent(r); !restricted && !rt.callerIsAgent(r) && rt.callerHasAbility(r, AbilityRoot) {
			where = "mounted at " + strings.Join(lost, ", ")
		}
		writeError(w, http.StatusConflict, "a copy would not get the data "+where+"; manage the container where it is, or send accept_losses to create a stopped copy")
		return
	}
	ctx := r.Context()
	if len(lost) > 0 {
		ctx = context.WithValue(ctx, createStoppedKey{}, true)
	}

	createBody, err := json.Marshal(appResource{Name: appName, Image: c.Image, Port: containerClaimPort(c)})
	if err != nil {
		rt.internalError(w, "api: claim container: build create app request failed", err, slog.String("container", name))
		return
	}
	createReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/apps", bytes.NewReader(createBody))
	if err != nil {
		rt.internalError(w, "api: claim container: build create app request failed", err, slog.String("container", name))
		return
	}
	createReq.Header = r.Header.Clone()
	createReq.Header.Del("Content-Length")
	createReq.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	rt.handleCreateApp(rec, createReq)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(rec.Code)
	if _, err := w.Write(rec.Body.Bytes()); err != nil {
		rt.logger.Error("api: claim container: write response failed", slog.String("error", err.Error()), slog.String("container", name))
		return
	}
	if rec.Code != http.StatusCreated {
		return
	}
	rt.logger.Info("api: claimed orphaned container into a new app",
		slog.String("container", name), slog.String("app", appName))
}
