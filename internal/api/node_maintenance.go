package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/nodemaint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionNodeMaintenance is the audit action of a created or removed node maintenance window.
const AuditActionNodeMaintenance = "node.maintenance_change"

// AuditActionNodeMaintenanceSkipped is the audit action of a window drain refused at run time.
const AuditActionNodeMaintenanceSkipped = "node.maintenance_skipped"

const maxMaintenanceReasonChars = 200

// SetNodeMaintenance enables the node maintenance routes and the placement filter that reads them.
// A window that ends reopens its node through the same guard as an uncordon.
func (rt *Router) SetNodeMaintenance(m *nodemaint.Manager) {
	m.Reopen = rt.ReopenNode
	rt.nodeMaint = m
}

// StartNodeDrain starts a drain with automatic targets, for a window that asked to drain. The
// creator's access is checked again here, against what is on the node now.
func (rt *Router) StartNodeDrain(ctx context.Context, win store.NodeMaintenance) error {
	// ref: 05557eebbceb
	if rt.multiNode == nil || rt.multiNode.runner == nil {
		return errors.New("api: drains need multi-node")
	}
	ownerType, reason, err := rt.nodeDrainRefusal(ctx, win.CreatedBy, win.NodeID)
	if err != nil {
		return fmt.Errorf("api: recheck maintenance window creator: %w", err)
	}
	if reason != "" {
		rt.auditNodeDrainSkipped(ctx, win, ownerType, reason)
		return fmt.Errorf("%w: %s", nodemaint.ErrDrainDenied, reason)
	}
	_, err = rt.multiNode.runner.StartDrain(ctx, win.NodeID, "")
	if errors.Is(err, store.ErrNodeMoveInProgress) {
		return nil
	}
	return err
}

// nodeDrainRefusal says why ownerID may not drain nodeID now, empty when it may. A lookup
// failure is an error, so nothing moves until the check can be made.
func (rt *Router) nodeDrainRefusal(ctx context.Context, ownerID, nodeID string) (ownerType, reason string, err error) {
	ownerType, abilities, reason, err := rt.nodeDrainOwner(ctx, ownerID)
	if err != nil || reason != "" {
		return ownerType, reason, err
	}
	if !hasAbility(abilities, AbilityRoot) {
		return ownerType, "the window's creator no longer has root access", nil
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(ctx, ownerType, ownerID)
	if err != nil {
		return ownerType, "", fmt.Errorf("list creator policies: %w", err)
	}
	resources, err := (&moveExecutor{rt: rt}).Remaining(ctx, nodeID)
	if err != nil {
		return ownerType, "", fmt.Errorf("list resources on node: %w", err)
	}
	for _, res := range resources {
		kind := "app"
		if res.Kind == store.NodeMoveKindDatabase {
			kind = "database"
		}
		allowed, hidden, err := rt.authorizeResourceInEnvironment(ctx, ownerType, ownerID, abilities, policies, AbilityWrite, kind+":"+res.Name)
		if err != nil {
			return ownerType, "", err
		}
		if !allowed || hidden {
			return ownerType, fmt.Sprintf("the window's creator has no write access to %s %s", kind, res.Name), nil
		}
	}
	return ownerType, "", nil
}

// nodeDrainOwner resolves the stored creator id, a user or an API token, to its live abilities.
func (rt *Router) nodeDrainOwner(ctx context.Context, id string) (ownerType string, abilities []string, reason string, err error) {
	const gone = "the window's creator no longer exists or is disabled"
	if rt.auth != nil {
		if rt.roles != nil {
			if _, err := rt.roles.RevertExpiredRoleGrants(ctx, id, time.Now()); err != nil {
				return store.PrincipalTypeUser, nil, "", fmt.Errorf("revert expired roles: %w", err)
			}
		}
		u, err := rt.auth.GetUserByID(ctx, id)
		switch {
		case err == nil && u != nil:
			if rt.accountDisabled(ctx, id) {
				return store.PrincipalTypeUser, nil, gone, nil
			}
			return store.PrincipalTypeUser, u.Abilities, "", nil
		case err != nil && !errors.Is(err, store.ErrUserNotFound):
			return store.PrincipalTypeUser, nil, "", fmt.Errorf("load creator: %w", err)
		}
	}
	abilities, owner, ok := rt.tokenStillActive(ctx, id)
	if !ok || rt.tokenStackScoped(ctx, id) || rt.tokenSiteScoped(ctx, id) {
		return store.PrincipalTypeToken, nil, "the window's creator token is revoked, expired, narrowed or gone", nil
	}
	if owner != "" {
		if _, active := rt.userStillActive(ctx, owner); !active {
			return store.PrincipalTypeToken, nil, gone, nil
		}
		// Same clamp as a live request: an expired grant must not survive on the token.
		abilities = rt.clampToOwnerAbilities(ctx, owner, abilities)
	}
	return store.PrincipalTypeToken, abilities, "", nil
}

// auditNodeDrainSkipped records why a window's drain did not run.
func (rt *Router) auditNodeDrainSkipped(ctx context.Context, win store.NodeMaintenance, ownerType, reason string) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: maintenance skip audit id failed", slog.String("error", err.Error()))
		return
	}
	kind := "session"
	if ownerType == store.PrincipalTypeToken {
		kind = "token"
	}
	entry := store.AuditEntry{
		ID: id, ActorType: kind, ActorID: win.CreatedBy, ActorName: rt.auditActorName(ctx, kind, win.CreatedBy, win.CreatedBy),
		Ability: AbilityRoot, Method: AuditActionNodeMaintenanceSkipped,
		Path:       "/api/v1/nodes/" + win.NodeID + "/maintenance/" + win.ID + "#" + reason,
		StatusCode: http.StatusForbidden, CreatedAt: store.FormatAuditTime(time.Now()),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: maintenance skip audit save failed", slog.String("error", err.Error()), slog.String("window_id", win.ID))
	}
}

// nodeMaintenanceUntil maps node id to the end of the window open now. A read failure only costs
// the clearer filter reason: the window's own cordon still keeps the node out.
func (rt *Router) nodeMaintenanceUntil(ctx context.Context) map[string]time.Time {
	if rt.nodeMaint == nil {
		return nil
	}
	ws, err := rt.nodeMaint.Store.ListNodeMaintenance(ctx, "")
	if err != nil {
		rt.logger.Warn("api: list node maintenance for placement failed", slog.String("error", err.Error()))
		return nil
	}
	return nodemaint.ActiveUntil(ws, time.Now().UTC())
}

type nodeMaintenanceResource struct {
	ID        string    `json:"id"`
	NodeID    string    `json:"node_id"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	Reason    string    `json:"reason,omitempty"`
	Weekly    bool      `json:"weekly"`
	Drain     bool      `json:"drain"`
	State     string    `json:"state"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type nodeMaintenanceList struct {
	Windows []nodeMaintenanceResource `json:"windows"`
}

type createNodeMaintenanceRequest struct {
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Reason   string    `json:"reason"`
	Weekly   bool      `json:"weekly"`
	Drain    bool      `json:"drain"`
}

func toNodeMaintenanceResource(w store.NodeMaintenance) nodeMaintenanceResource {
	return nodeMaintenanceResource{ID: w.ID, NodeID: w.NodeID, StartsAt: w.StartsAt, EndsAt: w.EndsAt, Reason: w.Reason,
		Weekly: w.Weekly, Drain: w.Drain, State: w.State, CreatedBy: w.CreatedBy, CreatedAt: w.CreatedAt}
}

func (rt *Router) nodeMaintenance(w http.ResponseWriter) (*nodemaint.Manager, bool) {
	if rt.nodeMaint == nil {
		writeError(w, http.StatusNotImplemented, "node maintenance windows are not configured on this control plane")
	}
	return rt.nodeMaint, rt.nodeMaint != nil
}

func (rt *Router) writeNodeMaintenanceList(w http.ResponseWriter, r *http.Request, nodeID string) {
	m, ok := rt.nodeMaintenance(w)
	if !ok {
		return
	}
	ws, err := m.Store.ListNodeMaintenance(r.Context(), nodeID)
	if err != nil {
		rt.internalError(w, "api: list node maintenance failed", err, slog.String("node_id", nodeID))
		return
	}
	out := nodeMaintenanceList{Windows: make([]nodeMaintenanceResource, 0, len(ws))}
	for _, win := range ws {
		out.Windows = append(out.Windows, toNodeMaintenanceResource(win))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleListNodeMaintenance lists the open and upcoming maintenance windows of one node.
func (rt *Router) handleListNodeMaintenance(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: list node maintenance: look up node failed", err, slog.String("node_id", id))
		return
	}
	rt.writeNodeMaintenanceList(w, r, id)
}

// handleListAllMaintenance lists every open or upcoming node maintenance window.
func (rt *Router) handleListAllMaintenance(w http.ResponseWriter, r *http.Request) {
	rt.writeNodeMaintenanceList(w, r, "")
}

func (rt *Router) validateMaintenanceRequest(ctx context.Context, req createNodeMaintenanceRequest, now time.Time) string {
	maxLen := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyNodesMaintenanceMaxDays)) * 24 * time.Hour
	length := req.EndsAt.Sub(req.StartsAt)
	switch {
	case req.StartsAt.IsZero() || req.EndsAt.IsZero():
		return "starts_at and ends_at are required"
	case length <= 0:
		return "ends_at must be after starts_at"
	case !req.EndsAt.After(now):
		return "the window must end in the future"
	case length > maxLen:
		return fmt.Sprintf("a window may last at most %s", maxLen)
	case req.Weekly && length >= nodemaint.Week:
		return "a weekly window must be shorter than a week"
	case len(req.Reason) > maxMaintenanceReasonChars:
		return fmt.Sprintf("reason may be at most %d characters", maxMaintenanceReasonChars)
	}
	return ""
}

// handleCreateNodeMaintenance schedules a maintenance window on a node.
func (rt *Router) handleCreateNodeMaintenance(w http.ResponseWriter, r *http.Request) {
	m, ok := rt.nodeMaintenance(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	n, err := rt.nodes.GetNode(r.Context(), id)
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: create node maintenance: look up node failed", err, slog.String("node_id", id))
		return
	}
	if n.Role == store.NodeRoleClusterAgent {
		writeCodedError(w, http.StatusConflict, errCodeNodeClusterAgent, "node only serves a kubernetes cluster and takes no workloads")
		return
	}
	req, ok := decodeJSON[createNodeMaintenanceRequest](w, r, 4<<10)
	if !ok {
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if msg := rt.validateMaintenanceRequest(r.Context(), req, time.Now().UTC()); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// The window drains later without a caller, so the caller is checked here.
	if req.Drain && rt.refuseDrainDenied(w, r, id) {
		return
	}
	win, err := m.Store.InsertNodeMaintenance(r.Context(), store.NodeMaintenance{NodeID: id, StartsAt: req.StartsAt.UTC(),
		EndsAt: req.EndsAt.UTC(), Reason: req.Reason, Weekly: req.Weekly, Drain: req.Drain, CreatedBy: rt.accessActor(r).id})
	if err != nil {
		rt.internalError(w, "api: create node maintenance failed", err, slog.String("node_id", id))
		return
	}
	rt.auditOperatorEvent(r, AbilityRoot, AuditActionNodeMaintenance, map[string]any{"node_id": id, "window_id": win.ID, "weekly": win.Weekly, "drain": win.Drain})
	rt.nodeMaintTick(r.Context(), m)
	writeJSON(w, http.StatusCreated, toNodeMaintenanceResource(win))
}

// handleDeleteNodeMaintenance removes a node maintenance window and lifts what it set.
func (rt *Router) handleDeleteNodeMaintenance(w http.ResponseWriter, r *http.Request) {
	m, ok := rt.nodeMaintenance(w)
	if !ok {
		return
	}
	id, winID := r.PathValue("id"), r.PathValue("window")
	win, err := m.Store.GetNodeMaintenance(r.Context(), winID)
	if err == nil && win.NodeID != id {
		err = store.ErrNodeMaintenanceNotFound
	}
	if err == nil {
		err = m.Cancel(r.Context(), winID)
	}
	if errors.Is(err, store.ErrNodeMaintenanceNotFound) {
		writeError(w, http.StatusNotFound, "maintenance window not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: delete node maintenance failed", err, slog.String("node_id", id), slog.String("window_id", winID))
		return
	}
	rt.auditOperatorEvent(r, AbilityRoot, AuditActionNodeMaintenance, map[string]any{"node_id": id, "window_id": winID, "removed": true})
	rt.changes.Publish(changeNodes, id)
	w.WriteHeader(http.StatusNoContent)
}

// nodeMaintTick applies a window that already started, so the operator does not wait for the next tick.
func (rt *Router) nodeMaintTick(ctx context.Context, m *nodemaint.Manager) {
	if err := m.Tick(ctx); err != nil {
		rt.logger.Warn("api: node maintenance tick failed", slog.String("error", err.Error()))
		return
	}
	rt.changes.Publish(changeNodes, "")
}
