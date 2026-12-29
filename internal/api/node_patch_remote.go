package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/hostpatch"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ids"
)

const patchDisabledReason = "OS updates from this control plane are off for this server; a root user can enable them on the server's page"

// Caps on what another server may send; a plan over them is refused, not trimmed.
const (
	maxRemotePatchPackages = 5000
	maxRemotePatchField    = 256
	maxRemotePatchMessage  = 2000
	maxRemotePatchOutput   = 64 << 10
	patchPendingKey        = "node_patch_remote_runs"
)

var remotePatchFingerprint = lazyre.New(`^[0-9a-f]{64}$`)

// pendingPatchRun is what a restarted control plane needs to finish and audit a remote run.
type pendingPatchRun struct {
	Run       nodePatchRun `json:"run"`
	ActorKind string       `json:"actor_kind"`
	ActorID   string       `json:"actor_id"`
	ActorName string       `json:"actor_name"`
}

func checkRemotePlan(plan *hostpatch.Plan) error {
	// ref: b03d9d64c78c
	switch plan.Manager {
	case hostpatch.ManagerAPT, hostpatch.ManagerDNF, hostpatch.ManagerYUM:
	default:
		return errors.New("node sent an unknown package manager")
	}
	if !remotePatchFingerprint.MatchString(plan.Fingerprint) {
		return errors.New("node sent an invalid plan fingerprint")
	}
	if len(plan.Packages)+len(plan.Held) > maxRemotePatchPackages {
		return errors.New("node sent too many packages")
	}
	for _, pkg := range slices.Concat(plan.Packages, plan.Held) {
		if max(len(pkg.Name), len(pkg.CurrentVersion), len(pkg.NewVersion), len(pkg.Source)) > maxRemotePatchField ||
			!hostpatch.PackageName.MatchString(pkg.Name) {
			return errors.New("node sent an invalid package")
		}
	}
	return nil
}

func clipHead(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

func clipTail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[len(s)-n:], "")
}

// editPendingPatchRuns is a no-op on a store that cannot persist settings.
func (rt *Router) editPendingPatchRuns(ctx context.Context, p *nodePatcher, actor string, mutate func(map[string]pendingPatchRun)) error {
	st, ok := rt.nodes.(patchBatchStore)
	if !ok {
		return nil
	}
	p.pendingMu.Lock()
	defer p.pendingMu.Unlock()
	pending, err := rt.readPendingPatchRuns(ctx, st)
	if err != nil {
		return err
	}
	mutate(pending)
	raw, err := json.Marshal(pending)
	if err != nil {
		return fmt.Errorf("encode pending patch runs: %w", err)
	}
	return st.SetFixitSetting(ctx, patchPendingKey, string(raw), actor, time.Now())
}

func (rt *Router) readPendingPatchRuns(ctx context.Context, st patchBatchStore) (map[string]pendingPatchRun, error) {
	raw, found, err := st.GetFixitSetting(ctx, patchPendingKey)
	if err != nil {
		return nil, fmt.Errorf("read pending patch runs: %w", err)
	}
	pending := map[string]pendingPatchRun{}
	if found {
		if err := json.Unmarshal([]byte(raw), &pending); err != nil {
			rt.logger.Warn("api: node patch: saved runs are unreadable, starting over", slog.String("error", err.Error()))
			pending = map[string]pendingPatchRun{}
		}
	}
	return pending, nil
}

func (rt *Router) dropPendingPatchRun(ctx context.Context, p *nodePatcher, nodeID, actor string) {
	if err := rt.editPendingPatchRuns(ctx, p, actor, func(m map[string]pendingPatchRun) { delete(m, nodeID) }); err != nil {
		rt.logger.Warn("api: node patch: clear saved run failed", slog.String("node_id", nodeID), slog.String("error", err.Error()))
	}
}

// resumeRemotePatchRuns picks up remote runs a previous process was still polling, so each gets its finish audit.
func (rt *Router) resumeRemotePatchRuns(ctx context.Context, p *nodePatcher) {
	st, ok := rt.nodes.(patchBatchStore)
	if !ok {
		return
	}
	pending, err := rt.readPendingPatchRuns(ctx, st)
	if err != nil {
		rt.logger.Warn("api: node patch: resume remote runs failed", slog.String("error", err.Error()))
		return
	}
	for id, e := range pending {
		p.mu.Lock()
		p.busy[id] = true
		p.mu.Unlock()
		p.record(e.Run, rt.runtimeSettings.Int(ctx, runtimesettings.KeyNodesPatchRunHistory))
		go func() {
			defer p.release(id)
			rt.watchRemotePatch(ctx, p, accessActor{kind: e.ActorKind, id: e.ActorID, name: e.ActorName}, e.Run, nil)
		}()
	}
}

// hostPatchNode is a remote node's transport that can run OS updates.
type hostPatchNode interface {
	HostPatchSupported() bool
	HostPatch(ctx context.Context, req hostpatch.Request) (hostpatch.Response, error)
}

// nodeOSUpdateStore holds the per node opt in; a store without it leaves every remote node off.
type nodeOSUpdateStore interface {
	NodeOSUpdatesEnabled(ctx context.Context, nodeID string) (bool, error)
	SetNodeOSUpdates(ctx context.Context, nodeID string, enabled bool, by string) error
}

type nodeOSUpdatesResource struct {
	Local     bool `json:"local"`
	Enabled   bool `json:"enabled"`
	Supported bool `json:"supported"`
}

type nodeOSUpdatesRequest struct {
	Enabled *bool `json:"enabled"`
}

func (rt *Router) hostPatchNodeFor(id string) (hostPatchNode, bool) {
	runtime, err := rt.execRuntimeFor(id)
	if err != nil {
		return nil, false
	}
	node, ok := runtime.(hostPatchNode)
	if !ok || !node.HostPatchSupported() {
		return nil, false
	}
	return node, true
}

func (rt *Router) patchNodeExists(w http.ResponseWriter, r *http.Request, id string) bool {
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return false
	} else if err != nil {
		rt.internalError(w, "api: node patch: look up node failed", err, slog.String("node_id", id))
		return false
	}
	return true
}

// patchOptedIn writes the refusal itself; it fails closed on any read problem.
func (rt *Router) patchOptedIn(w http.ResponseWriter, r *http.Request, id string) bool {
	st, ok := rt.nodes.(nodeOSUpdateStore)
	if ok {
		enabled, err := st.NodeOSUpdatesEnabled(r.Context(), id)
		if err != nil {
			rt.internalError(w, "api: node patch: read opt in failed", err, slog.String("node_id", id))
			return false
		}
		if enabled {
			return true
		}
	}
	writeCodedError(w, http.StatusConflict, hostpatch.CodeDisabled, patchDisabledReason)
	return false
}

// handleGetNodeOSUpdates handles GET /api/v1/nodes/{id}/os-updates.
func (rt *Router) handleGetNodeOSUpdates(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if rt.isLocalGuardNode(id) {
		writeJSON(w, http.StatusOK, nodeOSUpdatesResource{Local: true, Enabled: true, Supported: true})
		return
	}
	if !rt.patchNodeExists(w, r, id) {
		return
	}
	var out nodeOSUpdatesResource
	if st, ok := rt.nodes.(nodeOSUpdateStore); ok {
		enabled, err := st.NodeOSUpdatesEnabled(r.Context(), id)
		if err != nil {
			rt.internalError(w, "api: get node os updates failed", err, slog.String("node_id", id))
			return
		}
		out.Enabled = enabled
	}
	_, out.Supported = rt.hostPatchNodeFor(id)
	writeJSON(w, http.StatusOK, out)
}

// handleSetNodeOSUpdates handles PUT /api/v1/nodes/{id}/os-updates: the root only per node opt in.
func (rt *Router) handleSetNodeOSUpdates(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if rt.isLocalGuardNode(id) {
		writeError(w, http.StatusBadRequest, "the control plane's own host needs no opt in")
		return
	}
	var req nodeOSUpdatesRequest
	if !decodePatchBody(w, r, &req) {
		return
	}
	if req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return
	}
	if !rt.patchNodeExists(w, r, id) {
		return
	}
	st, ok := rt.nodes.(nodeOSUpdateStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "node OS updates are not configured on this control plane")
		return
	}
	if err := st.SetNodeOSUpdates(r.Context(), id, *req.Enabled, rt.actorForRequest(r)); err != nil {
		rt.internalError(w, "api: set node os updates failed", err, slog.String("node_id", id))
		return
	}
	rt.auditNodeOSUpdates(r, *req.Enabled)
	out := nodeOSUpdatesResource{Enabled: *req.Enabled}
	_, out.Supported = rt.hostPatchNodeFor(id)
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) auditNodeOSUpdates(r *http.Request, enabled bool) {
	if rt.auditLog == nil {
		return
	}
	entryID, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: node os updates audit id failed", slog.String("error", err.Error()))
		return
	}
	a := rt.accessActor(r)
	entry := store.AuditEntry{
		ID: entryID, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, StatusCode: http.StatusOK,
		Path:       fmt.Sprintf("%s#enabled=%t", r.URL.Path, enabled),
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.UserAgent()),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: node os updates audit save failed", slog.String("error", err.Error()))
	}
}

func writePatchRefusal(w http.ResponseWriter, res hostpatch.Response) {
	status := http.StatusConflict
	switch res.Code {
	case hostpatch.CodeUnsupported, hostpatch.CodeNoManager:
		status = http.StatusNotImplemented
	}
	writeCodedError(w, status, clipHead(res.Code, maxRemotePatchField), clipHead(maskPatchOutput(res.Message), maxRemotePatchMessage))
}

func (rt *Router) remotePatchPreview(w http.ResponseWriter, r *http.Request, p *nodePatcher, id string, node hostPatchNode, req nodePatchPreviewRequest) {
	ctx, cancel := context.WithTimeout(r.Context(), p.applyTimeout(r.Context(), rt))
	defer cancel()
	res, err := node.HostPatch(ctx, hostpatch.Request{Verb: hostpatch.VerbPreview, IncludeAll: req.IncludeAll, Refresh: req.Refresh})
	if err != nil {
		rt.internalError(w, "api: node patch preview on node failed", err, slog.String("node_id", id))
		return
	}
	if res.Code != "" {
		writePatchRefusal(w, res)
		return
	}
	if res.Plan == nil {
		rt.internalError(w, "api: node patch preview failed", errors.New("node sent no plan"), slog.String("node_id", id))
		return
	}
	if err := checkRemotePlan(res.Plan); err != nil {
		rt.internalError(w, "api: node patch preview refused", err, slog.String("node_id", id))
		return
	}
	out := nodePatchPreviewResponse{
		NodeID: id, Manager: res.Plan.Manager, IncludeAll: req.IncludeAll,
		Packages: append([]nodePatchPackage{}, res.Plan.Packages...), Held: append([]nodePatchPackage{}, res.Plan.Held...),
		OtherAvailable: res.Plan.OtherAvailable, RebootRequiredNow: res.Plan.RebootRequiredNow, RebootLikely: res.Plan.RebootLikely,
		PreviewID: ids.MustHex(16), ExpiresAt: time.Now().Add(rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyNodesPatchPreviewTTL)),
	}
	p.mu.Lock()
	p.previews[id] = patchPreviewRecord{id: out.PreviewID, fingerprint: res.Plan.Fingerprint, includeAll: req.IncludeAll,
		expires: out.ExpiresAt, manager: out.Manager, packages: patchNames(out.Packages), held: patchNames(out.Held)}
	p.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) remotePatchApply(w http.ResponseWriter, r *http.Request, p *nodePatcher, id string, node hostPatchNode, req nodePatchApplyRequest) {
	if req.RebootIfRequired {
		writeCodedError(w, http.StatusBadRequest, "reboot_unsupported", "rebooting another server is not supported yet; apply without reboot_if_required and reboot it yourself")
		return
	}
	p.mu.Lock()
	if p.busy[id] {
		p.mu.Unlock()
		writeCodedError(w, http.StatusConflict, "patch_in_progress", "a patch run is already in progress on this node")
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
		writeCodedError(w, http.StatusConflict, "deploy_in_progress", "a deploy is in progress; apply patches after it finishes")
		return
	}
	p.mu.Lock()
	rec, have := p.previews[id]
	if have && rec.id == req.PreviewID {
		delete(p.previews, id)
	}
	p.mu.Unlock()
	if !have || rec.id != req.PreviewID || time.Now().After(rec.expires) {
		writeCodedError(w, http.StatusConflict, "preview_expired", "this preview is unknown or expired; run a new patch preview")
		return
	}
	if rec.includeAll != req.IncludeAll {
		writeCodedError(w, http.StatusConflict, "preview_mismatch", "include_all must match the preview; run a new patch preview")
		return
	}
	run := nodePatchRun{ID: ids.MustHex(8), NodeID: id, Actor: rt.actorForRequest(r), Manager: rec.manager, IncludeAll: req.IncludeAll,
		Status: patchRunRunning, StartedAt: time.Now(), Packages: rec.packages, Held: rec.held}
	actor := rt.accessActor(r)
	bg := context.WithoutCancel(r.Context())
	// Saved before the node is asked, so a restart at any later point still finishes the run.
	if err := rt.editPendingPatchRuns(bg, p, run.Actor, func(m map[string]pendingPatchRun) {
		m[id] = pendingPatchRun{Run: run, ActorKind: actor.kind, ActorID: actor.id, ActorName: actor.name}
	}); err != nil {
		rt.internalError(w, "api: node patch: save run failed", err, slog.String("node_id", id))
		return
	}
	ctx, cancel := context.WithTimeout(bg, p.applyTimeout(r.Context(), rt))
	defer cancel()
	res, err := node.HostPatch(ctx, hostpatch.Request{Verb: hostpatch.VerbApply, IncludeAll: req.IncludeAll, Fingerprint: rec.fingerprint, RunID: run.ID})
	switch {
	case errors.Is(err, agent.ErrReplyLost):
		// The node may have started the install before the reply was lost, so keep polling it.
		rt.logger.Warn("api: node patch apply reply lost", slog.String("node_id", id), slog.String("run_id", run.ID), slog.String("error", err.Error()))
	case err != nil:
		rt.dropPendingPatchRun(bg, p, id, run.Actor)
		writeCodedError(w, http.StatusBadGateway, "patch_apply_failed", clipHead(maskPatchOutput(err.Error()), maxRemotePatchMessage))
		return
	case res.Code != "":
		rt.dropPendingPatchRun(bg, p, id, run.Actor)
		writePatchRefusal(w, res)
		return
	}
	p.record(run, rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyNodesPatchRunHistory))
	rt.auditNodePatch(r, run, "start")
	started = true
	go func(run nodePatchRun) {
		defer p.release(id)
		rt.watchRemotePatch(bg, p, actor, run, res.Run)
	}(run)
	writeJSON(w, http.StatusAccepted, run)
}

// watchRemotePatch polls the node until the install ends or the wait times out; the node itself refuses a second install.
func (rt *Router) watchRemotePatch(ctx context.Context, p *nodePatcher, actor accessActor, run nodePatchRun, got *hostpatch.Run) {
	lines := rt.runtimeSettings.Int(ctx, runtimesettings.KeyNodesPatchOutputTailLines)
	deadline := time.NewTimer(p.applyTimeout(ctx, rt))
	defer deadline.Stop()
	tick := time.NewTicker(p.pollInterval(ctx, rt))
	defer tick.Stop()
wait:
	for got == nil || got.Status == hostpatch.RunRunning {
		select {
		case <-deadline.C:
			run.Status = patchRunTimedOut
			run.RebootNote = "the upgrade may still be running on the server; check it there"
			break wait
		case <-tick.C:
		}
		// Looked up each time: after a restart or reconnect the agent has a new session.
		node, ok := rt.hostPatchNodeFor(run.NodeID)
		if !ok {
			continue
		}
		qctx, cancel := context.WithTimeout(ctx, patchUnitQueryPolls*p.pollInterval(ctx, rt))
		res, err := node.HostPatch(qctx, hostpatch.Request{Verb: hostpatch.VerbStatus, RunID: run.ID, OutputLines: lines})
		cancel()
		if err == nil && res.Run != nil {
			got = res.Run
		}
	}
	if run.Status != patchRunTimedOut && got != nil {
		applyRemotePatchResult(&run, got, lines)
	}
	finished := time.Now()
	run.FinishedAt = &finished
	p.update(run)
	rt.saveNodePatchAudit(ctx, actor, "", "", run, "finish")
	rt.dropPendingPatchRun(ctx, p, run.NodeID, run.Actor)
	rt.logger.Info("api: node patch run finished", slog.String("node_id", run.NodeID), slog.String("run_id", run.ID), slog.String("status", run.Status))
	if p.done != nil {
		p.done <- run.ID
	}
}

// applyRemotePatchResult treats everything the node sent as untrusted: unknown states fail and text is masked.
func applyRemotePatchResult(run *nodePatchRun, got *hostpatch.Run, lines int) {
	run.ExitCode = got.ExitCode
	run.OutputTail = clipTail(lastPatchLines(got.OutputTail, lines), maxRemotePatchOutput)
	run.Status = patchRunFailed
	if got.Status == hostpatch.RunSucceeded {
		run.Status = patchRunSucceeded
	}
	run.Error = clipHead(maskPatchOutput(got.Error), maxRemotePatchMessage)
	if got.RebootRequired {
		run.RebootRequired = true
		run.RebootNote = "a reboot is required to finish this update; drain the server, then reboot it"
	}
	if got.After != nil {
		run.PatchStatusAfter = &nodePatchCounts{Total: got.After.Total, Security: got.After.Security}
	}
}
