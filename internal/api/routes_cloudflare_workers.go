package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// registerCloudflareWorkersRoutes lists the hub Workers and Pages routes. Reads need the view action, rollbacks the workers write action.
func (rt *Router) registerCloudflareWorkersRoutes(mux *http.ServeMux) {
	// ref: 78887f76c063
	// Lists Workers scripts (routes, custom domains, latest deployment) and Pages projects; routes and domains are read only.
	mux.HandleFunc("GET /api/v1/cloudflare/workers", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareWorkersScope, rt.hubRead("workers", rt.handleListCloudflareWorkers)))
	// Lists a script's deployments, newest first, at most 50.
	mux.HandleFunc("GET /api/v1/cloudflare/workers/{name}/deployments", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareWorkersScope, rt.hubRead("workers", rt.handleListCloudflareWorkerDeployments)))
	// Rolls a script back to an earlier deployment; always critical and needs step-up, answers 409 already_active or 404 deployment_not_found.
	mux.HandleFunc("POST /api/v1/cloudflare/workers/{name}/rollback", rt.requireCloudflareAccess(store.CloudflareActionWorkersWrite, cloudflareWorkersScope, rt.hubWrite(hubInvWorkers, rt.handleRollbackCloudflareWorker)))
	// Lists a Pages project's deployments, newest first, at most 50; env filters to production or preview.
	mux.HandleFunc("GET /api/v1/cloudflare/pages/{project}/deployments", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareWorkersScope, rt.hubRead("workers", rt.handleListCloudflarePagesDeployments)))
	// Rolls a Pages project back to an earlier production deployment; always critical and needs step-up, answers 409 already_active or 404 deployment_not_found.
	mux.HandleFunc("POST /api/v1/cloudflare/pages/{project}/rollback", rt.requireCloudflareAccess(store.CloudflareActionWorkersWrite, cloudflareWorkersScope, rt.hubWrite(hubInvWorkers, rt.handleRollbackCloudflarePages)))
}
