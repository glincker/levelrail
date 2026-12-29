package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/metrics"
	"github.com/glincker/levelrail/internal/store"
)

const (
	detectMetricsPath = "/metrics"
	// Bounds for one detection run: how many ports are tried and for how long in total.
	envAppMetricsDetectMaxPorts = "APP_METRICS_DETECT_MAX_PORTS"
	envAppMetricsDetectBudget   = "APP_METRICS_DETECT_BUDGET"
	defaultDetectMaxPorts       = 8
	// No setting can turn a detection run into a port scan.
	ceilingDetectMaxPorts = 32
	defaultDetectBudget   = 20 * time.Second
)

// detectRunning holds the apps with a detection in flight.
var detectRunning sync.Map

type detectRunKey struct {
	rt  *Router
	app string
}

func detectMaxPorts() int {
	return min(envIntDefault(envAppMetricsDetectMaxPorts, defaultDetectMaxPorts), ceilingDetectMaxPorts)
}

const detectExistsMessage = "a scrape target is already set; pass replace=true to overwrite it"

// mayWriteTarget is false, with the response written, when a target exists and replace was not asked.
func (rt *Router) mayWriteTarget(w http.ResponseWriter, r *http.Request, db appMetricsStore, app string) bool {
	if r.URL.Query().Get("replace") == "true" {
		return true
	}
	_, err := db.GetAppMetricsTarget(r.Context(), app)
	switch {
	case errors.Is(err, store.ErrAppMetricsTargetNotFound):
		return true
	case err != nil:
		rt.internalError(w, "api: detect scrape target: load target failed", err)
	default:
		writeError(w, http.StatusConflict, detectExistsMessage)
	}
	return false
}

// Reasons a detection run found nothing.
const (
	detectReasonNotRunning = "not_running"
	detectReasonNoPorts    = "no_ports"
	detectReasonNotFound   = "not_found"
)

// detectScrapeResource never carries anything the app answered with.
type detectScrapeResource struct {
	Found  bool   `json:"found"`
	Port   int    `json:"port,omitempty"`
	Path   string `json:"path,omitempty"`
	Reason string `json:"reason,omitempty"`
	Tried  []int  `json:"tried"`
}

// detectCandidates puts the declared port first, then the listening ones, up to limit.
func detectCandidates(declared int, listening []int, limit int) []int {
	// ref: d6a3a015db04
	out := []int{}
	for _, p := range append([]int{declared}, listening...) {
		if len(out) >= limit {
			break
		}
		if metrics.ValidatePort(p) == nil && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// firstMetricsPort returns the first port try accepts, and the ports it tried.
func firstMetricsPort(ctx context.Context, ports []int, try func(context.Context, int) bool) (int, []int) {
	tried := []int{}
	for _, p := range ports {
		if ctx.Err() != nil {
			break
		}
		tried = append(tried, p)
		if try(ctx, p) {
			return p, tried
		}
	}
	return 0, tried
}

// handleDetectScrapeTarget handles POST /api/v1/apps/{name}/scrape-target/detect: it probes
// only the app's own container address and saves the first /metrics endpoint that parses.
func (rt *Router) handleDetectScrapeTarget(w http.ResponseWriter, r *http.Request) {
	svc, db, ok := rt.appMetricsApp(w, r)
	if !ok {
		return
	}
	if rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "app metrics are not available on this control plane")
		return
	}
	key := detectRunKey{rt: rt, app: svc.Name}
	if _, busy := detectRunning.LoadOrStore(key, true); busy {
		writeError(w, http.StatusConflict, "a detection is already running for this app")
		return
	}
	defer detectRunning.Delete(key)
	if !rt.mayWriteTarget(w, r, db, svc.Name) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), envDurationOr(envAppMetricsDetectBudget, defaultDetectBudget))
	defer cancel()
	out := detectScrapeResource{Tried: []int{}}
	ip, err := rt.appContainerNetworkIP(ctx, svc)
	if err != nil {
		out.Reason = detectReasonNotRunning
		writeJSON(w, http.StatusOK, out)
		return
	}
	// The socket table needs exec; without it only the declared port is tried.
	var listening listeningPortsResource
	if rt.execRuntime != nil && svc.ExecEnabled {
		rt.probeListening(ctx, &svc, &listening)
	}
	ports := detectCandidates(svc.Port, listening.Listening, detectMaxPorts())
	if len(ports) == 0 {
		out.Reason = detectReasonNoPorts
		writeJSON(w, http.StatusOK, out)
		return
	}
	lim := rt.appMetricsLimits(ctx)
	client := metrics.NewClient(lim.Timeout)
	port, tried := firstMetricsPort(ctx, ports, func(ctx context.Context, p int) bool {
		target, err := metrics.TargetURL(ip, p, detectMetricsPath)
		if err != nil {
			return false
		}
		samples, _, err := metrics.Scrape(ctx, client, target, lim)
		return err == nil && len(samples) > 0
	})
	out.Tried = tried
	if port == 0 {
		out.Reason = detectReasonNotFound
		writeJSON(w, http.StatusOK, out)
		return
	}
	// Someone may have saved a target while the ports were being probed.
	if !rt.mayWriteTarget(w, r, db, svc.Name) {
		return
	}
	if err := db.SetAppMetricsTarget(r.Context(), store.AppMetricsTarget{App: svc.Name, Port: port, Path: detectMetricsPath}); err != nil {
		rt.internalError(w, "api: save detected scrape target failed", err)
		return
	}
	rt.auditScrapeTarget(r, AuditActionAppScrapeTargetSet, svc.Name, port, detectMetricsPath, http.StatusOK)
	out.Found, out.Port, out.Path = true, port, detectMetricsPath
	writeJSON(w, http.StatusOK, out)
}
