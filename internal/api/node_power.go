package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/wakeonlan"
)

// NodeWakeStore is optional on the Store: a nil value makes the wake routes answer 501.
type NodeWakeStore interface {
	SaveNodeWakeConfig(ctx context.Context, nodeID, mac, broadcast string) error
	GetNodeWake(ctx context.Context, nodeID string) (store.NodeWake, error)
	MarkNodeWake(ctx context.Context, nodeID, at string) error
	MarkNodeCameUp(ctx context.Context, nodeID, at string) error
	DeleteNodeWake(ctx context.Context, nodeID string) error
}

func nodeWakeStoreOf(s Store) NodeWakeStore {
	// ref: c08d426d187d
	p, _ := s.(NodeWakeStore)
	return p
}

type nodeWakeRequest struct {
	MAC       string `json:"mac"`
	Broadcast string `json:"broadcast,omitempty"`
}

type nodeWakeResource struct {
	store.NodeWake
	Configured bool `json:"configured"`
	Online     bool `json:"online"`
}

func (rt *Router) loadWakeNode(w http.ResponseWriter, r *http.Request) (*store.Node, bool) {
	if rt.nodeWake == nil {
		writeError(w, http.StatusNotImplemented, "wake on LAN is not available on this control plane")
		return nil, false
	}
	n, err := rt.nodes.GetNode(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: wake load node failed", err)
		return nil, false
	}
	return n, true
}

// wakeView notes the first report after a wake as the time the node came up.
func (rt *Router) wakeView(ctx context.Context, n *store.Node, wk store.NodeWake) nodeWakeResource {
	online := n.Status == store.NodeStatusOnline
	if online && wk.LastWakeAt != "" && wk.CameUpAt == "" && n.LastSeenAt != nil {
		if sent, err := time.Parse(time.RFC3339, wk.LastWakeAt); err == nil && n.LastSeenAt.After(sent) {
			wk.CameUpAt = n.LastSeenAt.UTC().Format(time.RFC3339)
			if err := rt.nodeWake.MarkNodeCameUp(ctx, n.ID, wk.CameUpAt); err != nil {
				rt.logger.Warn("api: record node came up failed", slog.String("node_id", n.ID), slog.String("error", err.Error()))
			}
		}
	}
	return nodeWakeResource{NodeWake: wk, Configured: wk.MAC != "", Online: online}
}

// handleGetNodeWake reports a node's wake target, its last wake and when it came up.
func (rt *Router) handleGetNodeWake(w http.ResponseWriter, r *http.Request) {
	n, ok := rt.loadWakeNode(w, r)
	if !ok {
		return
	}
	wk, err := rt.nodeWake.GetNodeWake(r.Context(), n.ID)
	if err != nil && !errors.Is(err, store.ErrNodeWakeNotFound) {
		rt.internalError(w, "api: get node wake failed", err, slog.String("node_id", n.ID))
		return
	}
	wk.NodeID = n.ID
	writeJSON(w, http.StatusOK, rt.wakeView(r.Context(), n, wk))
}

// handleSetNodeWake saves the MAC address and LAN broadcast address used to wake a node. An empty mac removes them.
func (rt *Router) handleSetNodeWake(w http.ResponseWriter, r *http.Request) {
	n, ok := rt.loadWakeNode(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[nodeWakeRequest](w, r, 4<<10)
	if !ok {
		return
	}
	if req.MAC == "" {
		if err := rt.nodeWake.DeleteNodeWake(r.Context(), n.ID); err != nil {
			rt.internalError(w, "api: delete node wake failed", err, slog.String("node_id", n.ID))
			return
		}
		writeJSON(w, http.StatusOK, nodeWakeResource{NodeWake: store.NodeWake{NodeID: n.ID}, Online: n.Status == store.NodeStatusOnline})
		return
	}
	mac, err := wakeonlan.ParseMAC(req.MAC)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	bc, err := wakeonlan.CheckBroadcast(req.Broadcast)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Broadcast == "" {
		bc = ""
	}
	if err := rt.nodeWake.SaveNodeWakeConfig(r.Context(), n.ID, mac, bc); err != nil {
		rt.internalError(w, "api: save node wake failed", err, slog.String("node_id", n.ID))
		return
	}
	writeJSON(w, http.StatusOK, nodeWakeResource{NodeWake: store.NodeWake{NodeID: n.ID, MAC: mac, Broadcast: bc}, Configured: true, Online: n.Status == store.NodeStatusOnline})
}

// handleWakeNode sends one Wake on LAN packet from the control plane's network.
func (rt *Router) handleWakeNode(w http.ResponseWriter, r *http.Request) {
	n, ok := rt.loadWakeNode(w, r)
	if !ok {
		return
	}
	wk, err := rt.nodeWake.GetNodeWake(r.Context(), n.ID)
	if errors.Is(err, store.ErrNodeWakeNotFound) {
		writeError(w, http.StatusConflict, "set the node's MAC address first")
		return
	}
	if err != nil {
		rt.internalError(w, "api: wake node load failed", err, slog.String("node_id", n.ID))
		return
	}
	port := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyNodeWakePort)
	if err := wakeonlan.Send(r.Context(), rt.wakeDial, wk.MAC, wk.Broadcast, port); err != nil {
		rt.logger.Warn("api: wake packet failed", slog.String("node_id", n.ID), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "could not send the wake packet from this control plane")
		return
	}
	wk.LastWakeAt, wk.CameUpAt = time.Now().UTC().Format(time.RFC3339), ""
	if err := rt.nodeWake.MarkNodeWake(r.Context(), n.ID, wk.LastWakeAt); err != nil {
		rt.internalError(w, "api: record node wake failed", err, slog.String("node_id", n.ID))
		return
	}
	writeJSON(w, http.StatusAccepted, rt.wakeView(r.Context(), n, wk))
}
