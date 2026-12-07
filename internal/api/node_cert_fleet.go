package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

const maxCertRenewBody = 64 << 10

// WithAgentCANotAfter lets the certificate fleet view show when the agent CA
// itself expires. Zero hides the CA row's expiry.
func WithAgentCANotAfter(t time.Time) Option {
	// ref: ffba099425d3
	return func(rt *Router) { rt.nodeCerts.caNotAfter = t }
}

// nodeCertFleetRow is one certificate in the fleet view: the CA or a node's.
type nodeCertFleetRow struct {
	// Kind is "ca" or "node".
	Kind          string     `json:"kind"`
	NodeID        string     `json:"node_id,omitempty"`
	Name          string     `json:"name"`
	State         string     `json:"state"`
	NotAfter      *time.Time `json:"not_after,omitempty"`
	DaysRemaining *int       `json:"days_remaining,omitempty"`
	// RenewalState is "failing" after an agent-reported failed renewal,
	// "due" inside the warning window, else "ok".
	RenewalState        string `json:"renewal_state"`
	ConsecutiveFailures int    `json:"consecutive_failures,omitempty"`
	Fingerprint         string `json:"fingerprint,omitempty"`
}

type nodeCertFleetResponse struct {
	WarningDays  int                `json:"warning_days"`
	CriticalDays int                `json:"critical_days"`
	Certificates []nodeCertFleetRow `json:"certificates"`
}

// handleListNodeCertificates lists the agent CA (root only) and every visible
// node certificate with expiry and renewal state, soonest expiry first.
func (rt *Router) handleListNodeCertificates(w http.ResponseWriter, r *http.Request) {
	rows, warning, critical, ok := rt.nodeCertFleet(w, r, true)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, nodeCertFleetResponse{
		WarningDays: int(warning.Hours() / 24), CriticalDays: int(critical.Hours() / 24), Certificates: rows,
	})
}

// nodeCertFleet builds the sorted rows. Nodes the caller may not read are
// dropped, and the CA row is for root callers only.
func (rt *Router) nodeCertFleet(w http.ResponseWriter, r *http.Request, withCA bool) ([]nodeCertFleetRow, time.Duration, time.Duration, bool) {
	caller, err := rt.newRefCaller(r)
	if err != nil {
		rt.internalError(w, "api: node certificates: resolve caller", err)
		return nil, 0, 0, false
	}
	nodes, err := rt.nodes.ListNodes(r.Context())
	if err != nil {
		rt.internalError(w, "api: node certificates: list nodes failed", err)
		return nil, 0, 0, false
	}
	warning, critical := rt.nodeCerts.thresholds()
	renewal := rt.renewalStates(r.Context())
	now := time.Now()
	rows := make([]nodeCertFleetRow, 0, len(nodes)+1)
	for i := range nodes {
		n := nodes[i]
		if rt.isLocalNodeRecord(&n) || !authorizeResource(caller.abilities, caller.policies, AbilityRead, resourcePrefixNode+n.ID) {
			continue
		}
		state, left := alerting.ClassifyNodeCert(n, warning, critical, now)
		row := nodeCertFleetRow{Kind: "node", NodeID: n.ID, Name: n.Name, State: string(state), NotAfter: n.CertNotAfter, Fingerprint: n.CertFingerprint, RenewalState: "ok"}
		if row.Name == "" {
			row.Name = n.ID
		}
		if n.CertNotAfter != nil && state != alerting.NodeCertRevoked {
			days := int(math.Floor(left.Hours() / 24))
			row.DaysRemaining = &days
		}
		if state == alerting.NodeCertExpiring || state == alerting.NodeCertCritical {
			row.RenewalState = "due"
		}
		if st, ok := renewal[n.ID]; ok && st.RenewLastError != "" {
			row.RenewalState, row.ConsecutiveFailures = "failing", st.RenewConsecutiveFails
		}
		rows = append(rows, row)
	}
	if withCA && rt.callerIsRoot(r) {
		rows = append(rows, rt.caFleetRow(now, warning, critical))
	}
	// Certificates without an expiry (unknown, revoked) sort last.
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i].NotAfter, rows[j].NotAfter
		if a == nil || b == nil {
			return a != nil && b == nil
		}
		return a.Before(*b)
	})
	return rows, warning, critical, true
}

func (rt *Router) caFleetRow(now time.Time, warning, critical time.Duration) nodeCertFleetRow {
	row := nodeCertFleetRow{Kind: "ca", Name: "agent CA", State: string(alerting.NodeCertUnknown), RenewalState: "ok", Fingerprint: rt.agentCAFingerprint}
	if t := rt.nodeCerts.caNotAfter; !t.IsZero() {
		state, left := alerting.ClassifyNodeCert(store.Node{CertNotAfter: &t}, warning, critical, now)
		days := int(math.Floor(left.Hours() / 24))
		row.State, row.NotAfter, row.DaysRemaining = string(state), &t, &days
	}
	return row
}

type nodeCertBulkRenewRequest struct {
	// DryRun defaults to true when omitted.
	DryRun  *bool    `json:"dry_run"`
	NodeIDs []string `json:"node_ids"`
}

type nodeCertBulkRenewItem struct {
	NodeID string `json:"node_id"`
	Name   string `json:"name"`
	// Action is would_renew (dry run), requested, or skipped.
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

type nodeCertBulkRenewResponse struct {
	DryRun    bool                    `json:"dry_run"`
	Requested int                     `json:"requested"`
	Items     []nodeCertBulkRenewItem `json:"items"`
}

// handleBulkRenewNodeCertificates asks agents inside the warning window to renew, as a dry run unless told otherwise.
// It uses the same renew-now frame as the single-node route and never issues certificates.
func (rt *Router) handleBulkRenewNodeCertificates(w http.ResponseWriter, r *http.Request) {
	var req nodeCertBulkRenewRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCertRenewBody)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	dryRun := req.DryRun == nil || *req.DryRun
	if !dryRun && rt.nodeCerts.trust == nil {
		writeError(w, http.StatusNotImplemented, "certificate renewal on demand is not available on this control plane")
		return
	}
	rows, _, _, ok := rt.nodeCertFleet(w, r, false)
	if !ok {
		return
	}
	want := map[string]bool{}
	for _, id := range req.NodeIDs {
		want[id] = true
	}
	resp := nodeCertBulkRenewResponse{DryRun: dryRun, Items: []nodeCertBulkRenewItem{}}
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row.NodeID] = true
		if len(want) > 0 && !want[row.NodeID] {
			continue
		}
		item := nodeCertBulkRenewItem{NodeID: row.NodeID, Name: row.Name, Action: "skipped"}
		switch {
		case row.State == string(alerting.NodeCertExpired):
			item.Reason = "certificate expired: re-enroll the node"
		case row.State == string(alerting.NodeCertRevoked):
			item.Reason = "certificate revoked: re-enroll the node"
		case row.RenewalState == "ok":
			item.Reason = "outside the warning window"
		case dryRun:
			item.Action = "would_renew"
		default:
			item = rt.requestNodeRenew(r, row, item)
		}
		if item.Action == "requested" {
			resp.Requested++
		}
		resp.Items = append(resp.Items, item)
	}
	for id := range want {
		if !seen[id] {
			resp.Items = append(resp.Items, nodeCertBulkRenewItem{NodeID: id, Name: id, Action: "skipped", Reason: "node not found"})
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// requestNodeRenew asks one connected agent to renew now and records the
// operator event for that node.
func (rt *Router) requestNodeRenew(r *http.Request, row nodeCertFleetRow, item nodeCertBulkRenewItem) nodeCertBulkRenewItem {
	err := rt.nodeCerts.trust.RequestRenew(row.NodeID)
	switch {
	case errors.Is(err, agent.ErrNodeNotConnected):
		item.Reason = "node not connected: it renews when it reconnects"
	case err != nil:
		rt.logger.Error("api: bulk renew: request failed", slog.String("node_id", row.NodeID), slog.String("error", err.Error()))
		item.Reason = "could not reach the node's agent"
	default:
		item.Action = "requested"
		_, _, actor, _ := rt.currentActor(r)
		rt.nodeCerts.trust.RecordSecurityEvent(store.NodeSecurityEvent{
			NodeID: row.NodeID, Kind: store.SecurityKindRenewRequest, Outcome: store.SecurityOutcomeInfo, Reason: "bulk_renew", Detail: store.NodeSecurityDetail{Actor: actor},
		})
	}
	return item
}
