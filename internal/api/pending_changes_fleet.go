package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

const (
	msgApplyStopped     = "app is stopped, there is no container to restart"
	msgApplyStatic      = "a static site has no container to restart"
	msgApplyNothing     = "nothing waits for a restart"
	msgApplyFrozen      = "deploys are frozen: "
	msgApplyFreezeError = "freeze check failed"
	msgApplyUnreadable  = "could not read pending changes"
)

type fleetPendingApp struct {
	Name    string          `json:"name"`
	Changes []pendingChange `json:"changes"`
	// SkipReason says why apply-all leaves this app alone, empty when it is applied.
	SkipReason string `json:"skip_reason,omitempty"`
}

type fleetPendingResponse struct {
	Apps []fleetPendingApp `json:"apps"`
}

// handleFleetPendingChanges lists the apps the caller can deploy that are waiting for a restart.
// Key names are returned only with read:sensitive.
func (rt *Router) handleFleetPendingChanges(w http.ResponseWriter, r *http.Request) {
	// ref: 1076400087f7
	ctx := r.Context()
	p, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: fleet pending changes: resolve caller failed", err)
		return
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: fleet pending changes: list apps failed", err)
		return
	}
	sensitive := rt.callerHasAbility(r, AbilityReadSensitive)
	out := fleetPendingResponse{Apps: []fleetPendingApp{}}
	for _, svc := range services {
		if svc.Suspended || !p.allowed(AbilityDeploy, svc.Name) {
			continue
		}
		res, err := rt.computePendingChanges(ctx, svc)
		if err != nil {
			rt.logger.Error("api: fleet pending changes failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
			out.Apps = append(out.Apps, fleetPendingApp{Name: svc.Name, Changes: []pendingChange{}, SkipReason: msgApplyUnreadable})
			continue
		}
		if !res.Pending {
			continue
		}
		item := fleetPendingApp{Name: svc.Name, Changes: rt.nameInheritedChanges(ctx, svc, res.Changes)}
		if !sensitive || !p.allowed(AbilityReadSensitive, svc.Name) {
			for i := range item.Changes {
				item.Changes[i].Keys = nil
			}
		}
		if status, msg := rt.bulkApplyPending(ctx, r, svc, true); status != bulkStatusWouldRun {
			item.SkipReason = msg
		}
		out.Apps = append(out.Apps, item)
	}
	writeJSON(w, http.StatusOK, out)
}

// bulkApplyPending applies one app through the single route's own checks. The caller has
// already checked the deploy ability on it.
func (rt *Router) bulkApplyPending(ctx context.Context, r *http.Request, svc store.DesiredService, dryRun bool) (status, message string) {
	if svc.Suspended {
		return bulkStatusSkipped, msgApplyStopped
	}
	sub := r.Clone(ctx)
	// The bulk query (force) must not loosen the single route's checks.
	sub.URL.RawQuery = ""
	sub.SetPathValue("name", svc.Name)
	buf := &bufferedResponse{header: http.Header{}, status: http.StatusOK}
	res, ok := rt.checkApplyPending(buf, sub, svc.Name)
	if !ok {
		return applyRefusal(buf)
	}
	if !res.Pending {
		if rt.isStaticSiteApp(ctx, svc.Name) {
			return bulkStatusSkipped, msgApplyStatic
		}
		return bulkStatusSkipped, msgApplyNothing
	}
	// Stricter than the single route: an unattended batch never restarts into a freeze.
	frozen, reason, err := rt.freezeCheck(ctx, svc.Name)
	if err != nil {
		rt.logger.Error("api: bulk apply pending: freeze check failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return bulkStatusError, msgApplyFreezeError
	}
	if frozen {
		return bulkStatusSkipped, msgApplyFrozen + reason
	}
	if dryRun {
		return bulkStatusWouldRun, bulkActionApplyPending
	}
	rt.applyPending(buf, sub, svc.Name, res)
	if buf.status != http.StatusAccepted {
		return applyRefusal(buf)
	}
	return bulkStatusOK, ""
}

// applyRefusal turns the single route's error answer into a bulk row.
func applyRefusal(buf *bufferedResponse) (status, message string) {
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(buf.body.Bytes(), &body); err != nil || body.Error == "" {
		body.Error = http.StatusText(buf.status)
	}
	switch {
	case buf.status >= http.StatusInternalServerError && buf.status != http.StatusNotImplemented && buf.status != http.StatusInsufficientStorage:
		return bulkStatusError, body.Error
	case buf.status == http.StatusNotFound:
		return bulkStatusNotFound, body.Error
	case buf.status == http.StatusForbidden:
		return bulkStatusDenied, body.Error
	}
	return bulkStatusSkipped, body.Error
}
