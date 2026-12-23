package api

import (
	"context"
	"strings"

	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
)

// doctorCheckTunnelOrigin repeats the tunnel's blocked origin notice; it is silent while the tunnel is off.
func (rt *Router) doctorCheckTunnelOrigin(ctx context.Context) []doctorCheckResource {
	// ref: 53173cda598c
	if rt.cloudflareTunnel == nil {
		return nil
	}
	settings, err := rt.cloudflareTunnel.GetCloudflareTunnelSettings(ctx)
	if err != nil || !settings.Enabled {
		return nil
	}
	conditions, err := rt.deploys.GetConditions(ctx, cloudflaretunnel.ControllerName)
	if err != nil {
		return nil
	}
	c := doctorCheckResource{Code: "cloudflare_tunnel_origin", Name: "Cloudflare tunnel origin", Status: doctorStatusOK,
		Message: "no firewall block seen between the tunnel connector and this host"}
	if status, notice := cloudflareTunnelStatus(conditions); status == tunnelStatusDegraded {
		message, _, commands := splitFirewallNotice(notice)
		c.Status, c.Message = doctorStatusWarn, message
		c.Fix, c.DocsPath = strings.Join(commands, "\n"), "/cloudflare-tunnel#host-firewall"
		if hostIsSynology() {
			c.Message, c.Fix = dsmFirewallNotice, ""
		}
	}
	return []doctorCheckResource{c}
}
