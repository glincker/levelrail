package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

const databaseHasCopiesMessage = "database has read copies; remove them first"

// The store implements this; a fake that does not simply has no copy support.
type databaseCopyStore interface {
	ListDatabaseCopies(ctx context.Context, name string) ([]store.DatabaseCopy, error)
	EnsureDatabaseCopyMeshPort(ctx context.Context, name string, minPort, maxPort int) error
	AddDatabaseCopy(ctx context.Context, name, primaryZone, nodeID, zone string) error
	DeleteDatabaseCopy(ctx context.Context, name, nodeID string) error
	RequestDatabaseCopyRemoval(ctx context.Context, name, nodeID string, force bool) error
}

type databaseCopyResource struct {
	NodeID     string `json:"node_id"`
	Zone       string `json:"zone"`
	Role       string `json:"role"`
	State      string `json:"state"`
	LagBytes   *int64 `json:"lag_bytes,omitempty"`
	LagSeconds *int64 `json:"lag_seconds,omitempty"`
	Message    string `json:"message,omitempty"`
}

type databaseCopyListResponse struct {
	Database string                 `json:"database"`
	Copies   []databaseCopyResource `json:"copies"`
}

type addDatabaseCopyRequest struct {
	// Zone and NodeID narrow the choice; both empty lets placement pick.
	Zone   string `json:"zone,omitempty"`
	NodeID string `json:"node_id,omitempty"`
}

type addDatabaseCopyResponse struct {
	Copy     databaseCopyResource `json:"copy"`
	Why      string               `json:"why,omitempty"`
	Warnings []string             `json:"warnings,omitempty"`
}

func toDatabaseCopyResource(c store.DatabaseCopy) databaseCopyResource {
	// ref: cb82bb377710
	return databaseCopyResource{
		NodeID: c.NodeID, Zone: c.Zone, Role: c.Role, State: c.State,
		LagBytes: c.LagBytes, LagSeconds: c.LagSeconds, Message: c.Message,
	}
}

// onNode names the control plane's own node, which the store records as "".
func (rt *Router) onNode(c store.DatabaseCopy) store.DatabaseCopy {
	if c.NodeID == "" {
		c.NodeID = rt.localNodeID
	}
	return c
}

// databaseForCopies loads the database and the copy store, writing the error itself.
func (rt *Router) databaseForCopies(w http.ResponseWriter, r *http.Request) (*store.DesiredDatabase, databaseCopyStore, bool) {
	name := r.PathValue("name")
	copies, ok := rt.databases.(databaseCopyStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "read copies are not available on this control plane")
		return nil, nil, false
	}
	d, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return nil, nil, false
	}
	if err != nil {
		rt.internalError(w, "api: database copies: load database failed", err, slog.String("name", name))
		return nil, nil, false
	}
	return d, copies, true
}

// handleListDatabaseCopies lists a database's copies with their zone, state and lag.
func (rt *Router) handleListDatabaseCopies(w http.ResponseWriter, r *http.Request) {
	d, copies, ok := rt.databaseForCopies(w, r)
	if !ok {
		return
	}
	rows, err := copies.ListDatabaseCopies(r.Context(), d.Name)
	if err != nil {
		rt.internalError(w, "api: list database copies failed", err, slog.String("name", d.Name))
		return
	}
	out := databaseCopyListResponse{Database: d.Name, Copies: make([]databaseCopyResource, 0, len(rows))}
	for _, c := range rows {
		out.Copies = append(out.Copies, toDatabaseCopyResource(rt.onNode(c)))
	}
	writeJSON(w, http.StatusOK, out)
}

// copyPreconditions answers why this database cannot have a read copy at all.
func (rt *Router) copyPreconditions(w http.ResponseWriter, d *store.DesiredDatabase) bool {
	switch {
	case d.Engine != store.EnginePostgres:
		writeError(w, http.StatusBadRequest, "read copies are only available for PostgreSQL, not "+d.Engine)
	case tooOldForCopies(d.Version):
		writeError(w, http.StatusBadRequest, "read copies need PostgreSQL "+strconv.Itoa(database.CopyMinPostgresMajor)+" or newer")
	case rt.localNodeID == "":
		writeError(w, http.StatusConflict, "read copies need mesh networking: set APP_MESH_ENABLED=1 on the control plane and restart it")
	case rt.secrets == nil:
		writeError(w, http.StatusConflict, "read copies need secrets storage for the replication password: configure a master key first")
	default:
		return true
	}
	return false
}

func tooOldForCopies(version string) bool {
	major := database.PostgresMajor(version)
	return major != 0 && major < database.CopyMinPostgresMajor
}

// handleAddDatabaseCopy adds a PostgreSQL read copy on a node in another zone.
func (rt *Router) handleAddDatabaseCopy(w http.ResponseWriter, r *http.Request) {
	var req addDatabaseCopyRequest
	if !decodeReq(w, r, &req) {
		return
	}
	req.NodeID = rt.pinnedNodeID(req.NodeID)
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "unknown node_id"), nodeRef(req.NodeID)) {
		return
	}
	d, copies, ok := rt.databaseForCopies(w, r)
	if !ok || !rt.requireMultiNode(w) || !rt.copyPreconditions(w, d) {
		return
	}
	ctx := r.Context()
	cands, err := rt.placementCandidates(ctx)
	if err != nil {
		rt.internalError(w, "api: add database copy: list nodes failed", err, slog.String("name", d.Name))
		return
	}
	rows, err := copies.ListDatabaseCopies(ctx, d.Name)
	if err != nil {
		rt.internalError(w, "api: add database copy: list copies failed", err, slog.String("name", d.Name))
		return
	}
	primaryNode := d.NodeID
	if primaryNode == "" {
		primaryNode = rt.localNodeID
	}
	primaryZone := ""
	if at := slices.IndexFunc(cands, func(c placement.Candidate) bool { return c.ID == primaryNode }); at >= 0 {
		primaryZone = placement.ZoneOf(cands[at].Labels)
	}
	if primaryZone == "" {
		writeError(w, http.StatusConflict, "the primary's node has no zone label: label it with "+placement.LabelZone+" before adding a copy")
		return
	}
	holders := []placement.DatabaseHolder{{NodeID: primaryNode, Zone: primaryZone}}
	for _, c := range rows {
		if c.Role == store.DatabaseCopyReplica {
			holders = append(holders, placement.DatabaseHolder{NodeID: c.NodeID, Zone: c.Zone})
		}
	}
	decision, err := placement.PickDatabaseCopyNode(cands, placement.Request{Needs: serviceRequests(d.Resources, 1)}, holders)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	nodeID, zone, why := chooseCopyNode(cands, decision, req)
	if why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	// A node picked by zone or placement needs the same permission as a named one.
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusConflict, "you are not allowed to place a copy on the eligible node"), nodeRef(nodeID)) {
		return
	}
	// The first sync is a raw copy of the primary's files, which only the same CPU type can read.
	exec := rt.moveExec()
	src, srcErr := exec.nodeArch(ctx, primaryNode)
	dst, dstErr := exec.nodeArch(ctx, nodeID)
	if err := errors.Join(srcErr, dstErr); err != nil {
		rt.internalError(w, "api: add database copy: read node CPU type failed", err, slog.String("name", d.Name))
		return
	}
	if src == "" || dst == "" {
		writeError(w, http.StatusConflict, "the CPU type of the primary's node or of the copy's node is not known: update or reconnect the agent there, then try again")
		return
	}
	if src != dst {
		writeError(w, http.StatusConflict, "a copy needs the same CPU type as the primary ("+src+"), and the chosen node is "+dst+": pick another node")
		return
	}
	if err := copies.AddDatabaseCopy(ctx, d.Name, primaryZone, nodeID, zone); errors.Is(err, store.ErrDatabaseCopyConflict) {
		writeError(w, http.StatusConflict, "that zone or node already holds this database")
		return
	} else if err != nil {
		rt.internalError(w, "api: add database copy failed", err, slog.String("name", d.Name))
		return
	}
	// Reserved only once the copy exists: publishing the port restarts the primary.
	if err := copies.EnsureDatabaseCopyMeshPort(ctx, d.Name, rt.multiNode.portMin, rt.multiNode.portMax); err != nil {
		rt.internalError(w, "api: add database copy: reserve mesh port failed", errors.Join(err, copies.DeleteDatabaseCopy(ctx, d.Name, nodeID)), slog.String("name", d.Name))
		return
	}
	resp := addDatabaseCopyResponse{
		Copy:     databaseCopyResource{NodeID: nodeID, Zone: zone, Role: store.DatabaseCopyReplica, State: store.DatabaseCopyPending},
		Warnings: append(decision.Warnings, "the primary restarts once if it was not yet published on the mesh"),
	}
	if nodeID == decision.NodeID {
		resp.Why = decision.Why
	}
	writeJSON(w, http.StatusAccepted, resp)
}

// chooseCopyNode applies the caller's zone or node wish to the eligible
// nodes, returning a refusal text when none satisfies it.
func chooseCopyNode(cands []placement.Candidate, d placement.Decision, req addDatabaseCopyRequest) (nodeID, zone, why string) {
	zoneOf := func(id string) string {
		at := slices.IndexFunc(cands, func(c placement.Candidate) bool { return c.ID == id })
		if at < 0 {
			return ""
		}
		return placement.ZoneOf(cands[at].Labels)
	}
	matches := func(id string) bool {
		return (req.NodeID == "" || id == req.NodeID) && (req.Zone == "" || zoneOf(id) == req.Zone)
	}
	if matches(d.NodeID) {
		return d.NodeID, zoneOf(d.NodeID), ""
	}
	refusal := "no eligible node matches the requested zone or node"
	for _, e := range d.Considered {
		if e.Eligible && matches(e.NodeID) {
			return e.NodeID, zoneOf(e.NodeID), ""
		}
		if !e.Eligible && req.NodeID != "" && e.NodeID == req.NodeID {
			refusal = "that node cannot hold a copy: " + e.Reason
		}
	}
	return "", "", refusal
}

// handleRemoveDatabaseCopy removes a read copy and its replication slot.
func (rt *Router) handleRemoveDatabaseCopy(w http.ResponseWriter, r *http.Request) {
	d, copies, ok := rt.databaseForCopies(w, r)
	if !ok {
		return
	}
	nodeID := r.PathValue("node")
	rows, err := copies.ListDatabaseCopies(r.Context(), d.Name)
	if err != nil {
		rt.internalError(w, "api: remove database copy: list failed", err, slog.String("name", d.Name))
		return
	}
	at := slices.IndexFunc(rows, func(c store.DatabaseCopy) bool { return rt.onNode(c).NodeID == nodeID })
	if at < 0 {
		writeError(w, http.StatusNotFound, "the database has no copy on that node")
		return
	}
	if rows[at].Role != store.DatabaseCopyReplica {
		writeError(w, http.StatusConflict, "the primary cannot be removed")
		return
	}
	force := r.URL.Query().Get("force") == "true"
	// The row stays until the reconciler has removed the container and the slot.
	if err := copies.RequestDatabaseCopyRemoval(r.Context(), d.Name, nodeID, force); errors.Is(err, store.ErrDatabaseCopyNotFound) {
		writeError(w, http.StatusNotFound, "the database has no copy on that node")
		return
	} else if err != nil {
		rt.internalError(w, "api: remove database copy failed", err, slog.String("name", d.Name))
		return
	}
	removed := toDatabaseCopyResource(rows[at])
	removed.State, removed.Message = store.DatabaseCopyRemoving, ""
	if force {
		removed.State = store.DatabaseCopyRemovingForced
	}
	writeJSON(w, http.StatusAccepted, removed)
}
