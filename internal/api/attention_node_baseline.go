package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/hostbaseline"
	"github.com/glincker/levelrail/internal/store"
)

type nodeBaselineLister interface {
	ListNodeBaselines(ctx context.Context) ([]store.NodeBaseline, error)
}

// nodeBaselineAttentionItems is one item per server that moved away from its accepted baseline.
// Without an accepted baseline nothing is claimed. An accepted section that can no longer be read is named as such.
func (rt *Router) nodeBaselineAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: fc6e88a35437
	lister, ok := rt.nodes.(nodeBaselineLister)
	if !ok || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	rows, err := lister.ListNodeBaselines(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list node baselines failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, row := range rows {
		if row.Accepted == nil {
			continue
		}
		var changed, unreadable []string
		for _, d := range hostbaseline.Diff(row.Accepted, row.Snapshot) {
			switch {
			case !d.Unknown:
				changed = append(changed, d.Section)
			case row.Accepted[d.Section].Known:
				unreadable = append(unreadable, d.Section)
			}
		}
		if len(changed)+len(unreadable) == 0 {
			continue
		}
		name := row.NodeID
		if n, err := rt.nodes.GetNode(r.Context(), row.NodeID); err == nil {
			name = n.Name
		}
		params := map[string]string{"server": name}
		var details []string
		title := fmt.Sprintf("Server %s can no longer be fully checked against its baseline", name)
		action := "Find out why these settings cannot be read on the server"
		if len(changed) > 0 {
			params["sections"] = strings.Join(changed, ", ")
			details = append(details, "Changed since the accepted baseline: "+params["sections"])
			title = fmt.Sprintf("Server %s changed since its baseline", name)
			action = "Review the changes, then accept them as the new baseline"
		}
		if len(unreadable) > 0 {
			params["unreadable"] = strings.Join(unreadable, ", ")
			details = append(details, "No longer readable: "+params["unreadable"])
		}
		it := feedItem(attention.Warning, attention.KindNodeBaselineDrift, name, strings.Join(details, ". "), params)
		it.Title = title
		it.Action = action
		it.Link = "/nodes/" + row.NodeID
		items = append(items, it)
	}
	return items
}
