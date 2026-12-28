package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/deploysmoke"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/probe"
)

// Probes every candidate path for real against the running container; never a guessed result.

// Every candidate is tried and reported, so a guess is never shown as confirmed.
var discoverHealthCandidatePaths = []string{
	"/healthz", "/health", "/api/health", "/ping", "/status", "/ready", "/readyz", "/",
}

const (
	// discoverHealthPerPathTimeout bounds one candidate path's attempt.
	discoverHealthPerPathTimeout = 2 * time.Second
	// discoverHealthTotalBudget bounds the whole request: len(discoverHealthCandidatePaths)
	// attempts at discoverHealthPerPathTimeout each, plus headroom, never
	// an indefinite wait on a wedged container.
	discoverHealthTotalBudget = 20 * time.Second
)

// healthDiscoveryAttempt is one candidate path's real, tried outcome.
type healthDiscoveryAttempt struct {
	Path string `json:"path"`
	// Success means a 2xx answer; Error names the status code on a mismatch.
	Success   bool   `json:"success"`
	Error     string `json:"error,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
}

// Found is set only when exactly one candidate succeeded; callers decide how to show other counts.
type healthDiscoveryResponse struct {
	Name     string                   `json:"name"`
	Attempts []healthDiscoveryAttempt `json:"attempts"`
	Found    string                   `json:"found,omitempty"`
}

// Returns 409 with no port, no running container or no way to reach the app's node, and 501 when no NodeRuntimeResolver is configured.
func (rt *Router) handleDiscoverAppHealth(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	probeTarget, ok := rt.healthProbeTarget(w, r, name)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, discoverAppHealth(r.Context(), name, probeTarget))
}

// healthProbeTarget resolves the running container's probe address, writing the refusal itself.
func (rt *Router) healthProbeTarget(w http.ResponseWriter, r *http.Request, name string) (probe.Target, bool) {
	svc, ok := rt.loadExecApp(w, r, name)
	if !ok {
		return probe.Target{}, false
	}
	if svc.Port == 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("app %q has no port configured, nothing to probe", name))
		return probe.Target{}, false
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "health discovery is not configured on this control plane")
		return probe.Target{}, false
	}
	target, status, err := rt.runningProbeTarget(r.Context(), svc)
	if err != nil {
		rt.logger.Warn("api: discover app health: no probe target", slog.String("error", err.Error()), slog.String("name", name), slog.String("node_id", svc.NodeID))
		msg := err.Error()
		if status == http.StatusInternalServerError {
			msg = "internal error"
		}
		writeError(w, status, msg)
		return probe.Target{}, false
	}
	return target, true
}

func (rt *Router) runningProbeTarget(ctx context.Context, svc *store.DesiredService) (probe.Target, int, error) {
	nodeRuntime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		return probe.Target{}, http.StatusBadGateway, errors.New("app's node is not currently reachable")
	}
	target := application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce)
	inspectCtx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
	state, err := nodeRuntime.InspectByName(inspectCtx, target)
	cancel()
	if err != nil {
		return probe.Target{}, http.StatusInternalServerError, fmt.Errorf("inspect container %s: %w", target, err)
	}
	if state == nil || !state.Running {
		return probe.Target{}, http.StatusConflict, errors.New("app has no running container")
	}
	nodeID := svc.NodeID
	if rt.isLocalNode(nodeID) {
		nodeID = ""
	}
	probeTarget, err := application.PortProbeTarget(ctx, rt.meshPaths, nodeRuntime, state, svc.Port, nodeID)
	if err != nil {
		return probe.Target{}, http.StatusConflict, err
	}
	return probeTarget, http.StatusOK, nil
}

// discoverAppHealth runs the actual probing, split out from the HTTP
// handler so it is testable without an httptest round trip per case.
func discoverAppHealth(ctx context.Context, name string, target probe.Target) healthDiscoveryResponse {
	budgetCtx, cancel := context.WithTimeout(ctx, discoverHealthTotalBudget)
	defer cancel()

	prober := probe.New(nil, nil, probe.Limits{DefaultTimeout: discoverHealthPerPathTimeout})
	if target.Remote != nil {
		target.Remote = deploysmoke.RemoteOnly{RemoteChecker: target.Remote}
	}

	attempts := make([]healthDiscoveryAttempt, 0, len(discoverHealthCandidatePaths))
	var successes []string
	for _, path := range discoverHealthCandidatePaths {
		start := time.Now()
		attemptErr := prober.Check(budgetCtx, target, probe.Config{Path: path, Timeout: discoverHealthPerPathTimeout})
		a := healthDiscoveryAttempt{Path: path, LatencyMs: time.Since(start).Milliseconds()}
		if attemptErr == nil {
			a.Success = true
			successes = append(successes, path)
		} else {
			a.Error = attemptErr.Error()
		}
		attempts = append(attempts, a)
	}

	resp := healthDiscoveryResponse{Name: name, Attempts: attempts}
	if len(successes) == 1 {
		resp.Found = successes[0]
	}
	return resp
}
