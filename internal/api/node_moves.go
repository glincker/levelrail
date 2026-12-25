package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

type nodeMoveStepResource struct {
	Phase   string `json:"phase"`
	Outcome string `json:"outcome"`
	Message string `json:"message,omitempty"`
	At      string `json:"at"`
}

type nodeMoveResource struct {
	ID         string                 `json:"id"`
	Kind       string                 `json:"kind"`
	Resource   string                 `json:"resource"`
	FromNodeID string                 `json:"from_node_id"`
	ToNodeID   string                 `json:"to_node_id"`
	Stateful   bool                   `json:"stateful"`
	Volumes    []string               `json:"volumes"`
	Method     string                 `json:"method,omitempty"`
	Phase      string                 `json:"phase"`
	Status     string                 `json:"status"`
	Error      string                 `json:"error,omitempty"`
	DrainID    string                 `json:"drain_id,omitempty"`
	Steps      []nodeMoveStepResource `json:"steps"`
	StartedAt  string                 `json:"started_at"`
	UpdatedAt  string                 `json:"updated_at"`
	FinishedAt string                 `json:"finished_at,omitempty"`
	// CancelRequested stays true once someone asked to cancel the move.
	CancelRequested bool `json:"cancel_requested,omitempty"`
	// SafetyCopy is a volume still on the target node with the data that was there before the move.
	SafetyCopy string `json:"safety_copy,omitempty"`
	// Progress is present only while volume data is being copied.
	Progress *nodeMoveProgress `json:"progress,omitempty"`
}

type nodeMoveProgress struct {
	BytesCopied int64 `json:"bytes_copied"`
	TotalBytes  int64 `json:"total_bytes,omitempty"`
	SecondsLeft int64 `json:"seconds_left,omitempty"`
}

func (rt *Router) moveResource(m store.NodeMove) nodeMoveResource {
	out := toNodeMoveResource(m)
	if rt.multiNode != nil && rt.multiNode.runner != nil {
		if p, ok := rt.multiNode.runner.Progress(m.ID); ok {
			v := nodeMoveProgress(p)
			out.Progress = &v
		}
	}
	return out
}

func toNodeMoveResource(m store.NodeMove) nodeMoveResource {
	steps := make([]nodeMoveStepResource, 0, len(m.Steps))
	for _, s := range m.Steps {
		steps = append(steps, nodeMoveStepResource(s))
	}
	vols := m.Volumes
	if vols == nil {
		vols = []string{}
	}
	return nodeMoveResource{
		ID: m.ID, Kind: m.Kind, Resource: m.Resource, FromNodeID: m.FromNodeID, ToNodeID: m.ToNodeID,
		Stateful: m.Stateful, Volumes: vols, Method: nodemove.MethodOf(m), Phase: m.Phase, Status: m.Status, Error: m.Error, DrainID: m.DrainID,
		Steps: steps, StartedAt: m.StartedAt, UpdatedAt: m.UpdatedAt, FinishedAt: m.FinishedAt, SafetyCopy: nodemove.SafetyCopy(m), CancelRequested: nodemove.CancelRequested(m),
	}
}

// moveRequest is the body of POST /apps/{name}/move and /databases/{name}/move.
// An empty node_id lets the spread scheduler pick.
type moveRequest struct {
	NodeID string `json:"node_id"`
}

// handleStartMove starts a verified move: stage on the target, wait for
// readiness, then stop the source (or for stateful resources: stop, copy
// volumes, start on the target), rolling back when the target never
// becomes ready.
func (rt *Router) handleStartMove(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !rt.requireMultiNode(w) {
			return
		}
		if rt.execRuntime == nil {
			writeError(w, http.StatusNotImplemented, "node moves need node runtimes, which this control plane does not have")
			return
		}
		name := r.PathValue("name")
		var req moveRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		plan, err := rt.planMove(w, r, kind, name, req.NodeID, false)
		if err != nil {
			rt.writeMovePlanError(w, kind, name, "api: start move failed", err)
			return
		}
		m, err := rt.startPlannedMove(r.Context(), kind, name, plan)
		switch {
		case errors.Is(err, store.ErrNodeMoveInProgress):
			writeError(w, http.StatusConflict, kind+" is already being moved")
			return
		case nodemove.IsPermanent(err):
			writeError(w, http.StatusBadRequest, err.Error())
			return
		case err != nil:
			rt.internalError(w, "api: start move failed", err, slog.String("name", name))
			return
		}
		out := rt.moveResource(m)
		out.Method = plan.method
		writeJSON(w, http.StatusAccepted, out)
	}
}

// startPlannedMove stores a move planMove accepted and records a node the caller named.
func (rt *Router) startPlannedMove(ctx context.Context, kind, name string, plan movePlan) (store.NodeMove, error) {
	m, err := rt.multiNode.runner.Start(ctx, nodemove.Request{Kind: kind, Resource: name, FromNodeID: plan.from, ToNodeID: plan.to, Volumes: plan.volumes})
	if err != nil {
		return m, err
	}
	if plan.pinned != "" {
		rt.recordPinned(ctx, kind, name, plan.pinned, placementTriggerMove)
	}
	rt.logger.Info("api: node move started", slog.String("move_id", m.ID), slog.String("kind", kind), slog.String("name", name),
		slog.String("from_node_id", plan.from), slog.String("to_node_id", plan.to))
	return m, nil
}

// movePlan is what a move resolves to before it starts; pinned is the node the caller named.
type movePlan struct {
	from, to, pinned, method string
	volumes                  []string
}

// moveRefusal is a move the control plane will not start, with the status the move route answers.
type moveRefusal struct {
	status int
	msg    string
}

func (e *moveRefusal) Error() string { return e.msg }

// errMoveResponded means planMove already wrote the response.
var errMoveResponded = errors.New("api: move response already written")

func (rt *Router) writeMovePlanError(w http.ResponseWriter, kind, name, logMsg string, err error) {
	var refusal *moveRefusal
	switch {
	case errors.Is(err, errMoveResponded):
	case errors.As(err, &refusal):
		writeError(w, refusal.status, refusal.msg)
	case isResourceNotFound(err):
		writeError(w, http.StatusNotFound, kind+" not found")
	default:
		rt.internalError(w, logMsg, err, slog.String("name", name))
	}
}

// planMove runs every check a move makes before it is stored. The move and its preview share it;
// dry records no placement decision. The partial plan is returned with a refusal.
func (rt *Router) planMove(w http.ResponseWriter, r *http.Request, kind, name, nodeID string, dry bool) (movePlan, error) {
	var plan movePlan
	from, err := rt.currentNode(r.Context(), kind, name)
	if err != nil {
		return plan, err
	}
	if kind == store.NodeMoveKindApp {
		if err := rt.appLockError(r.Context(), name); err != nil {
			return plan, &moveRefusal{http.StatusLocked, err.Error()}
		}
	}
	plan.from = from
	if plan.volumes, err = rt.moveVolumes(r, kind, name); err != nil {
		return plan, fmt.Errorf("list volumes: %w", err)
	}
	// Without mesh "local" becomes "", which must still mean this server and not "pick one".
	explicit := nodeID != ""
	nodeID = rt.canonicalNodeID(nodeID)
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "unknown node_id"), nodeRef(nodeID)) {
		return plan, errMoveResponded
	}
	plan.pinned, plan.to = nodeID, nodeID
	switch {
	case explicit:
		err = rt.checkPlacement(r.Context(), kind, name, nodeID)
	case dry:
		var d placement.Decision
		d, err = rt.spreadDecision(r.Context(), kind, name, from)
		plan.to = d.NodeID
	default:
		plan.to, err = rt.spreadTarget(r.Context(), kind, name, from, placementTriggerMove)
	}
	if errors.Is(err, placement.ErrNoEligibleNode) {
		return plan, &moveRefusal{http.StatusBadRequest, err.Error()}
	} else if err != nil {
		return plan, fmt.Errorf("choose target: %w", err)
	}
	if rt.moveExec().sameNode(from, plan.to) {
		return plan, &moveRefusal{http.StatusBadRequest, kind + " is already on that node"}
	}
	if kind == store.NodeMoveKindDatabase || len(plan.volumes) > 0 {
		plan.method, err = rt.moveExec().dataMethod(r.Context(), kind, name, from, plan.to)
		if nodemove.IsPermanent(err) {
			return plan, &moveRefusal{http.StatusBadRequest, err.Error()}
		} else if err != nil {
			return plan, fmt.Errorf("choose data method: %w", err)
		}
	}
	return plan, nil
}

func (rt *Router) moveExec() *moveExecutor { return &moveExecutor{rt: rt} }

func (rt *Router) moveVolumes(r *http.Request, kind, name string) ([]string, error) {
	if kind == store.NodeMoveKindDatabase {
		d, err := rt.databases.GetDesiredDatabase(r.Context(), name)
		if err != nil {
			return nil, err
		}
		return databaseVolumes(*d), nil
	}
	s, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		return nil, err
	}
	_, why, err := rt.withReleasedMounts(r.Context(), *s)
	if err != nil {
		return nil, err
	}
	if why != "" {
		return nil, &moveRefusal{http.StatusConflict, why}
	}
	return rt.volumesToMove(r.Context(), *s)
}

// handleListNodeMoves handles GET /api/v1/node-moves with optional kind,
// resource, drain_id, status and limit filters.
func (rt *Router) handleListNodeMoves(w http.ResponseWriter, r *http.Request) {
	if !rt.requireMultiNode(w) {
		return
	}
	q := r.URL.Query()
	limit := 100
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and 500")
			return
		}
		limit = n
	}
	moves, err := rt.multiNode.store.ListNodeMoves(r.Context(), store.NodeMoveFilter{
		Kind: q.Get("kind"), Resource: q.Get("resource"), DrainID: q.Get("drain_id"), Status: q.Get("status"), Limit: limit,
	})
	if err != nil {
		rt.internalError(w, "api: list node moves failed", err)
		return
	}
	out := make([]nodeMoveResource, 0, len(moves))
	for _, m := range moves {
		out = append(out, rt.moveResource(m))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetNodeMove handles GET /api/v1/node-moves/{id}.
func (rt *Router) handleGetNodeMove(w http.ResponseWriter, r *http.Request) {
	if !rt.requireMultiNode(w) {
		return
	}
	m, err := rt.multiNode.store.GetNodeMove(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNodeMoveNotFound) {
		writeError(w, http.StatusNotFound, "move not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: get node move failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.moveResource(m))
}

// handleCancelNodeMove handles POST /api/v1/node-moves/{id}/cancel. The runner
// acts on the request, so the answer is 202 and the move ends as rolled_back.
func (rt *Router) handleCancelNodeMove(w http.ResponseWriter, r *http.Request) {
	if !rt.requireMultiNode(w) {
		return
	}
	id := r.PathValue("id")
	m, err := rt.multiNode.store.GetNodeMove(r.Context(), id)
	if err == nil {
		ref := appRef(m.Resource)
		if m.Kind == store.NodeMoveKindDatabase {
			ref = databaseRef(m.Resource)
		}
		if !rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusNotFound, "move not found"), ref) {
			return
		}
		m, err = rt.multiNode.runner.Cancel(r.Context(), id)
	}
	var refused *nodemove.CancelRefusedError
	switch {
	case errors.Is(err, store.ErrNodeMoveNotFound):
		writeError(w, http.StatusNotFound, "move not found")
	case errors.As(err, &refused):
		writeError(w, http.StatusConflict, refused.Reason)
	case err != nil:
		rt.internalError(w, "api: cancel node move failed", err, slog.String("move_id", id))
	default:
		rt.logger.Info("api: node move cancel requested", slog.String("move_id", id), slog.String("kind", m.Kind), slog.String("name", m.Resource))
		writeJSON(w, http.StatusAccepted, rt.moveResource(m))
	}
}
