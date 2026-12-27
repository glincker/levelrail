package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/hwhealth"
	"github.com/glincker/levelrail/internal/store"
)

type nodeHardwareResponse struct {
	NodeID   string `json:"node_id"`
	Reported bool   `json:"reported"`
	Stale    bool   `json:"stale"`
	Status   string `json:"status"`
	// Partial marks a report with no SMART data for some or all disks, as from a containerized agent.
	Partial  bool   `json:"partial,omitempty"`
	Message  string `json:"message,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Fix      string `json:"fix,omitempty"`
	DocsPath string `json:"docs_path,omitempty"`
}

// nodeHardware judges a node's last report with the same limits as this server.
func (rt *Router) nodeHardware(ctx context.Context, nodeID string) nodeHardwareResponse {
	// ref: fd4e93f89338
	out := nodeHardwareResponse{NodeID: nodeID, Status: doctorStatusUnknown}
	if rt.nodeOnb == nil {
		return out
	}
	st, ok := rt.nodeOnb.src.Get(nodeID)
	if !ok || st.Report.Hardware == nil {
		return out
	}
	c := hardwareCheck(*st.Report.Hardware, rt.hardwareLimits(ctx))
	out.Reported, out.Stale = true, st.Stale(rt.nodeOnb.now())
	out.Status, out.Message, out.Evidence, out.Fix, out.DocsPath = c.Status, c.Message, c.Evidence, c.Fix, c.DocsPath
	out.Partial = partialCoverage(st.Report.Hardware.SMART)
	if out.Partial && out.Status == doctorStatusOK {
		out.Message += " (partial coverage: disk SMART was not fully read)"
	}
	return out
}

func partialCoverage(s hwhealth.SMART) bool {
	return s.Unavailable != "" || len(s.Disks) == 0 ||
		slices.ContainsFunc(s.Disks, func(d hwhealth.Disk) bool { return d.Unavailable != "" })
}

// handleNodeHardware reports the hardware facts and health of one server, root only.
func (rt *Router) handleNodeHardware(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	_, err := rt.nodes.GetNode(r.Context(), id)
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: node hardware: load failed", err, slog.String("node_id", id))
		return
	}
	writeJSON(w, http.StatusOK, rt.nodeHardware(r.Context(), id))
}

// nodeHardwareAttentionItems is computed live, so an item clears once the node reports healthy.
// This server is skipped: its own doctor already raises it.
func (rt *Router) nodeHardwareAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.nodeOnb == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	nodes, err := rt.nodes.ListNodes(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list nodes failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for i := range nodes {
		n := &nodes[i]
		if rt.isLocalNodeRecord(n) {
			continue
		}
		h := rt.nodeHardware(r.Context(), n.ID)
		if h.Stale || (h.Status != doctorStatusFail && h.Status != doctorStatusWarn) {
			continue
		}
		items = append(items, attention.NodeHardwareItem(n.ID, n.Name, h.Status == doctorStatusFail, h.Message))
	}
	return items
}
