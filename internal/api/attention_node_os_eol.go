package api

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
)

const kindNodeOSEOL = attention.KindNodeOSEOL

// nodeOSEOLAttentionItems is one item per server whose OS support ended or ends soon.
func (rt *Router) nodeOSEOLAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: e8ba8c15dc26
	if !rt.isInstanceAdmin(r, abilities) || rt.nodes == nil {
		return nil
	}
	inv, err := rt.nodeInventory(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: node inventory failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, n := range inv.Items {
		var title, detail string
		severity := attention.Warning
		release := n.OSID + " " + n.OSVersion
		switch n.Support {
		case osSupportEnded:
			title = fmt.Sprintf("Server %s runs an operating system past its end of support", n.Name)
			detail = fmt.Sprintf("%s stopped getting security fixes on %s", release, n.SupportTo)
		case osSupportEnding:
			severity = attention.Info
			title = fmt.Sprintf("Operating system support for server %s ends soon", n.Name)
			detail = fmt.Sprintf("%s stops getting security fixes on %s", release, n.SupportTo)
		default:
			continue
		}
		it := feedItem(severity, kindNodeOSEOL, n.Name, detail,
			map[string]string{"release": release, "date": n.SupportTo, "state": n.Support})
		it.Title = title
		it.Action = "Plan an operating system upgrade or move the apps to a supported server"
		it.Link = "/nodes/inventory"
		items = append(items, it)
	}
	return items
}
