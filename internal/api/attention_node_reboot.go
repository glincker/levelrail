package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
)

const kindNodeReboot = attention.KindNodeReboot

// nodeRebootAttentionItems is one item per server whose last upgrade still needs a reboot.
func (rt *Router) nodeRebootAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 8f60841e7f4a
	if !rt.isInstanceAdmin(r, abilities) || rt.nodes == nil {
		return nil
	}
	pending := rt.rebootPendingRuns()
	if len(pending) == 0 {
		return nil
	}
	inv, err := rt.nodeInventory(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: node inventory failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, n := range inv.Items {
		at, ok := pending[rt.guardKey(n.NodeID)]
		// An unknown boot time proves nothing, so only a later run clears it then.
		if !ok || (n.BootUnixSeconds > 0 && time.Unix(n.BootUnixSeconds, 0).After(at)) {
			continue
		}
		date := at.UTC().Format("2006-01-02")
		it := feedItem(attention.Warning, kindNodeReboot, n.Name,
			fmt.Sprintf("An operating system upgrade on %s needs a reboot to take effect", date),
			map[string]string{"date": date})
		it.Title = fmt.Sprintf("Server %s is waiting for a reboot", n.Name)
		it.Action = "Drain the server if it runs apps, then reboot it"
		it.Link = "/nodes/" + n.NodeID
		// Only this server's reboot has a control, and it is on the security page.
		if rt.isLocalGuardNode(n.NodeID) {
			it.Action = "Drain the server if it runs apps, then schedule the reboot on the Security page or run levelrail-cli host-actions reboot"
			it.Link = "/security"
		}
		items = append(items, it)
	}
	return items
}

// rebootPendingRuns maps a node to when its latest successful upgrade asked for a reboot.
func (rt *Router) rebootPendingRuns() map[string]time.Time {
	p := rt.buildPatcher()
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]time.Time{}
	for id, runs := range p.runs {
		for _, run := range runs {
			if run.Status != patchRunSucceeded || run.FinishedAt == nil {
				continue
			}
			if run.RebootRequired {
				out[id] = *run.FinishedAt
			}
			break
		}
	}
	return out
}
