package api

import (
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
	// SafetyCopy is a volume still on the target node with the data that was there before the move.
	SafetyCopy string `json:"safety_copy,omitempty"`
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
		Steps: steps, StartedAt: m.StartedAt, UpdatedAt: m.UpdatedAt, FinishedAt: m.FinishedAt, SafetyCopy: nodemove.SafetyCopy(m),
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
		req.NodeID = plan.pinned
		from, target, volumes, method := plan.from, plan.to, plan.volumes, plan.method
		m, err := rt.multiNode.runner.Start(r.Context(), nodemove.Request{Kind: kind, Resource: name, FromNodeID: from, ToNodeID: target, Volumes: volumes})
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
		if req.NodeID != "" {
			rt.recordPinned(r.Context(), kind, name, req.NodeID, placementTriggerMove)
		}
		rt.logger.Info("api: node move started", slog.String("move_id", m.ID), slog.String("kind", kind), slog.String("name", name),
			slog.String("from_node_id", from), slog.String("to_node_id", target))
		out := toNodeMoveResource(m)
		out.Method = method
		writeJSON(w, http.StatusAccepted, out)
	}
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
	return serviceVolumes(*s), nil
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
		out = append(out, toNodeMoveResource(m))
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
	writeJSON(w, http.StatusOK, toNodeMoveResource(m))
}
