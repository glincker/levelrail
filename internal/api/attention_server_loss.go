package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/attention"
)

// serverLossAttentionItems raises one item when a fleet of two or more servers holds data with
// no restorable copy. It names data across every team, so only an instance admin sees it.
func (rt *Router) serverLossAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: 060aa3a45758
	if rt.nodes == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	ctx := r.Context()
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list nodes for server loss failed", slog.String("error", err.Error()))
		return nil
	}
	servers := map[string]bool{rt.homeNodeID(""): true}
	for _, n := range nodes {
		servers[n.ID] = true
	}
	if len(servers) < 2 {
		return nil
	}
	data, err := rt.serverLossData(ctx, servers, now)
	if err != nil {
		rt.logger.Warn("api: attention feed: server loss data failed", slog.String("error", err.Error()))
		return nil
	}
	return serverLossItems(data)
}

// serverLossItems keeps data without a copy. Untested copies are left to the restore proof item;
// any status not listed here as having a copy counts against the server.
func serverLossItems(data serverLossData) []attention.Item {
	var names []string
	for _, it := range data.Items {
		switch it.Status {
		case proofProven, proofNever, proofStale:
			continue
		}
		name := it.Name
		if it.App != "" {
			name = it.App + "/" + it.Name
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	detail := fmt.Sprintf("%d items would be lost with their server: %s", len(names), joinFirst(names, 5))
	it := feedItem(attention.Warning, attention.KindServerLoss, "servers", detail, map[string]string{"count": fmt.Sprint(len(names))})
	it.Title = "Losing a server would lose data"
	it.Action = "Back these up to a target off the server, then run a restore test"
	it.Link, it.Class = linkBackups, attention.ClassRecommendation
	it.Command = attention.ClientCommand + " backups coverage"
	return []attention.Item{it}
}
