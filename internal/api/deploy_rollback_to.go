package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/rollbackref"
	"github.com/glincker/levelrail/internal/store"
)

// rollbackPin returns target's rollback pin, or nil when none is recorded.
func (rt *Router) rollbackPin(ctx context.Context, target store.DeployAttempt) *store.RollbackPin {
	if rt.deployGate == nil {
		return nil
	}
	pin, err := rt.deployGate.GetRollbackPin(ctx, target.ServiceName, target.ID)
	if err != nil {
		rt.logger.Warn("api: rollback: load pin failed", slog.String("error", err.Error()), slog.String("deploy_id", target.ID))
		return nil
	}
	return pin
}

// rollbackImageRef returns the image reference that redeploys exactly the
// content target recorded, or an HTTP status and message when it cannot.
func (rt *Router) rollbackImageRef(ctx context.Context, target store.DeployAttempt, pin *store.RollbackPin) (ref string, status int, msg string) {
	inspector, _ := rt.imageResolver.(docker.ImageInspector)
	ref, status, msg = rollbackref.Resolve(ctx, inspector, rt.logger, target, pin)
	if status == 0 {
		// Refused here, before anything stops or changes.
		if why := rt.rollbackRefArch(ctx, target, pin, ref); why != "" {
			return "", http.StatusConflict, why
		}
	}
	return ref, status, msg
}

// handleRollbackToDeploy handles POST /api/v1/apps/{name}/deploys/{deployId}/rollback:
// redeploys the content a past succeeded deploy recorded, pinned by digest
// or rollback pin, with its config restored (?config=false keeps the
// current config), through the same freeze, approval and readiness gates.
func (rt *Router) handleRollbackToDeploy(w http.ResponseWriter, r *http.Request) {
	target, ok := rt.lookupAppAttempt(w, r)
	if !ok {
		return
	}
	var req deployTriggerRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	// Held through the desired-row save (secret deletes do not bump the revision), released before notifying.
	unlock := lockAppName(target.ServiceName)
	defer unlock()
	existing, err := rt.apps.GetDesiredService(r.Context(), target.ServiceName)
	if err != nil {
		rt.internalError(w, "api: rollback: load app failed", err, slog.String("name", target.ServiceName))
		return
	}
	if isStaticAttempt(*target) {
		unlock()
		fo := req.freezeOverride
		fo.rollback = true
		// Checked first so a refused rollback never records a freeze override.
		if rt.refuseIfProtectedEnvironment(w, r, target.ServiceName, hintRuntimeChangeProtected) {
			return
		}
		if _, ok := rt.freezeGate(w, r, target.ServiceName, fo); !ok {
			return
		}
		mark := ingress.PassMark()
		status, msg, cdnWarning := rt.rollbackStatic(r.Context(), *target)
		if status != 0 {
			writeError(w, status, msg)
			return
		}
		serving := rt.waitStaticServing(r.Context(), mark)
		res := toAppResource(*existing)
		writeJSON(w, http.StatusAccepted, deployTriggerResult{appResource: &res, CDNWarning: cdnWarning, Serving: serving})
		return
	}
	pin := rt.rollbackPin(r.Context(), *target)
	ref, status, msg := rt.rollbackImageRef(r.Context(), *target, pin)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	req.Image = ref
	req.releaseID = rt.rollbackReleaseID(r.Context(), *target)
	restored := *existing
	if r.URL.Query().Get("config") != "false" {
		shared, err := deploy.SharedSecretKeys(r.Context(), rt.apps, *existing)
		if err != nil {
			rt.internalError(w, "api: rollback: list shared secrets failed", err, slog.String("name", target.ServiceName))
			return
		}
		restored = deploy.RestoreAttempt(*existing, *target, shared)
	} else {
		deploy.MarkRollback(&restored, *target)
		req.keepConfig = true
	}
	contractDone, ok := rt.envContractWriteGuardService(w, r, existing, &restored)
	if !ok {
		return
	}
	req.contractDone = contractDone
	req.release = unlock
	if deploy.LocalOnlyRef(pin, ref) {
		restored.PullPolicy = ""
		req.Pull = false
	}
	rt.applyDeploy(w, r, restored, req, target.ID)
}

// withRollbackProcesses restores the processes of a rollback that names only
// an image, or the attempt id when known. A history read failure keeps them.
func (rt *Router) withRollbackProcesses(ctx context.Context, svc store.DesiredService, id, image string) store.DesiredService {
	if rt.deployAttempts == nil {
		return svc
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
	if err != nil {
		rt.logger.Warn("api: rollback: list deploy attempts failed, processes kept", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return svc
	}
	return deploy.RollbackProcesses(svc, attempts, id, image)
}

const (
	rollbackNoteMark = "RollbackTo: "
	rollbackKeepMark = "KeepConfig"
)

// rollbackNote is what a rollback held for approval carries: its target and the config choice.
func rollbackNote(to string, keepConfig bool) string {
	if keepConfig {
		return rollbackNoteMark + to + " " + rollbackKeepMark
	}
	return rollbackNoteMark + to
}

// parseRollbackNote reads rollbackNote back; the id may be followed by other text.
func parseRollbackNote(note string) (to string, keepConfig, ok bool) {
	_, rest, ok := strings.Cut(note, rollbackNoteMark)
	fields := strings.Fields(rest)
	if !ok || len(fields) == 0 {
		return "", false, false
	}
	return strings.TrimSuffix(fields[0], "."), len(fields) > 1 && fields[1] == rollbackKeepMark, true
}
