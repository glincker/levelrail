package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionNodeReservation is the audit action of a changed node capacity reservation.
const AuditActionNodeReservation = "node.reservation_change"

var reservationPurposeRE = lazyre.New(`^[a-z0-9][a-z0-9._-]{0,39}$`)

type nodeReservationStore interface {
	ListNodeReservations(ctx context.Context, nodeID string) ([]store.NodeReservation, error)
	SetNodeReservation(ctx context.Context, r store.NodeReservation) error
	ClearNodeReservation(ctx context.Context, nodeID, purpose string) error
	SumNodeReservations(ctx context.Context) (map[string]store.NodeReservation, error)
}

type nodeReservationsResponse struct {
	NodeID       string                  `json:"node_id"`
	Reservations []store.NodeReservation `json:"reservations"`
	CPUMilli     int64                   `json:"cpu_milli_reserved"`
	MemoryBytes  int64                   `json:"memory_bytes_reserved"`
	MaxPercent   int                     `json:"max_percent"`
}

type setNodeReservationRequest struct {
	CPUMilli    int64 `json:"cpu_milli"`
	MemoryBytes int64 `json:"memory_bytes"`
}

func (rt *Router) reservationStore(w http.ResponseWriter) (nodeReservationStore, bool) {
	// ref: df906f6a7d1d
	if !rt.requireMultiNode(w) {
		return nil, false
	}
	rs, ok := rt.multiNode.store.(nodeReservationStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "node reservations are not available on this control plane")
	}
	return rs, ok
}

// nodeReservationsBody lists one node's reservations with their totals.
func (rt *Router) nodeReservationsBody(ctx context.Context, rs nodeReservationStore, nodeID string) (nodeReservationsResponse, error) {
	rows, err := rs.ListNodeReservations(ctx, nodeID)
	if err != nil {
		return nodeReservationsResponse{}, err
	}
	out := nodeReservationsResponse{NodeID: nodeID, Reservations: rows, MaxPercent: rt.runtimeSettings.Limit(ctx, runtimesettings.KeyNodesReserveMaxPercent)}
	for _, r := range rows {
		out.CPUMilli += r.CPUMilli
		out.MemoryBytes += r.MemoryBytes
	}
	return out, nil
}

// handleListNodeReservations lists the CPU and memory a node keeps back from placement, by purpose.
func (rt *Router) handleListNodeReservations(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.reservationStore(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: list node reservations: look up node failed", err, slog.String("node_id", id))
		return
	}
	body, err := rt.nodeReservationsBody(r.Context(), rs, id)
	if err != nil {
		rt.internalError(w, "api: list node reservations failed", err, slog.String("node_id", id))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// handleSetNodeReservation sets or replaces one named capacity reservation on a node, within the allowed share.
func (rt *Router) handleSetNodeReservation(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.reservationStore(w)
	if !ok {
		return
	}
	id, purpose := r.PathValue("id"), r.PathValue("purpose")
	var req setNodeReservationRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if !reservationPurposeRE.MatchString(purpose) {
		writeError(w, http.StatusBadRequest, "purpose must be 1 to 40 lowercase letters, digits, dots, dashes or underscores")
		return
	}
	if req.CPUMilli < 0 || req.MemoryBytes < 0 || (req.CPUMilli == 0 && req.MemoryBytes == 0) {
		writeError(w, http.StatusBadRequest, "reserve a positive cpu_milli or memory_bytes")
		return
	}
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set node reservation: look up node failed", err, slog.String("node_id", id))
		return
	}
	cur, err := rt.nodeReservationsBody(r.Context(), rs, id)
	if err != nil {
		rt.internalError(w, "api: set node reservation: read failed", err, slog.String("node_id", id))
		return
	}
	cpu, mem := req.CPUMilli, req.MemoryBytes
	for _, e := range cur.Reservations {
		if e.Purpose != purpose {
			cpu, mem = cpu+e.CPUMilli, mem+e.MemoryBytes
		}
	}
	capacity := rt.usableCapacity(r.Context(), id)
	if !capacity.CPUMilli.Known || !capacity.MemoryBytes.Known {
		writeError(w, http.StatusConflict, "the node has not reported its CPU and memory yet, so a reservation cannot be checked against it")
		return
	}
	if cpu*100 > capacity.CPUMilli.Value*int64(cur.MaxPercent) || mem*100 > capacity.MemoryBytes.Value*int64(cur.MaxPercent) {
		writeError(w, http.StatusConflict, fmt.Sprintf("reservations on this node may hold back at most %d%% of its CPU and memory", cur.MaxPercent))
		return
	}
	actor := rt.accessActor(r)
	res := store.NodeReservation{NodeID: id, Purpose: purpose, CPUMilli: req.CPUMilli, MemoryBytes: req.MemoryBytes, UpdatedBy: actor.id}
	if err := rs.SetNodeReservation(r.Context(), res); err != nil {
		rt.internalError(w, "api: set node reservation failed", err, slog.String("node_id", id))
		return
	}
	rt.auditOperatorEvent(r, AbilityRoot, AuditActionNodeReservation, map[string]any{"node_id": id, "purpose": purpose, "cpu_milli": req.CPUMilli, "memory_bytes": req.MemoryBytes})
	body, err := rt.nodeReservationsBody(r.Context(), rs, id)
	if err != nil {
		rt.internalError(w, "api: set node reservation: reread failed", err, slog.String("node_id", id))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// handleClearNodeReservation removes one named capacity reservation from a node.
func (rt *Router) handleClearNodeReservation(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.reservationStore(w)
	if !ok {
		return
	}
	id, purpose := r.PathValue("id"), r.PathValue("purpose")
	if err := rs.ClearNodeReservation(r.Context(), id, purpose); errors.Is(err, store.ErrNodeReservationNotFound) {
		writeError(w, http.StatusNotFound, "the node has no reservation with that purpose")
		return
	} else if err != nil {
		rt.internalError(w, "api: clear node reservation failed", err, slog.String("node_id", id))
		return
	}
	rt.auditOperatorEvent(r, AbilityRoot, AuditActionNodeReservation, map[string]any{"node_id": id, "purpose": purpose, "cleared": true})
	w.WriteHeader(http.StatusNoContent)
}
