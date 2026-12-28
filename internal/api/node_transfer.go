package api

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/transfer"
)

const (
	transferBodyLimit     = 1 << 10
	transferMaxAllowance  = 1_000_000
	transferMaxBillingDay = 28
)

// WithTransfer enables transfer allowance tracking.
func WithTransfer(svc *transfer.Service) Option {
	// ref: d654058c6d57
	return func(rt *Router) { rt.transfer = svc }
}

type transferResource struct {
	NodeID        string     `json:"node_id"`
	Tracked       bool       `json:"tracked"`
	Since         *time.Time `json:"since,omitempty"`
	PeriodStart   time.Time  `json:"period_start"`
	PeriodEnd     time.Time  `json:"period_end"`
	ReceivedBytes int64      `json:"received_bytes"`
	SentBytes     int64      `json:"sent_bytes"`
	UsedBytes     int64      `json:"used_bytes"`
	ForecastBytes *int64     `json:"forecast_bytes,omitempty"`
	AllowanceGB   int64      `json:"allowance_gb"`
	BillingDay    int        `json:"billing_day"`
	Direction     string     `json:"direction"`
	Warn          bool       `json:"warn"`
}

type setTransferRequest struct {
	AllowanceGB int64  `json:"allowance_gb"`
	BillingDay  int    `json:"billing_day"`
	Direction   string `json:"direction"`
}

func (rt *Router) registerTransferRoutes(mux *http.ServeMux) {
	// Bytes moved this billing period against the server's monthly allowance.
	mux.HandleFunc("GET /api/v1/nodes/{id}/transfer", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeTransfer))
	// Sets the allowance, billing day and counted direction; 0 GB removes it.
	mux.HandleFunc("PUT /api/v1/nodes/{id}/transfer", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleSetNodeTransfer))
}

func (rt *Router) transferNode(w http.ResponseWriter, r *http.Request) (string, bool) {
	if rt.transfer == nil {
		writeError(w, http.StatusNotImplemented, "transfer tracking is not configured on this control plane")
		return "", false
	}
	id := r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return "", false
	} else if err != nil {
		rt.internalError(w, "api: transfer: load node failed", err, slog.String("node_id", id))
		return "", false
	}
	return id, true
}

func (rt *Router) transferWarnPercent(r *http.Request) int {
	if rt.runtimeSettings == nil {
		return 0
	}
	return rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyTransferWarnPercent)
}

func (rt *Router) writeNodeTransfer(w http.ResponseWriter, r *http.Request, id string) {
	u, err := rt.transfer.Usage(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: transfer: read usage failed", err, slog.String("node_id", id))
		return
	}
	res := transferResource{
		NodeID: id, Tracked: u.Tracked, PeriodStart: u.PeriodStart, PeriodEnd: u.PeriodEnd,
		ReceivedBytes: u.Rx, SentBytes: u.Tx, UsedBytes: u.UsedBytes, ForecastBytes: u.ForecastBytes,
		BillingDay: u.Plan.BillingDay, Direction: u.Plan.Direction, Warn: u.Alert(rt.transferWarnPercent(r)),
	}
	if u.HasPlan {
		res.AllowanceGB = u.Plan.AllowanceGB
	}
	if u.Tracked {
		res.Since = &u.Since
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleGetNodeTransfer(w http.ResponseWriter, r *http.Request) {
	if id, ok := rt.transferNode(w, r); ok {
		rt.writeNodeTransfer(w, r, id)
	}
}

func (rt *Router) handleSetNodeTransfer(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.transferNode(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[setTransferRequest](w, r, transferBodyLimit)
	if !ok {
		return
	}
	if req.BillingDay == 0 {
		req.BillingDay = 1
	}
	if req.Direction == "" {
		req.Direction = transfer.DirectionOutbound
	}
	if req.AllowanceGB < 0 || req.AllowanceGB > transferMaxAllowance || req.BillingDay < 1 || req.BillingDay > transferMaxBillingDay ||
		(req.Direction != transfer.DirectionOutbound && req.Direction != transfer.DirectionTotal) {
		writeError(w, http.StatusBadRequest, "allowance_gb must be 0 to 1000000, billing_day 1 to 28 and direction outbound or total")
		return
	}
	if err := rt.transfer.Store.SetTransferPlan(r.Context(), store.TransferPlan{NodeID: id, AllowanceGB: req.AllowanceGB, BillingDay: req.BillingDay, Direction: req.Direction}); err != nil {
		rt.internalError(w, "api: transfer: save plan failed", err, slog.String("node_id", id))
		return
	}
	rt.writeNodeTransfer(w, r, id)
}

// transferAttentionItems raises servers near or forecast over their allowance, for instance admins.
func (rt *Router) transferAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.transfer == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	plans, err := rt.transfer.Store.ListTransferPlans(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list transfer plans failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, p := range plans {
		u, err := rt.transfer.Usage(r.Context(), p.NodeID)
		if err != nil {
			rt.logger.Warn("api: attention feed: read transfer usage failed", slog.String("error", err.Error()))
			continue
		}
		if !u.Alert(rt.transferWarnPercent(r)) {
			continue
		}
		name := p.NodeID
		if n, err := rt.nodes.GetNode(r.Context(), p.NodeID); err == nil {
			name = n.Name
		}
		items = append(items, feedItem(attention.Warning, attention.KindNodeTransfer, name,
			"Monthly transfer is near or forecast over the allowance.", map[string]string{"node": p.NodeID}))
	}
	return items
}
