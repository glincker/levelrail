package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// registerCloudflareAccessRoutes lists the hub Access routes. Reads need the view action, changes the Access write action.
func (rt *Router) registerCloudflareAccessRoutes(mux *http.ServeMux) {
	// ref: f68de7229b93
	// Lists Access applications with their policies, the identity providers and the Levelrail app each domain serves.
	mux.HandleFunc("GET /api/v1/cloudflare/access/apps", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareAccessScope, rt.hubRead("access", rt.handleListCloudflareAccessApps)))
	// Creates a managed application with an allow rule; answers 400 invalid_access_rule, 409 access_app_exists or access_not_set_up.
	mux.HandleFunc("POST /api/v1/cloudflare/access/apps", rt.requireCloudflareAccess(store.CloudflareActionAccessWrite, cloudflareAccessScope, rt.hubWrite(hubInvAccess, rt.handleCreateCloudflareAccessApp)))
	// Edits name, session length or rule; a rule that widens who may sign in is critical and needs step-up.
	mux.HandleFunc("PATCH /api/v1/cloudflare/access/apps/{id}", rt.requireCloudflareAccess(store.CloudflareActionAccessWrite, cloudflareAccessScope, rt.hubWrite(hubInvAccess, rt.handlePatchCloudflareAccessApp)))
	// Deletes an application, which exposes its host; critical, step-up, and an unmanaged one needs force.
	mux.HandleFunc("DELETE /api/v1/cloudflare/access/apps/{id}", rt.requireCloudflareAccess(store.CloudflareActionAccessWrite, cloudflareAccessScope, rt.hubWrite(hubInvAccess, rt.handleDeleteCloudflareAccessApp)))
}
