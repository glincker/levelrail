package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// registerCloudflareCertRoutes lists the hub certificate routes. Reads need the view action, changes the edge write action; revoke and SSL mode also need step-up.
func (rt *Router) registerCloudflareCertRoutes(mux *http.ServeMux) {
	// ref: 4e536be1923c
	// Lists edge and origin certificates per zone with the SSL mode and where each origin certificate is installed.
	mux.HandleFunc("GET /api/v1/cloudflare/certificates", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareCertsListScope, rt.hubRead("certs", rt.handleListCloudflareCertificates)))
	// Issues an origin certificate through Cloudflare and installs it on one domain; the key stays in the certificate store.
	mux.HandleFunc("POST /api/v1/cloudflare/certificates/origin", rt.requireCloudflareAccess(store.CloudflareActionEdgeWrite, cloudflareCertsIssueScope, rt.hubWrite(hubInvCerts, rt.handleIssueCloudflareOriginCert)))
	// Revokes an issued origin certificate; answers 409 cert_in_use while installed unless forced, and needs step-up.
	mux.HandleFunc("DELETE /api/v1/cloudflare/certificates/origin/{id}", rt.requireCloudflareAccess(store.CloudflareActionEdgeWrite, rt.cloudflareCertsRevokeScope, rt.hubWrite(hubInvCerts, rt.handleRevokeCloudflareOriginCert)))
	// Sets a zone's SSL mode; strict answers 409 origin_not_ready when a proxied hostname lacks an origin certificate unless forced, and needs step-up.
	mux.HandleFunc("PUT /api/v1/cloudflare/zones/{zone_id}/ssl-mode", rt.requireCloudflareAccess(store.CloudflareActionEdgeWrite, cloudflareSSLModeScope, rt.hubWrite(hubInvZone, rt.handlePutCloudflareSSLMode)))
}
