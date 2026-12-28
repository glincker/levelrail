package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/diskfree"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/hostpatch"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/kit/ids"
)

const (
	maxRuntimeUpdateBody = 1 << 10
	runtimeUpdateConfirm = "docker"
	runtimeUpdateDisk    = "/"
)

type runtimeContainers interface {
	ListLocalContainers(ctx context.Context) ([]docker.LocalContainer, error)
	InspectLocalContainer(ctx context.Context, name string) (docker.LocalContainer, error)
}

type runtimeUpdateResource struct {
	Supported   bool                     `json:"supported"`
	Reason      string                   `json:"reason,omitempty"`
	Manager     string                   `json:"manager,omitempty"`
	Packages    []hostpatch.Package      `json:"packages"`
	Checks      []hostpatch.RuntimeCheck `json:"checks"`
	Blocked     bool                     `json:"blocked"`
	Fingerprint string                   `json:"fingerprint,omitempty"`
}

func (rt *Router) registerRuntimeUpdateRoutes(mux *http.ServeMux) {
	// ref: 54a8234338af
	// Preview of a Docker Engine update: the runtime packages and preflight checks.
	mux.HandleFunc("GET /api/v1/nodes/{id}/runtime-update", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetRuntimeUpdate))
	// Back up databases, then update only the container runtime packages.
	mux.HandleFunc("POST /api/v1/nodes/{id}/runtime-update", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleStartRuntimeUpdate))
}

func (rt *Router) runtimeFacts(ctx context.Context, p *nodePatcher) hostpatch.RuntimeFacts {
	f := hostpatch.RuntimeFacts{
		Systemd:      p.runner.UnderSystemd(),
		MinFreeBytes: int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyRuntimeUpdateMinFreeMB)) << 20,
	}
	if info, err := diskfree.Stat(runtimeUpdateDisk); err == nil {
		f.FreeBytes = info.Free
	}
	if lr, ok := rt.dockerPinger.(liveRestorer); ok {
		if on, swarm, err := lr.LiveRestorePosture(ctx); err == nil {
			f.LiveRestoreKnown, f.LiveRestore = true, on && !swarm
		}
	}
	dc, ok := rt.dockerPinger.(runtimeContainers)
	if !ok {
		return f
	}
	all, err := dc.ListLocalContainers(ctx)
	if err != nil {
		rt.logger.Warn("api: runtime update: list containers failed", slog.String("error", err.Error()))
		return f
	}
	for _, c := range all {
		if !c.Running {
			continue
		}
		full, err := dc.InspectLocalContainer(ctx, c.Name)
		if err != nil {
			rt.logger.Warn("api: runtime update: inspect failed", slog.String("container", c.Name), slog.String("error", err.Error()))
			return f
		}
		if full.RestartPolicy == "" || full.RestartPolicy == "no" {
			f.NoRestart = append(f.NoRestart, c.Name)
		}
	}
	f.ContainersRead = true
	return f
}

// runtimeUpdatePlan simulates the update without changing anything.
func (rt *Router) runtimeUpdatePlan(ctx context.Context, p *nodePatcher, refresh bool) (runtimeUpdateResource, string, error) {
	out := runtimeUpdateResource{Packages: []hostpatch.Package{}, Checks: []hostpatch.RuntimeCheck{}}
	manager, bin, err := detectPatchManager(p.runner)
	if err != nil {
		out.Reason = err.Error()
		return out, "", nil
	}
	sctx, cancel := context.WithTimeout(ctx, p.applyTimeout(ctx, rt))
	defer cancel()
	all, err := simulatePatches(sctx, p.runner, manager, bin, refresh)
	if err != nil {
		return out, "", err
	}
	out.Supported, out.Manager = true, manager
	out.Packages = hostpatch.RuntimeOnly(all)
	out.Checks = hostpatch.RuntimePreflight(rt.runtimeFacts(ctx, p))
	out.Blocked = hostpatch.RuntimeBlocked(out.Checks)
	out.Fingerprint = patchPlanFingerprint(manager, true, out.Packages, nil)
	return out, bin, nil
}

// runtimeUpdateNode refuses other servers: the agent cannot install a chosen package set yet.
func (rt *Router) runtimeUpdateNode(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !rt.isLocalGuardNode(id) {
		writeCodedError(w, http.StatusNotImplemented, "patch_unsupported", "Docker Engine updates run on the control plane server only for now")
		return "", false
	}
	return rt.guardKey(id), true
}

func (rt *Router) handleGetRuntimeUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.runtimeUpdateNode(w, r); !ok {
		return
	}
	out, _, err := rt.runtimeUpdatePlan(r.Context(), rt.patcher(), false)
	if err != nil {
		rt.internalError(w, "api: runtime update: preview failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleStartRuntimeUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.runtimeUpdateNode(w, r)
	if !ok {
		return
	}
	body, ok := decodeJSON[struct {
		Fingerprint string `json:"fingerprint"`
		Confirm     string `json:"confirm"`
	}](w, r, maxRuntimeUpdateBody)
	if !ok {
		return
	}
	if body.Confirm != runtimeUpdateConfirm || body.Fingerprint == "" {
		writeError(w, http.StatusBadRequest, `type "docker" as confirm and send the fingerprint from the preview`)
		return
	}
	p := rt.patcher()
	if !p.waitScanned(r.Context(), rt) {
		writeCodedError(w, http.StatusConflict, "adoption_pending", "earlier upgrade units are still being checked, try again shortly")
		return
	}
	p.mu.Lock()
	if p.nodeBusyLocked(id) {
		p.mu.Unlock()
		writeCodedError(w, http.StatusConflict, "patch_in_progress", "a patch run is already in progress on this server")
		return
	}
	p.busy[id] = true
	p.mu.Unlock()
	started := false
	defer func() {
		if !started {
			p.release(id)
		}
	}()
	if rt.patchDeployBusy(r.Context()) {
		writeCodedError(w, http.StatusConflict, "deploy_in_progress", "a deploy is in progress, update after it finishes")
		return
	}
	plan, bin, err := rt.runtimeUpdatePlan(r.Context(), p, false)
	if err != nil {
		rt.internalError(w, "api: runtime update: simulate failed", err)
		return
	}
	switch {
	case !plan.Supported:
		writeCodedError(w, http.StatusConflict, "patch_unsupported", plan.Reason)
		return
	case plan.Blocked:
		writeCodedError(w, http.StatusConflict, "preflight_blocked", "a preflight check blocks the update, preview again to see which")
		return
	case plan.Fingerprint != body.Fingerprint:
		writeCodedError(w, http.StatusConflict, "preview_stale", "the package list changed since the preview, preview again")
		return
	case len(plan.Packages) == 0:
		writeCodedError(w, http.StatusConflict, "nothing_to_apply", "the container runtime is up to date")
		return
	}
	install := nodePatchPreviewResponse{Manager: plan.Manager, IncludeAll: true, Packages: plan.Packages, bin: bin}
	extras, err := rt.patchDependencyCheck(r.Context(), p, install)
	if err != nil {
		writeCodedError(w, http.StatusConflict, "simulation_failed", err.Error())
		return
	}
	if len(extras) > 0 {
		writeCodedError(w, http.StatusConflict, "preview_mismatch", "the update would also change other packages, apply it from the full patch preview instead")
		return
	}
	if err := rt.backupBeforeHostChange(r.Context(), id); err != nil {
		writeCodedError(w, http.StatusConflict, "safety_backup_failed", "the update did not start: "+err.Error())
		return
	}
	before := rt.patchAppsBefore(r.Context(), id)
	run := nodePatchRun{ID: ids.MustHex(8), NodeID: id, Actor: rt.actorForRequest(r), Manager: plan.Manager, IncludeAll: true,
		Status: patchRunRunning, StartedAt: time.Now(), Packages: patchNames(plan.Packages),
		AppsBefore: before, AppsChecking: len(before) > 0}
	p.record(run, rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyNodesPatchRunHistory))
	rt.auditNodePatch(r, run, "start")
	started = true
	actor := rt.accessActor(r)
	bg := context.WithoutCancel(r.Context())
	go func(run nodePatchRun) {
		defer p.release(id)
		done, late := rt.executePatchRun(bg, p, run, install)
		rt.saveNodePatchAudit(bg, actor, "", "", done, "finish")
		if late != nil {
			go rt.settleLatePatchRun(bg, p, actor, done, late)
		}
		if p.done != nil {
			p.done <- done.ID
		}
	}(run)
	if len(before) > 0 {
		go rt.watchPatchApps(bg, p, id, run.ID, before)
	}
	writeJSON(w, http.StatusAccepted, run)
}
