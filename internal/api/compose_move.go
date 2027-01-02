package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

const (
	composeMovePreflight = "preflight"
	composeMoveStop      = "stop"
	composeMoveCopy      = "copy_volumes"
	composeMoveStart     = "start"
	composeMoveRevert    = "revert"
)

type composeMoveStore interface {
	SaveComposeMove(ctx context.Context, m store.ComposeMove) error
	GetComposeMove(ctx context.Context, appID string) (store.ComposeMove, error)
	ListRunningComposeMoves(ctx context.Context) ([]store.ComposeMove, error)
}

type composeMovePreviewResource struct {
	AppID    string `json:"app_id"`
	ToNodeID string `json:"to_node_id"`
	Allowed  bool   `json:"allowed"`
	// Order is the start order; services stop in reverse.
	Order    []string              `json:"order"`
	Services []movePreviewResource `json:"services"`
	// DatabaseLinks says what each service's database links need after the move.
	DatabaseLinks []stackDatabaseLink `json:"database_links,omitempty"`
}

type composeMoveResource struct {
	AppID     string `json:"app_id"`
	ToNodeID  string `json:"to_node_id"`
	Status    string `json:"status"`
	Phase     string `json:"phase,omitempty"`
	Detail    string `json:"detail,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func toComposeMoveResource(m store.ComposeMove) composeMoveResource {
	// ref: 1c5c93de7bc6
	return composeMoveResource{AppID: m.AppID, ToNodeID: m.ToNodeID, Status: m.Status, Phase: m.Phase, Detail: m.Detail, UpdatedAt: m.UpdatedAt}
}

// Root tier like the single app move: it copies volume data between servers.
func (rt *Router) registerComposeMoveRoutes(mux *http.ServeMux) {
	// Progress of the latest stack move.
	mux.HandleFunc("GET /api/v1/apps/{name}/compose/move", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleGetComposeMove))
	// Previews moving a stack to another node.
	mux.HandleFunc("GET /api/v1/apps/{name}/compose/move/preview", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handlePreviewComposeMove))
	// Moves a stack to another node in the background.
	mux.HandleFunc("POST /api/v1/apps/{name}/compose/move", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleStartComposeMove))
	// Stops a running stack move and reverts it.
	mux.HandleFunc("DELETE /api/v1/apps/{name}/compose/move", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleCancelComposeMove))
}

// handleCancelComposeMove handles DELETE /api/v1/apps/{name}/compose/move: the move stops and reverts.
func (rt *Router) handleCancelComposeMove(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.composeMoves(w)
	if !ok {
		return
	}
	appID := r.PathValue("name")
	cancel, ok := rt.composeMoveCancels.Load(appID)
	if !ok {
		writeError(w, http.StatusConflict, "no move of this stack is running")
		return
	}
	cancel.(context.CancelCauseFunc)(fmt.Errorf("cancelled by %s", rt.actorLabel(r)))
	m, err := st.GetComposeMove(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose move: load failed", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toComposeMoveResource(m))
}

func (rt *Router) composeMoves(w http.ResponseWriter) (composeMoveStore, bool) {
	if !rt.requireMultiNode(w) {
		return nil, false
	}
	st, ok := rt.apps.(composeMoveStore)
	if !ok || rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "stack moves need node runtimes, which this control plane does not have")
		return nil, false
	}
	return st, true
}

// planComposeMove previews every member not already on the target, in start order.
func (rt *Router) planComposeMove(w http.ResponseWriter, r *http.Request, appID, nodeID string) (composeMovePreviewResource, []store.DesiredService, bool) {
	out := composeMovePreviewResource{AppID: appID, ToNodeID: rt.canonicalNodeID(nodeID), Order: []string{}, Services: []movePreviewResource{}}
	if nodeID == "" {
		writeError(w, http.StatusBadRequest, "node_id is required")
		return out, nil, false
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "unknown node_id"), nodeRef(out.ToNodeID)) {
		return out, nil, false
	}
	_, members, ok := rt.latestComposeRevision(w, r, appID)
	if !ok {
		return out, nil, false
	}
	byKey := make(map[string]store.DesiredService, len(members))
	deps := make(map[string][]string, len(members))
	for _, m := range members {
		key := strings.TrimPrefix(m.Name, appID+"-")
		byKey[key], deps[key] = m, m.DependsOn
	}
	out.Order = compose.StartOrder(deps)
	ordered := make([]store.DesiredService, 0, len(members))
	out.Allowed = true
	for _, key := range out.Order {
		m := byKey[key]
		if rt.moveExec().sameNode(m.NodeID, out.ToNodeID) {
			continue
		}
		p, err := rt.previewMoveFor(w, r, store.NodeMoveKindApp, m.Name, nodeID)
		if errors.Is(err, errMoveResponded) {
			return out, nil, false
		}
		if err != nil {
			rt.internalError(w, "api: compose move: preview failed", err, slog.String("service", m.Name))
			return out, nil, false
		}
		out.Allowed = out.Allowed && p.Allowed
		out.Services = append(out.Services, p)
		ordered = append(ordered, m)
	}
	out.DatabaseLinks = stackDatabaseLinks(appID, ordered, rt.moveLinkAction(r.Context(), out.ToNodeID))
	if len(ordered) == 0 {
		out.Allowed = false
	}
	return out, ordered, true
}

// handlePreviewComposeMove handles GET /api/v1/apps/{name}/compose/move/preview?node_id=.
func (rt *Router) handlePreviewComposeMove(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.composeMoves(w); !ok {
		return
	}
	out, _, ok := rt.planComposeMove(w, r, r.PathValue("name"), r.URL.Query().Get("node_id"))
	if ok {
		writeJSON(w, http.StatusOK, out)
	}
}

// handleGetComposeMove handles GET /api/v1/apps/{name}/compose/move: the latest move's progress.
func (rt *Router) handleGetComposeMove(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.composeMoves(w)
	if !ok {
		return
	}
	m, err := st.GetComposeMove(r.Context(), r.PathValue("name"))
	if errors.Is(err, store.ErrComposeMoveNotFound) {
		writeError(w, http.StatusNotFound, "this stack has not been moved")
		return
	}
	if err != nil {
		rt.internalError(w, "api: compose move: load failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toComposeMoveResource(m))
}

// handleStartComposeMove handles POST /api/v1/apps/{name}/compose/move and runs the move in the background.
func (rt *Router) handleStartComposeMove(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.composeMoves(w)
	if !ok {
		return
	}
	var req moveRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	appID := r.PathValue("name")
	mu := composeGitLock(appID)
	if !mu.TryLock() {
		writeError(w, http.StatusConflict, "this stack is being deployed or moved, try again when it finishes")
		return
	}
	started := false
	defer func() {
		if !started {
			mu.Unlock()
		}
	}()
	plan, members, ok := rt.planComposeMove(w, r, appID, req.NodeID)
	if !ok {
		return
	}
	if !plan.Allowed {
		reason := "every service is already on that node"
		for _, s := range plan.Services {
			if s.Refusal != "" {
				reason = s.Resource + ": " + s.Refusal
				break
			}
		}
		writeError(w, http.StatusConflict, reason)
		return
	}
	move := store.ComposeMove{AppID: appID, ToNodeID: plan.ToNodeID, Status: store.ComposeMoveRunning, Phase: composeMovePreflight}
	for i, m := range members {
		move.Members = append(move.Members, store.ComposeMoveMember{Name: m.Name, FromNodeID: m.NodeID, Suspended: m.Suspended, Volumes: plan.Services[i].Volumes})
	}
	if err := st.SaveComposeMove(r.Context(), move); err != nil {
		rt.internalError(w, "api: compose move: save failed", err, slog.String("app", appID))
		return
	}
	started = true
	ctx := context.WithoutCancel(r.Context())
	moveCtx, cancel := context.WithCancelCause(ctx)
	rt.composeMoveCancels.Store(appID, cancel)
	go func() {
		defer mu.Unlock()
		defer cancel(nil)
		defer rt.composeMoveCancels.Delete(appID)
		defer safego.RecoverThen("compose move", func() { rt.revertPanickedComposeMove(ctx, st, appID) })
		rt.runComposeMove(ctx, moveCtx, st, move)
	}()
	writeJSON(w, http.StatusAccepted, toComposeMoveResource(move))
}

func (rt *Router) saveComposeMoveState(ctx context.Context, st composeMoveStore, m *store.ComposeMove, phase string) {
	m.Phase = phase
	if err := st.SaveComposeMove(ctx, *m); err != nil {
		rt.logger.Error("api: compose move: save progress failed", slog.String("app", m.AppID), slog.String("error", err.Error()))
	}
}

// panickedMoveStore records a clean revert as failed, and leaves a failed revert running so boot retries it.
type panickedMoveStore struct{ composeMoveStore }

func (s panickedMoveStore) SaveComposeMove(ctx context.Context, m store.ComposeMove) error {
	switch m.Status {
	case store.ComposeMoveReverted:
		m.Status = store.ComposeMoveFailed
	case store.ComposeMoveFailed:
		m.Status, m.Phase = store.ComposeMoveRunning, composeMoveRevert
	}
	return s.composeMoveStore.SaveComposeMove(ctx, m)
}

// revertPanickedComposeMove reads the saved row, whose phase says what the panicked move had touched.
func (rt *Router) revertPanickedComposeMove(ctx context.Context, st composeMoveStore, appID string) {
	m, err := st.GetComposeMove(ctx, appID)
	if err != nil {
		rt.logger.Error("api: compose move: load panicked move failed", slog.String("app", appID), slog.String("error", err.Error()))
		return
	}
	if m.Status == store.ComposeMoveRunning {
		rt.revertComposeMove(ctx, panickedMoveStore{st}, m, panicRunMessage)
	}
}

// runComposeMove moves the whole stack and puts it back on any failure.
// Cancelling moveCtx stops the move; the revert always runs on ctx.
func (rt *Router) runComposeMove(ctx, moveCtx context.Context, st composeMoveStore, m store.ComposeMove) {
	err := rt.moveComposeStack(moveCtx, st, &m)
	if cause := context.Cause(moveCtx); err != nil && cause != nil {
		err = cause
	}
	if err == nil {
		m.Status = store.ComposeMoveDone
		rt.saveComposeMoveState(ctx, st, &m, "")
		rt.changes.Publish(changeCompose, m.AppID)
		return
	}
	rt.logger.Error("api: compose move failed, reverting", slog.String("app", m.AppID), slog.String("phase", m.Phase), slog.String("error", err.Error()))
	rt.revertComposeMove(ctx, st, m, m.Phase+": "+err.Error())
}

func (rt *Router) moveComposeStack(ctx context.Context, st composeMoveStore, m *store.ComposeMove) error {
	exec := rt.moveExec()
	// Everything that can refuse or take long happens before the first stop.
	for _, s := range m.Members {
		step := store.NodeMove{Kind: store.NodeMoveKindApp, Resource: s.Name, FromNodeID: s.FromNodeID, ToNodeID: m.ToNodeID, Stateful: len(s.Volumes) > 0, Volumes: s.Volumes}
		if err := exec.Preflight(ctx, step); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
		if _, err := exec.PrePull(ctx, step); errors.Is(err, nodemove.ErrImageUndelivered) {
			return fmt.Errorf("%s: %w", s.Name, err)
		} else if err != nil {
			rt.logger.Warn("api: compose move: pre-pull failed", slog.String("service", s.Name), slog.String("error", err.Error()))
		}
	}
	rt.saveComposeMoveState(ctx, st, m, composeMoveStop)
	for _, s := range slices.Backward(m.Members) {
		if err := exec.Stop(ctx, store.NodeMoveKindApp, s.Name, s.FromNodeID); err != nil {
			return fmt.Errorf("stop %s: %w", s.Name, err)
		}
	}
	rt.saveComposeMoveState(ctx, st, m, composeMoveCopy)
	copied := map[string]bool{}
	for _, s := range m.Members {
		for _, v := range s.Volumes {
			if copied[v] {
				continue
			}
			if err := exec.CopyVolume(ctx, s.FromNodeID, m.ToNodeID, v); err != nil {
				return fmt.Errorf("copy volume %s: %w", v, err)
			}
			copied[v] = true
		}
	}
	rt.saveComposeMoveState(ctx, st, m, composeMoveStart)
	oneShot, err := rt.composeOneShots(ctx, m.AppID)
	if err != nil {
		return err
	}
	for _, s := range m.Members {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := exec.Place(ctx, store.NodeMoveKindApp, s.Name, m.ToNodeID); err != nil {
			return fmt.Errorf("place %s: %w", s.Name, err)
		}
		if s.Suspended {
			continue
		}
		since := time.Now()
		if err := exec.Resume(ctx, store.NodeMoveKindApp, s.Name); err != nil {
			return fmt.Errorf("start %s: %w", s.Name, err)
		}
		// A one-shot service exits by design, so it never reports running.
		if oneShot[strings.TrimPrefix(s.Name, m.AppID+"-")] {
			continue
		}
		if err := waitComposeMember(ctx, exec, s.Name, m.ToNodeID, since); err != nil {
			return fmt.Errorf("check %s: %w", s.Name, err)
		}
	}
	for _, s := range m.Members {
		rt.recordPinned(ctx, store.NodeMoveKindApp, s.Name, m.ToNodeID, placementTriggerMove)
	}
	return nil
}

// composeOneShots are the service keys others wait to see exit successfully.
func (rt *Router) composeOneShots(ctx context.Context, appID string) (map[string]bool, error) {
	members, err := rt.appGroups.ListServicesByApp(ctx, appID)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	out := map[string]bool{}
	for _, m := range members {
		for _, d := range m.DependsOnCompleted() {
			out[d] = true
		}
	}
	return out, nil
}

func waitComposeMember(ctx context.Context, exec *moveExecutor, name, nodeID string, since time.Time) error {
	cfg := nodemove.ConfigFromEnv(os.LookupEnv)
	ctx, cancel := context.WithTimeout(ctx, cfg.VerifyTimeout)
	defer cancel()
	tick := time.NewTicker(cfg.Interval)
	defer tick.Stop()
	for {
		var reason string
		ready, why, err := exec.Ready(ctx, store.NodeMoveKindApp, name, nodeID, since, nil)
		switch {
		case err != nil:
			reason = err.Error()
		case ready:
			return nil
		default:
			reason = why
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("not ready on the target: %s", reason)
		case <-tick.C:
		}
	}
}

// revertComposeMove puts every member back on its source, whose volumes were only read.
func (rt *Router) revertComposeMove(ctx context.Context, st composeMoveStore, m store.ComposeMove, cause string) {
	exec := rt.moveExec()
	phase := m.Phase
	rt.saveComposeMoveState(ctx, st, &m, composeMoveRevert)
	var errs []error
	// Before the stop phase nothing was touched.
	if phase != composeMovePreflight {
		for _, s := range slices.Backward(m.Members) {
			if err := exec.Stop(ctx, store.NodeMoveKindApp, s.Name, m.ToNodeID); err != nil {
				errs = append(errs, fmt.Errorf("stop %s on the target: %w", s.Name, err))
			}
		}
		// Both sides are stopped first, so the same data never has two writers.
		if len(errs) == 0 {
			for _, s := range m.Members {
				if err := exec.Place(ctx, store.NodeMoveKindApp, s.Name, s.FromNodeID); err != nil {
					errs = append(errs, fmt.Errorf("place %s: %w", s.Name, err))
					continue
				}
				if s.Suspended {
					continue
				}
				if err := exec.Resume(ctx, store.NodeMoveKindApp, s.Name); err != nil {
					errs = append(errs, fmt.Errorf("start %s: %w", s.Name, err))
				}
			}
		}
	}
	m.Status, m.Detail = store.ComposeMoveReverted, cause
	if err := errors.Join(errs...); err != nil {
		m.Status, m.Detail = store.ComposeMoveFailed, cause+"; revert failed: "+err.Error()
		rt.logger.Error("api: compose move: revert failed", slog.String("app", m.AppID), slog.String("error", err.Error()))
	}
	rt.saveComposeMoveState(ctx, st, &m, "")
	rt.changes.Publish(changeCompose, m.AppID)
}

// RecoverComposeMoves reverts the stack moves a restart interrupted.
func (rt *Router) RecoverComposeMoves(ctx context.Context) {
	st, ok := rt.apps.(composeMoveStore)
	if !ok || rt.execRuntime == nil {
		return
	}
	moves, err := st.ListRunningComposeMoves(ctx)
	if err != nil {
		rt.logger.Error("api: compose move: list interrupted moves failed", slog.String("error", err.Error()))
		return
	}
	for _, m := range moves {
		mu := composeGitLock(m.AppID)
		mu.Lock()
		go func() {
			defer mu.Unlock()
			rt.revertComposeMove(ctx, st, m, "interrupted by a restart")
		}()
	}
}
