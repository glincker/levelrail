package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ids"
)

const (
	patchBatchKey         = "node_patch_batch"
	patchBatchPending     = "pending"
	patchBatchSkipped     = "skipped"
	patchBatchInterrupted = "interrupted"
	patchBatchStopped     = "stopped"
	patchBatchRestartNote = "the control plane restarted, so the run ended; check the server that was running before you start again"
)

type patchBatchServer struct {
	NodeID         string `json:"node_id"`
	Name           string `json:"name"`
	Status         string `json:"status"`
	Packages       int    `json:"packages"`
	RunID          string `json:"run_id,omitempty"`
	Error          string `json:"error,omitempty"`
	RebootRequired bool   `json:"reboot_required"`
	// AlreadyDown names apps that were unhealthy before this server was touched, so they are not blamed on the update.
	AlreadyDown []string `json:"already_down,omitempty"`
	Phase       string   `json:"phase,omitempty"`
}

type patchBatch struct {
	ID            string             `json:"id"`
	Actor         string             `json:"actor"`
	Status        string             `json:"status"`
	Error         string             `json:"error,omitempty"`
	StopRequested bool               `json:"stop_requested,omitempty"`
	Servers       []patchBatchServer `json:"servers"`
	StartedAt     time.Time          `json:"started_at"`
	FinishedAt    *time.Time         `json:"finished_at,omitempty"`
}

type patchBatchResponse struct {
	Batch *patchBatch `json:"batch,omitempty"`
}

type patchBatchRequest struct {
	Servers []struct {
		NodeID    string `json:"node_id"`
		PreviewID string `json:"preview_id"`
	} `json:"servers"`
	Confirm bool `json:"confirm"`
}

// patchBatchStore persists the run so a restarted control plane can say it ended.
type patchBatchStore interface {
	GetFixitSetting(ctx context.Context, key string) (string, bool, error)
	SetFixitSetting(ctx context.Context, key, value, actor string, now time.Time) error
}

type patchBatchState struct {
	mu      sync.Mutex
	current *patchBatch
}

// patchBatches is keyed by patcher so each router has its own single run.
var patchBatches sync.Map

func patchBatchStateFor(p *nodePatcher) *patchBatchState {
	// ref: f719cb591a0a
	v, _ := patchBatches.LoadOrStore(p, &patchBatchState{})
	return v.(*patchBatchState)
}

func (b patchBatch) clone() patchBatch {
	b.Servers = slices.Clone(b.Servers)
	return b
}

func (rt *Router) savePatchBatch(ctx context.Context, b patchBatch) error {
	st, ok := rt.nodes.(patchBatchStore)
	if !ok {
		return errors.New("this control plane cannot record a multi server update")
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return fmt.Errorf("encode patch batch: %w", err)
	}
	return st.SetFixitSetting(ctx, patchBatchKey, string(raw), b.Actor, time.Now())
}

// handleGetNodePatchBatch handles GET /api/v1/nodes/patch-batch: the running or last multi server update.
func (rt *Router) handleGetNodePatchBatch(w http.ResponseWriter, r *http.Request) {
	s := patchBatchStateFor(rt.patcher())
	s.mu.Lock()
	var out *patchBatch
	if s.current != nil {
		c := s.current.clone()
		out = &c
	}
	s.mu.Unlock()
	if st, ok := rt.nodes.(patchBatchStore); ok && out == nil {
		raw, found, err := st.GetFixitSetting(r.Context(), patchBatchKey)
		if err != nil {
			rt.internalError(w, "api: get node patch batch failed", err)
			return
		}
		var saved patchBatch
		if found && json.Unmarshal([]byte(raw), &saved) == nil {
			if saved.Status == patchRunRunning {
				saved.Status, saved.Error = patchBatchInterrupted, patchBatchRestartNote
				for i := range saved.Servers {
					saved.Servers[i].Phase = ""
					switch saved.Servers[i].Status {
					case patchRunRunning:
						saved.Servers[i].Status = patchBatchInterrupted
					case patchBatchPending:
						saved.Servers[i].Status = patchBatchSkipped
					}
				}
			}
			out = &saved
		}
	}
	writeJSON(w, http.StatusOK, patchBatchResponse{Batch: out})
}

// handleStartNodePatchBatch handles POST /api/v1/nodes/patch-batch: the previewed servers, one at a time.
func (rt *Router) handleStartNodePatchBatch(w http.ResponseWriter, r *http.Request) {
	req, decoded := decodeJSON[patchBatchRequest](w, r, 1<<16)
	if !decoded {
		return
	}
	if !req.Confirm || len(req.Servers) == 0 {
		writeError(w, http.StatusBadRequest, "servers and confirm are required: preview each server first")
		return
	}
	p := rt.patcher()
	batch := patchBatch{ID: ids.MustHex(8), Actor: rt.actorForRequest(r), Status: patchRunRunning, StartedAt: time.Now()}
	fingerprints := map[string]string{}
	var main []patchBatchServer
	for _, sv := range req.Servers {
		id, name := rt.guardKey(sv.NodeID), sv.NodeID
		if _, dup := fingerprints[id]; dup {
			writeError(w, http.StatusBadRequest, "a server is listed twice")
			return
		}
		if n, err := rt.nodes.GetNode(r.Context(), sv.NodeID); err == nil {
			name = n.Name
		} else if !errors.Is(err, store.ErrNodeNotFound) {
			rt.internalError(w, "api: node patch batch: look up node failed", err, slog.String("node_id", id))
			return
		} else if !rt.isLocalGuardNode(id) {
			writeError(w, http.StatusNotFound, "node not found")
			return
		}
		p.mu.Lock()
		rec, have := p.previews[id]
		p.mu.Unlock()
		// No expiry check: each server is previewed again and its package list compared before it installs.
		if !have || rec.id != sv.PreviewID || rec.includeAll {
			writeCodedError(w, http.StatusConflict, "preview_expired", "the preview for "+name+" is unknown; preview again")
			return
		}
		fingerprints[id] = rec.fingerprint
		allowed, err := rt.patchNodeAllowed(r, id)
		if err != nil {
			rt.internalError(w, "api: node patch batch: authorize failed", err, slog.String("node_id", id))
			return
		}
		if !allowed {
			writeError(w, http.StatusForbidden, "you are not allowed to update "+name)
			return
		}
		entry := patchBatchServer{NodeID: id, Name: name, Status: patchBatchPending}
		// The main server goes last: updating it can end this run.
		if rt.isLocalGuardNode(id) {
			main = append(main, entry)
		} else {
			batch.Servers = append(batch.Servers, entry)
		}
	}
	batch.Servers = append(batch.Servers, main...)
	for _, sv := range batch.Servers {
		reason, err := rt.patchFreezeReason(r.Context(), sv.NodeID)
		if err != nil {
			rt.internalError(w, "api: node patch batch: check freeze failed", err, slog.String("node_id", sv.NodeID))
			return
		}
		if reason != "" {
			writeCodedError(w, http.StatusConflict, "deploy_frozen", sv.Name+": "+reason)
			return
		}
	}

	s := patchBatchStateFor(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != nil && s.current.Status == patchRunRunning {
		writeCodedError(w, http.StatusConflict, "patch_batch_in_progress", "a multi server update is already running")
		return
	}
	if err := rt.savePatchBatch(r.Context(), batch); err != nil {
		rt.internalError(w, "api: node patch batch: save failed", err)
		return
	}
	stored := batch.clone()
	s.current = &stored
	// The run outlives the request, so a later sign out or policy change must be seen.
	base := r.Clone(authMemoBypass(withoutProjectAccessMemo(context.WithoutCancel(r.Context()))))
	go rt.runPatchBatch(base, p, s, fingerprints)
	writeJSON(w, http.StatusAccepted, patchBatchResponse{Batch: &batch})
}

// patchNodeAllowed applies the single server route's policies, which the batch route does not carry.
func (rt *Router) patchNodeAllowed(r *http.Request, id string) (bool, error) {
	principalType, principalID, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return false, fmt.Errorf("resolve caller: %w", err)
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(r.Context(), principalType, principalID)
	if err != nil {
		return false, fmt.Errorf("list policies: %w", err)
	}
	if id == localNodeLabel && rt.localNodeID != "" {
		id = rt.localNodeID
	}
	allowed, _, err := rt.authorizeResourceInEnvironment(r.Context(), principalType, principalID, abilities, policies, AbilityRoot, resourcePrefixNode+id)
	return allowed, err
}

// handleStopNodePatchBatch handles POST /api/v1/nodes/patch-batch/stop: the running server finishes, the rest do not start.
func (rt *Router) handleStopNodePatchBatch(w http.ResponseWriter, r *http.Request) {
	s := patchBatchStateFor(rt.patcher())
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil || s.current.Status != patchRunRunning {
		writeCodedError(w, http.StatusConflict, "patch_batch_not_running", "no multi server update is running")
		return
	}
	s.current.StopRequested = true
	if err := rt.savePatchBatch(r.Context(), *s.current); err != nil {
		rt.internalError(w, "api: node patch batch: save stop failed", err)
		return
	}
	out := s.current.clone()
	writeJSON(w, http.StatusAccepted, patchBatchResponse{Batch: &out})
}

// patchFreezeReason covers instance wide freezes and those of apps placed on the server.
func (rt *Router) patchFreezeReason(ctx context.Context, nodeID string) (string, error) {
	if rt.deploySafety == nil {
		return "", nil
	}
	names := []string{""}
	keys := []string{nodeID}
	if rt.isLocalGuardNode(nodeID) {
		keys = []string{"", rt.localNodeID}
	}
	for _, k := range keys {
		if rt.apps == nil {
			break
		}
		svcs, err := rt.apps.ListDesiredServicesByNode(ctx, k)
		if err != nil {
			return "", fmt.Errorf("list services on node: %w", err)
		}
		for _, svc := range svcs {
			names = append(names, svc.Name)
		}
	}
	for _, name := range names {
		st, err := deploy.CheckFreeze(ctx, rt.deploySafety, name, time.Now())
		if err != nil {
			return "", err
		}
		if st.Frozen {
			return "a freeze window is active (" + st.Reason + ")", nil
		}
	}
	return "", nil
}

func (rt *Router) runPatchBatch(base *http.Request, p *nodePatcher, s *patchBatchState, fingerprints map[string]string) {
	ctx := base.Context()
	update := func(mutate func(b *patchBatch)) {
		s.mu.Lock()
		defer s.mu.Unlock()
		mutate(s.current)
		if err := rt.savePatchBatch(ctx, *s.current); err != nil {
			rt.logger.Warn("api: node patch batch save failed", slog.String("error", err.Error()))
		}
	}
	s.mu.Lock()
	servers := slices.Clone(s.current.Servers)
	s.mu.Unlock()
	failed, stopped := "", false
	for i, sv := range servers {
		skip := false
		update(func(b *patchBatch) {
			stopped = stopped || (failed == "" && b.StopRequested)
			skip = failed != "" || stopped
			b.Servers[i].Status = patchRunRunning
			if skip {
				b.Servers[i].Status = patchBatchSkipped
			}
		})
		if skip {
			continue
		}
		var run nodePatchRun
		phase := func(name string) {
			update(func(b *patchBatch) { b.Servers[i].Phase = name })
		}
		before, down, err := rt.patchHealthyApps(ctx, sv.NodeID)
		if err == nil {
			update(func(b *patchBatch) {
				b.Servers[i].AlreadyDown, b.Servers[i].Phase = down, patchPhaseUpdating
			})
			run, err = rt.patchBatchOne(base, p, sv.NodeID, fingerprints[sv.NodeID])
		}
		if err == nil {
			phase(patchPhaseWaitingServer)
			err = rt.waitPatchNodeOnline(ctx, p, sv.NodeID)
		}
		if err == nil {
			phase(patchPhaseWaitingApps)
			err = rt.waitPatchApps(ctx, p, sv.NodeID, before)
		}
		if err != nil {
			failed = sv.Name + ": " + err.Error()
		}
		update(func(b *patchBatch) {
			e := &b.Servers[i]
			e.Phase = ""
			e.RunID, e.Packages, e.RebootRequired, e.Status = run.ID, len(run.Packages), run.RebootRequired, patchRunSucceeded
			if err != nil {
				e.Status, e.Error = patchRunFailed, err.Error()
			}
		})
	}
	update(func(b *patchBatch) {
		finished := time.Now()
		b.FinishedAt, b.Status = &finished, patchRunSucceeded
		if stopped {
			b.Status = patchBatchStopped
		}
		if failed != "" {
			b.Status, b.Error = patchRunFailed, failed
		}
	})
}

// patchBatchOne previews and applies through the single server routes, so sign-in, revocation, deny policies and audit apply per server.
func (rt *Router) patchBatchOne(base *http.Request, p *nodePatcher, id, fingerprint string) (nodePatchRun, error) {
	ctx := base.Context()
	if !rt.isLocalGuardNode(id) {
		if err := rt.patchNodeReachable(ctx, id); err != nil {
			return nodePatchRun{}, err
		}
	}
	reason, err := rt.patchFreezeReason(ctx, id)
	if err != nil {
		return nodePatchRun{}, fmt.Errorf("could not check freeze windows: %w", err)
	}
	if reason != "" {
		return nodePatchRun{}, errors.New(reason)
	}
	var preview nodePatchPreviewResponse
	if err := callPatchHandler(base, rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodePatchPreview), id, "preview", nodePatchPreviewRequest{}, &preview); err != nil {
		return nodePatchRun{}, err
	}
	p.mu.Lock()
	rec := p.previews[id]
	p.mu.Unlock()
	if rec.id != preview.PreviewID || rec.fingerprint != fingerprint {
		return nodePatchRun{}, errors.New("the package list changed since the preview; preview again")
	}
	var run nodePatchRun
	body := nodePatchApplyRequest{PreviewID: preview.PreviewID, Confirm: true}
	if err := callPatchHandler(base, rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodePatchApply), id, "apply", body, &run); err != nil {
		return nodePatchRun{}, err
	}
	return rt.waitPatchRun(ctx, p, id, run)
}

// waitPatchRun relies on the run itself timing out; the extra window only guards a lost record.
func (rt *Router) waitPatchRun(ctx context.Context, p *nodePatcher, id string, run nodePatchRun) (nodePatchRun, error) {
	deadline := time.NewTimer(2 * p.applyTimeout(ctx, rt))
	defer deadline.Stop()
	tick := time.NewTicker(p.pollInterval(ctx, rt))
	defer tick.Stop()
	for {
		p.mu.Lock()
		for _, got := range p.runs[id] {
			if got.ID == run.ID {
				run = got
			}
		}
		// The next step needs the node lock released, not only a final status.
		busy := p.busy[id]
		p.mu.Unlock()
		if run.Status != patchRunRunning && !busy {
			break
		}
		select {
		case <-deadline.C:
			return run, errors.New("timed out waiting for the update to finish")
		case <-tick.C:
		}
	}
	switch run.Status {
	case patchRunSucceeded:
		return run, nil
	case patchRunTimedOut:
		return run, errors.New("the update timed out and may still be running on the server")
	}
	return run, errors.New("the update failed: " + run.Error)
}

func (rt *Router) patchNodeReachable(ctx context.Context, id string) error {
	n, err := rt.nodes.GetNode(ctx, id)
	if err != nil {
		return fmt.Errorf("could not read the server: %w", err)
	}
	if _, ok := rt.hostPatchNodeFor(id); !ok || n.Status != store.NodeStatusOnline {
		return errors.New("the server is not reachable")
	}
	return nil
}

func (rt *Router) waitPatchNodeOnline(ctx context.Context, p *nodePatcher, id string) error {
	if rt.isLocalGuardNode(id) {
		return nil
	}
	deadline := time.NewTimer(p.applyTimeout(ctx, rt))
	defer deadline.Stop()
	tick := time.NewTicker(p.pollInterval(ctx, rt))
	defer tick.Stop()
	for {
		err := rt.patchNodeReachable(ctx, id)
		if err == nil {
			return nil
		}
		select {
		case <-deadline.C:
			return fmt.Errorf("the server did not come back after the update: %w", err)
		case <-tick.C:
		}
	}
}

type patchBatchRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *patchBatchRecorder) Header() http.Header         { return w.header }
func (w *patchBatchRecorder) WriteHeader(status int)      { w.status = status }
func (w *patchBatchRecorder) Write(b []byte) (int, error) { return w.body.Write(b) }

func callPatchHandler(base *http.Request, h http.HandlerFunc, id, verb string, in, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode %s request: %w", verb, err)
	}
	req := base.Clone(base.Context())
	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.URL.Path = "/api/v1/nodes/" + id + "/patch/" + verb
	req.Pattern = "POST /api/v1/nodes/{id}/patch/" + verb
	req.SetPathValue("id", id)
	rec := &patchBatchRecorder{header: http.Header{}, status: http.StatusOK}
	h(rec, req)
	if rec.status >= http.StatusMultipleChoices {
		var refusal codedError
		if json.Unmarshal(rec.body.Bytes(), &refusal) == nil && refusal.Error != "" {
			return errors.New(refusal.Error)
		}
		return fmt.Errorf("%s failed with status %d", verb, rec.status)
	}
	if err := json.Unmarshal(rec.body.Bytes(), out); err != nil {
		return fmt.Errorf("decode %s response: %w", verb, err)
	}
	return nil
}
