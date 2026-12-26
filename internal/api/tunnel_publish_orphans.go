package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

const kindTunnelLeftover = "tunnel_address_leftover"

// orphanedPublished returns tunnel addresses no app, site or proxied domain serves any more.
// Their route and DNS record stay in Cloudflare until someone removes them.
func (rt *Router) orphanedPublished(ctx context.Context) ([]store.TunnelPublished, error) {
	// ref: 5d5353b0fc43
	all, err := rt.publishedHosts(ctx)
	if err != nil || len(all) == 0 || rt.domains == nil || rt.staticSites == nil {
		return nil, err
	}
	var out []store.TunnelPublished
	for _, e := range all {
		held, err := rt.publishHostOwner(ctx, e.Hostname)
		if err != nil {
			return nil, err
		}
		if held.owner == "" {
			out = append(out, e)
		}
	}
	return out, nil
}

// handleListOrphaned is instance wide: the owners may be gone, so per-app access cannot apply.
func (rt *Router) handleListOrphaned(w http.ResponseWriter, r *http.Request) {
	_, _, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: published: resolve caller", err)
		return
	}
	member, err := rt.callerIsInstanceMember(r)
	if err != nil {
		rt.internalError(w, "api: published: resolve caller", err)
		return
	}
	if !member || !hasAbility(abilities, AbilityRoot) {
		writeCloudflareError(w, http.StatusForbidden, "forbidden", "listing leftover addresses needs root")
		return
	}
	orphans, err := rt.orphanedPublished(r.Context())
	if err != nil {
		rt.internalError(w, "api: published: leftovers", err)
		return
	}
	out := tunnelPublishedList{Published: []store.TunnelPublished{}}
	for _, e := range orphans {
		if !mayUseAddedAccounts(r.Context()) {
			e.Account = ""
		}
		out.Published = append(out.Published, e)
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) tunnelLeftoverItems(r *http.Request, abilities []string) []attention.Item {
	if !hasAbility(abilities, AbilityRoot) {
		return nil
	}
	orphans, err := rt.orphanedPublished(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: leftover tunnel addresses failed", slog.String("error", err.Error()))
		return nil
	}
	items := make([]attention.Item, 0, len(orphans))
	for _, e := range orphans {
		it := feedItem(attention.Warning, kindTunnelLeftover, e.Hostname,
			"It still points at this server through the tunnel, but nothing here serves it.",
			map[string]string{"host": e.Hostname})
		it.Title = e.Hostname + " is a leftover tunnel address"
		it.Action = "Open the tunnel page and remove it"
		it.Link = "/settings/cloudflare-tunnel"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
