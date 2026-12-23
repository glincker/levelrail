package api

import (
	"context"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/adopt"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/envsensitive"
)

const (
	envAdoptTimeout     = "APP_ADOPT_DISCOVERY_TIMEOUT"
	defaultAdoptTimeout = 30 * time.Second
	msgAgentNoHostRead  = "agents cannot inspect the host's containers, a human must"
)

// adoptEnvSecret marks a variable that looks secret by name or by value; the value goes no further.
func adoptEnvSecret(name, value string) bool {
	// ref: 9037d0101f9d
	return envsensitive.Name(name) || envsensitive.Value(name, value)
}

// handleAdoptDiscovery lists containers on this host that could be adopted. It only inspects.
func (rt *Router) handleAdoptDiscovery(w http.ResponseWriter, r *http.Request) {
	if _, restricted := rt.restrictedAgent(r); restricted || rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, msgAgentNoHostRead)
		return
	}
	runtime, ok := rt.localDockerRuntime()
	inspector, can := runtime.(docker.HostContainerInspector)
	if !ok || !can {
		writeError(w, http.StatusNotImplemented, "docker is not available on this control plane")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), envDuration(envAdoptTimeout, defaultAdoptTimeout))
	defer cancel()
	hosts, err := inspector.InspectHostContainers(ctx, adoptEnvSecret)
	if err != nil {
		rt.internalError(w, "api: adopt discovery failed", err)
		return
	}
	rep := adopt.FindOwn(hosts, readSelf()).Hide(adopt.Build(hosts))
	rt.markAdopted(ctx, &rep)
	writeJSON(w, http.StatusOK, rep)
}
