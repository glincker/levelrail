package api

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/probe"
)

type healthDetectResource struct {
	Name     string                   `json:"name"`
	Proposed string                   `json:"proposed_path,omitempty"`
	Current  string                   `json:"current_path,omitempty"`
	Attempts []healthDiscoveryAttempt `json:"attempts"`
	Applied  bool                     `json:"applied"`
}

type healthDetectRequest struct {
	Path    string `json:"path"`
	Confirm bool   `json:"confirm"`
}

// proposeHealthPath picks the first specific path that answered 2xx; "/" only when nothing else did.
func proposeHealthPath(attempts []healthDiscoveryAttempt) string {
	// ref: 8a114f1c6013
	root := ""
	for _, a := range attempts {
		switch {
		case !a.Success:
		case a.Path == "/":
			root = a.Path
		default:
			return a.Path
		}
	}
	return root
}

func (rt *Router) detectHealth(w http.ResponseWriter, r *http.Request) (healthDetectResource, probe.Target, bool) {
	name := r.PathValue("name")
	target, ok := rt.healthProbeTarget(w, r, name)
	if !ok {
		return healthDetectResource{}, target, false
	}
	found := discoverAppHealth(r.Context(), name, target)
	res := healthDetectResource{Name: name, Attempts: found.Attempts, Proposed: proposeHealthPath(found.Attempts)}
	if svc, err := rt.apps.GetDesiredService(r.Context(), name); err == nil && svc.Health != nil && svc.Health.Readiness != nil {
		res.Current = svc.Health.Readiness.Path
	}
	return res, target, true
}

// handleGetHealthDetect handles GET /api/v1/apps/{name}/health/detect and changes nothing.
func (rt *Router) handleGetHealthDetect(w http.ResponseWriter, r *http.Request) {
	if res, _, ok := rt.detectHealth(w, r); ok {
		writeJSON(w, http.StatusOK, res)
	}
}

// handleApplyHealthDetect saves a path that answers right now, restarts, and reverts if it then fails.
func (rt *Router) handleApplyHealthDetect(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req healthDetectRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "confirm is required")
		return
	}
	if rt.refuseRestart(w, r, name) {
		return
	}
	res, _, ok := rt.detectHealth(w, r)
	if !ok {
		return
	}
	if req.Path == "" {
		req.Path = res.Proposed
	}
	if !slices.ContainsFunc(res.Attempts, func(a healthDiscoveryAttempt) bool { return a.Success && a.Path == req.Path }) {
		writeError(w, http.StatusConflict, "that path does not answer with a 2xx status right now")
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: health detect: load app failed", err, slog.String("name", name))
		return
	}
	if svc.Health != nil && svc.Health.Readiness != nil {
		writeError(w, http.StatusConflict, "this app already has a readiness check, edit it in the health settings")
		return
	}
	next := &store.ServiceHealth{}
	if svc.Health != nil {
		c := *svc.Health
		next = &c
	}
	next.Readiness = &store.ServiceProbe{Path: req.Path}
	if err := validateHealth(next); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	upd, canSwap := rt.apps.(healthUpdater)
	if !canSwap {
		writeError(w, http.StatusNotImplemented, "conditional health updates are not available on this store")
		return
	}
	swapped, err := upd.UpdateServiceHealthIf(r.Context(), name, svc.Health, next)
	if err != nil {
		rt.internalError(w, "api: health detect: save failed", err, slog.String("name", name))
		return
	}
	if !swapped {
		writeCodedError(w, http.StatusConflict, "health_changed", healthChangedMessage)
		return
	}
	if err := rt.restartByRequest(r, name); err != nil {
		rt.internalError(w, "api: health detect: restart failed", err, slog.String("name", name))
		return
	}
	rt.nudgeController(application.ControllerName(name))
	go rt.verifyDetectedHealth(context.WithoutCancel(r.Context()), upd, name, req.Path, svc.Health, next)
	res.Applied, res.Current = true, req.Path
	writeJSON(w, http.StatusOK, res)
}

// verifyDetectedHealth restores the earlier config when the new check fails after the restart. It only
// overwrites the config it wrote itself.
func (rt *Router) verifyDetectedHealth(ctx context.Context, upd healthUpdater, name, path string, prev, applied *store.ServiceHealth) {
	time.Sleep(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyHealthDetectVerifyAfter))
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil || svc.Suspended {
		return
	}
	target, _, err := rt.runningProbeTarget(ctx, svc)
	if err == nil {
		prober := probe.New(nil, nil, probe.Limits{DefaultTimeout: discoverHealthPerPathTimeout})
		err = prober.Check(ctx, target, probe.Config{Path: path, Timeout: discoverHealthPerPathTimeout})
	}
	if err == nil {
		return
	}
	swapped, uerr := upd.UpdateServiceHealthIf(ctx, name, applied, prev)
	if uerr != nil {
		rt.logger.Error("api: health detect: revert failed", slog.String("name", name), slog.String("error", uerr.Error()))
		return
	}
	if swapped {
		rt.logger.Warn("api: health detect: check failed after restart, reverted", slog.String("name", name), slog.String("error", err.Error()))
		rt.nudgeController(application.ControllerName(name))
	}
}
