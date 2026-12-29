package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// registerCloudflareTunnelRoutes lists the Cloudflare tunnel routes. Root or a matching team grant (local connector: root only), all audited;
// the token reveal, deletes and hostname removals need step-up.
func (rt *Router) registerCloudflareTunnelRoutes(mux *http.ServeMux) {
	// ref: 4c3feab870db
	// Lists the account tunnels with connectors, public hostnames and whether Levelrail created each.
	mux.HandleFunc("GET /api/v1/cloudflare/tunnels", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareTunnelsScope, rt.hubRead("tunnels", rt.handleListCloudflareTunnels)))
	// Creates a tunnel and returns the connector start commands once; dry run returns the plan.
	mux.HandleFunc("POST /api/v1/cloudflare/tunnels", rt.requireCloudflareAccess(store.CloudflareActionTunnelsWrite, cloudflareTunnelsScope, rt.hubWrite(hubInvTunnels, rt.handleCreateCloudflareTunnel)))
	// Returns the connector start commands again; needs step-up because they carry the token.
	mux.HandleFunc("GET /api/v1/cloudflare/tunnels/{id}/run", rt.requireCloudflareAccess(store.CloudflareActionTunnelsWrite, cloudflareTunnelsScope, rt.handleGetCloudflareTunnelRun))
	// Stores the tunnel token on the built-in connector and starts it; root like Settings, plus step-up and replace=true over another tunnel.
	mux.HandleFunc("PUT /api/v1/cloudflare/local-connector", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleRunCloudflareTunnelHere)))
	// Deletes a tunnel and its Levelrail CNAMEs; answers 409 while a connector is up unless force=true, and needs step-up.
	mux.HandleFunc("DELETE /api/v1/cloudflare/tunnels/{id}", rt.requireCloudflareAccess(store.CloudflareActionTunnelsWrite, cloudflareTunnelsScope, rt.hubWrite(hubInvTunnels, rt.handleDeleteCloudflareTunnel)))
	// Replaces the public hostnames of a tunnel, with automatic proxied CNAMEs; dry run returns the diff.
	mux.HandleFunc("PUT /api/v1/cloudflare/tunnels/{id}/hostnames", rt.requireCloudflareAccess(store.CloudflareActionTunnelsWrite, cloudflareTunnelsScope, rt.hubWrite(hubInvTunnels, rt.handlePutCloudflareTunnelHostnames)))
	// Returns the live tunnel status and its connectors.
	mux.HandleFunc("GET /api/v1/cloudflare/tunnels/{id}/status", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareTunnelsScope, rt.hubRead("tunnels", rt.handleGetCloudflareTunnelStatus)))
}
