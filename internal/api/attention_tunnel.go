package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
)

const (
	kindTunnelDown    = "cloudflare_tunnel_down"
	tunnelStatusError = "error"
)

// tunnelAttentionItems raises one item while the enabled tunnel is not running.
// A degraded tunnel is left to the doctor check, which already lists it.
func (rt *Router) tunnelAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: b2ae68d28046
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	// Instance wide settings, a team-only caller does not see them.
	member, err := rt.callerIsInstanceMember(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: tunnel visibility failed", slog.String("error", err.Error()))
		return nil
	}
	if !member {
		return nil
	}
	items := rt.tunnelLeftoverItems(r, abilities)
	if rt.cloudflareTunnel == nil || rt.deploys == nil {
		return items
	}
	ctx := r.Context()
	settings, err := rt.cloudflareTunnel.GetCloudflareTunnelSettings(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: tunnel settings failed", slog.String("error", err.Error()))
		return items
	}
	if !settings.Enabled {
		return items
	}
	conditions, err := rt.deploys.GetConditions(ctx, cloudflaretunnel.ControllerName)
	if err != nil {
		rt.logger.Warn("api: attention feed: tunnel conditions failed", slog.String("error", err.Error()))
		return items
	}
	status, message := cloudflareTunnelStatus(conditions)
	if status != tunnelStatusError {
		return items
	}
	detail := "Addresses published through the tunnel are unreachable: " + attention.SafeErrorText(message)
	it := feedItem(attention.Critical, kindTunnelDown, "cloudflare", detail, nil)
	it.Title = "Cloudflare tunnel is down"
	it.Action = "Open the tunnel page, read the connector logs and run the check, or run: " +
		rt.cliName() + " cloudflare-tunnel check"
	it.Link = "/settings/cloudflare-tunnel"
	it.Class = attention.ClassIncident
	return append(items, it)
}
