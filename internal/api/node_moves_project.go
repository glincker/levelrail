package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/store"
)

const (
	projectMoveReady   = "ready"
	projectMoveThere   = "there"
	projectMoveRefused = "refused"
)

type projectMoveItem struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Status string `json:"status"`
	// Preview is absent for an item already on the target.
	Preview *movePreviewResource `json:"preview,omitempty"`
}

type projectMovePlan struct {
	ProjectID string `json:"project_id"`
	NodeID    string `json:"node_id"`
	Allowed   bool   `json:"allowed"`
	// Items are in move order: databases first, then apps, each by name.
	Items []projectMoveItem `json:"items"`
}

type projectMoveResult struct {
	ProjectID string `json:"project_id"`
	NodeID    string `json:"node_id"`
	// Move is the one this call started; absent when everything is already there.
	Move *nodeMoveResource `json:"move,omitempty"`
	// Remaining counts the items still to move after this one.
	Remaining int  `json:"remaining"`
	Done      bool `json:"done"`
}

// projectMoveMembers lists a project's items in move order and applies each one's own
// move route checks. It writes the response and returns false when the request ends here.
func (rt *Router) projectMoveMembers(w http.ResponseWriter, r *http.Request, nodeID string) ([]projectMoveItem, bool) {
	// ref: e09529627746
	if !rt.requireMultiNode(w) {
		return nil, false
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "node moves need node runtimes, which this control plane does not have")
		return nil, false
	}
	if nodeID == "" {
		writeError(w, http.StatusBadRequest, "node_id is required to move a project")
		return nil, false
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "unknown node_id"), nodeRef(rt.canonicalNodeID(nodeID))) {
		return nil, false
	}
	items, denied, err := rt.authorizedProjectItems(r)
	switch {
	case errors.Is(err, store.ErrProjectNotFound):
		writeError(w, http.StatusNotFound, "project not found")
	case err != nil:
		rt.internalError(w, "api: project move: list", err, slog.String("id", r.PathValue("id")))
	case len(denied) > 0:
		writeJSON(w, http.StatusForbidden, projectLifecycleRefusal{
			apiError: apiError{Error: "you are not allowed to move every app and database in this project"}, Denied: denied,
		})
	default:
		return items, rt.requireBranchesReady(w, r, items)
	}
	return nil, false
}

// requireBranchesReady is withBranchReadyGate for project routes, whose path names no database.
func (rt *Router) requireBranchesReady(w http.ResponseWriter, r *http.Request, items []projectMoveItem) bool {
	bs, ok := rt.databases.(branchAPIStore)
	if !ok {
		return true
	}
	for _, it := range items {
		if it.Kind != store.NodeMoveKindDatabase {
			continue
		}
		b, err := bs.GetDatabaseBranch(r.Context(), it.Name)
		if errors.Is(err, store.ErrDatabaseBranchNotFound) {
			continue
		}
		if err != nil {
			rt.internalError(w, "api: project move: branch ready check failed", err, slog.String("name", it.Name))
			return false
		}
		if !dbbranch.Reachable(b.State) {
			writeCodedError(w, http.StatusConflict, "branch_not_ready", "branch "+it.Name+" is "+b.State+" and not available yet")
			return false
		}
	}
	return true
}

func (rt *Router) authorizedProjectItems(r *http.Request) ([]projectMoveItem, []projectLifecycleDenial, error) {
	ctx, id := r.Context(), r.PathValue("id")
	if _, err := rt.projects.GetProject(ctx, id); err != nil {
		return nil, nil, err
	}
	databases, err := rt.databases.ListDesiredDatabasesByProject(ctx, id)
	if err != nil {
		return nil, nil, fmt.Errorf("list databases: %w", err)
	}
	apps, err := rt.apps.ListDesiredServicesByProject(ctx, id)
	if err != nil {
		return nil, nil, fmt.Errorf("list apps: %w", err)
	}
	items := make([]projectMoveItem, 0, len(databases)+len(apps))
	for _, d := range databases {
		items = append(items, projectMoveItem{Kind: store.NodeMoveKindDatabase, Name: d.Name})
	}
	for _, a := range apps {
		items = append(items, projectMoveItem{Kind: store.NodeMoveKindApp, Name: a.Name})
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve caller: %w", err)
	}
	var denied []projectLifecycleDenial
	for _, item := range items {
		it := sleepBulkItem{Kind: item.Kind, Name: item.Name, Reasons: []sleepBulkReason{}}
		ok, err := rt.authorizeItemRoute(ctx, actor, AbilityRoot, "POST /api/v1/"+item.Kind+"s/{name}/move", &it)
		if err != nil {
			return nil, nil, fmt.Errorf("%s %q: %w", item.Kind, item.Name, err)
		}
		if ok {
			continue
		}
		d := projectLifecycleDenial{Kind: item.Kind, Name: item.Name, Status: it.Status, Reasons: it.Reasons}
		if it.Status == bulkNotFound {
			d.Name = ""
		}
		denied = append(denied, d)
	}
	return items, denied, nil
}

// previewProjectItem fills one item's status with the single move's dry run.
func (rt *Router) previewProjectItem(w http.ResponseWriter, r *http.Request, item *projectMoveItem, nodeID string) error {
	from, err := rt.currentNode(r.Context(), item.Kind, item.Name)
	if err != nil {
		return err
	}
	if rt.moveExec().sameNode(from, rt.canonicalNodeID(nodeID)) {
		item.Status = projectMoveThere
		return nil
	}
	p, err := rt.previewMoveFor(w, r, item.Kind, item.Name, nodeID)
	if err != nil {
		return err
	}
	item.Preview, item.Status = &p, projectMoveReady
	if !p.Allowed {
		item.Status = projectMoveRefused
	}
	return nil
}

// handlePreviewProjectMove handles GET /api/v1/projects/{id}/move/preview: every item's
// dry run in move order, changing nothing.
func (rt *Router) handlePreviewProjectMove(w http.ResponseWriter, r *http.Request) {
	nodeID := r.URL.Query().Get("node_id")
	items, ok := rt.projectMoveMembers(w, r, nodeID)
	if !ok {
		return
	}
	out := projectMovePlan{ProjectID: r.PathValue("id"), NodeID: nodeID, Allowed: true, Items: items}
	for i := range items {
		if err := rt.previewProjectItem(w, r, &items[i], nodeID); err != nil {
			rt.writeMovePlanError(w, items[i].Kind, items[i].Name, "api: preview project move failed", err)
			return
		}
		out.Allowed = out.Allowed && items[i].Status != projectMoveRefused
	}
	writeJSON(w, http.StatusOK, out)
}

// handleStartProjectMove handles POST /api/v1/projects/{id}/move. It checks every item,
// then starts only the next one, so a database has finished before what follows it
// starts. The caller repeats the call once that move succeeded.
func (rt *Router) handleStartProjectMove(w http.ResponseWriter, r *http.Request) {
	var req moveRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	items, ok := rt.projectMoveMembers(w, r, req.NodeID)
	if !ok {
		return
	}
	// An item already placed on the target may still be verifying, so every item is checked.
	for _, it := range items {
		running, err := rt.multiNode.store.ListNodeMoves(r.Context(), store.NodeMoveFilter{Kind: it.Kind, Resource: it.Name, Status: store.NodeMoveStatusRunning, Limit: 1})
		if err != nil {
			rt.internalError(w, "api: project move: list running moves", err)
			return
		}
		if len(running) > 0 {
			writeError(w, http.StatusConflict, it.Kind+" "+it.Name+" is already being moved")
			return
		}
	}
	var pending []projectMoveItem
	for i := range items {
		it := &items[i]
		if err := rt.previewProjectItem(w, r, it, req.NodeID); err != nil {
			rt.writeMovePlanError(w, it.Kind, it.Name, "api: project move: check failed", err)
			return
		}
		switch it.Status {
		case projectMoveRefused:
			writeError(w, http.StatusConflict, fmt.Sprintf("nothing was moved: %s %s: %s", it.Kind, it.Name, it.Preview.Refusal))
			return
		case projectMoveReady:
			pending = append(pending, *it)
		}
	}
	out := projectMoveResult{ProjectID: r.PathValue("id"), NodeID: req.NodeID, Done: len(pending) == 0}
	if out.Done {
		writeJSON(w, http.StatusOK, out)
		return
	}
	next := pending[0]
	plan, err := rt.planMove(w, r, next.Kind, next.Name, req.NodeID, false)
	if err != nil {
		rt.writeMovePlanError(w, next.Kind, next.Name, "api: project move: plan failed", err)
		return
	}
	m, err := rt.startPlannedMove(r.Context(), next.Kind, next.Name, plan)
	switch {
	case errors.Is(err, store.ErrNodeMoveInProgress):
		writeError(w, http.StatusConflict, next.Kind+" "+next.Name+" is already being moved")
		return
	case nodemove.IsPermanent(err):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		rt.internalError(w, "api: project move: start failed", err, slog.String("name", next.Name))
		return
	}
	setAuditDetail(w, map[string]string{"kind": next.Kind, "name": next.Name, "node_id": req.NodeID, "move_id": m.ID})
	res := rt.moveResource(m)
	res.Method = plan.method
	out.Move, out.Remaining = &res, len(pending)-1
	writeJSON(w, http.StatusAccepted, out)
}
