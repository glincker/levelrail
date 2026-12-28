package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// nodeDrainAttentionItems raises cordoned servers whose newest drain stopped early.
// Drain history is instance admin only, the same as the drain routes.
func (rt *Router) nodeDrainAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: a3df94406e43
	if rt.multiNode == nil || rt.nodes == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	ctx := r.Context()
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list nodes for drains failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, n := range nodes {
		if n.Schedulable {
			continue
		}
		drains, err := rt.multiNode.store.ListNodeDrains(ctx, n.ID, 1)
		if err != nil {
			rt.logger.Warn("api: attention feed: list node drains failed", slog.String("node_id", n.ID), slog.String("error", err.Error()))
			continue
		}
		if len(drains) == 0 {
			continue
		}
		d := drains[0]
		if d.Status != store.NodeMoveStatusFailed && d.Status != store.NodeDrainStatusPartial {
			continue
		}
		name := n.Name
		if name == "" {
			name = n.ID
		}
		reason := attention.SafeErrorText(d.Error)
		it := feedItem(attention.Warning, attention.KindNodeDrainStopped, n.ID,
			"The server stays cordoned: "+reason,
			map[string]string{"name": name, "reason": reason, "drain": d.ID})
		it.Title = "Drain of " + name + " stopped"
		it.Action = "Fix the cause and run the drain again, or uncordon the server."
		it.Link = "/nodes"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
