package api

import "net/http"

func (rt *Router) registerStatusPageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /public/status", rt.handlePublicStatusHTML)
	mux.HandleFunc("GET /api/v1/apps/{name}/status-page", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppStatusPage))
	mux.HandleFunc("PUT /api/v1/apps/{name}/status-page", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppStatusPage))
	mux.HandleFunc("GET /public/status.json", rt.handlePublicStatusJSON)
	mux.HandleFunc("GET /public/status.rss", rt.handlePublicStatusRSS)
	mux.HandleFunc("GET /public/status.atom", rt.handlePublicStatusAtom)
	mux.HandleFunc("GET /public/status/history", rt.handlePublicStatusHistory)
	mux.HandleFunc("GET /public/status/incidents/{id}", rt.handlePublicStatusIncident)
	mux.HandleFunc("GET /public/status/badge.svg", rt.handlePublicStatusBadge)

	// The public HTML view of one status sub-page.
	mux.HandleFunc("GET /public/status/p/{slug}", rt.statusSubPageHandler("html"))
	// The status sub-page as JSON.
	mux.HandleFunc("GET /public/status/p/{slug}/status.json", rt.statusSubPageHandler("json"))
	// The status sub-page incidents as an RSS feed.
	mux.HandleFunc("GET /public/status/p/{slug}/status.rss", rt.statusSubPageHandler("rss"))
	// The status sub-page incidents as an Atom feed.
	mux.HandleFunc("GET /public/status/p/{slug}/status.atom", rt.statusSubPageHandler("atom"))
	// The incident history of one status sub-page.
	mux.HandleFunc("GET /public/status/p/{slug}/history", rt.statusSubPageHandler("history"))
	// One incident on a status sub-page.
	mux.HandleFunc("GET /public/status/p/{slug}/incidents/{id}", rt.statusSubPageHandler("incident"))
	// The status badge of one status sub-page.
	mux.HandleFunc("GET /public/status/p/{slug}/badge.svg", rt.statusSubPageHandler("badge"))

	mux.HandleFunc("POST /public/status/subscribe", rt.handlePublicStatusSubscribe)
	mux.HandleFunc("GET /public/status/subscribe/confirm", rt.handlePublicStatusConfirm)
	mux.HandleFunc("POST /public/status/subscribe/confirm", rt.handlePublicStatusConfirm)

	mux.HandleFunc("GET /api/v1/status-page", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleGetStatusPage))
	mux.HandleFunc("PUT /api/v1/status-page", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handlePutStatusPage))
	// List status sub-pages.
	mux.HandleFunc("GET /api/v1/status-page/pages", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleListStatusPages))
	// Create a status sub-page.
	mux.HandleFunc("POST /api/v1/status-page/pages", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleCreateStatusPage))
	// Update a status sub-page.
	mux.HandleFunc("PUT /api/v1/status-page/pages/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleUpdateStatusPage))
	// Delete a status sub-page.
	mux.HandleFunc("DELETE /api/v1/status-page/pages/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleDeleteStatusPage))
	// Replace the components shown on a status sub-page.
	mux.HandleFunc("PUT /api/v1/status-page/pages/{id}/components", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleSetStatusPageComponents))
	mux.HandleFunc("GET /api/v1/status-page/domain", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleGetStatusPageDomain))
	// DNS records and certificate removal use instance credentials, so both need root.
	mux.HandleFunc("POST /api/v1/status-page/domain/dns", rt.requireAbilityForResource(AbilityRoot, statusPageResource, rt.handleStatusPageDomainDNS))
	mux.HandleFunc("POST /api/v1/status-page/domain/cert/renew", rt.requireAbilityForResource(AbilityRoot, statusPageResource, rt.handleRenewStatusPageCert))
	mux.HandleFunc("GET /api/v1/status-page/preview", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleStatusPagePreview))
	mux.HandleFunc("GET /api/v1/status-page/uptime-report", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleStatusUptimeReport))
	mux.HandleFunc("GET /api/v1/status-page/components", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleListStatusComponents))
	mux.HandleFunc("POST /api/v1/status-page/components", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleCreateStatusComponent))
	mux.HandleFunc("PUT /api/v1/status-page/components/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleUpdateStatusComponent))
	mux.HandleFunc("DELETE /api/v1/status-page/components/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleDeleteStatusComponent))
	mux.HandleFunc("GET /api/v1/status-page/groups", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleListStatusGroups))
	mux.HandleFunc("POST /api/v1/status-page/groups", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleCreateStatusGroup))
	mux.HandleFunc("PUT /api/v1/status-page/groups/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleUpdateStatusGroup))
	mux.HandleFunc("DELETE /api/v1/status-page/groups/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleDeleteStatusGroup))
	mux.HandleFunc("GET /api/v1/status-page/incidents", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleListStatusIncidents))
	mux.HandleFunc("POST /api/v1/status-page/incidents", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleCreateStatusIncident))
	mux.HandleFunc("POST /api/v1/status-page/incidents/{id}/updates", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handlePostStatusIncidentUpdate))
	mux.HandleFunc("DELETE /api/v1/status-page/incidents/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleDeleteStatusIncident))
	mux.HandleFunc("GET /api/v1/status-page/incident-templates", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleListStatusTemplates))
	mux.HandleFunc("POST /api/v1/status-page/incident-templates", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleCreateStatusTemplate))
	mux.HandleFunc("PUT /api/v1/status-page/incident-templates/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleUpdateStatusTemplate))
	mux.HandleFunc("DELETE /api/v1/status-page/incident-templates/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleDeleteStatusTemplate))
	mux.HandleFunc("GET /api/v1/status-page/webhooks", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleListStatusWebhooks))
	mux.HandleFunc("POST /api/v1/status-page/webhooks", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleCreateStatusWebhook))
	mux.HandleFunc("DELETE /api/v1/status-page/webhooks/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleDeleteStatusWebhook))
	mux.HandleFunc("POST /api/v1/status-page/webhooks/{id}/rotate", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleRotateStatusWebhook))
	mux.HandleFunc("POST /api/v1/status-page/webhooks/{id}/pause", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handlePauseStatusWebhook))
	mux.HandleFunc("POST /api/v1/status-page/webhooks/{id}/resume", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleResumeStatusWebhook))
	mux.HandleFunc("POST /api/v1/status-page/webhooks/{id}/test", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleTestStatusWebhook))
	mux.HandleFunc("GET /api/v1/status-page/webhooks/{id}/deliveries", rt.requireAbilityForResource(AbilityRead, statusPageResource, rt.handleListStatusWebhookDeliveries))
	mux.HandleFunc("GET /api/v1/status-page/subscribers", rt.requireAbilityForResource(AbilityReadSensitive, statusPageResource, rt.handleListStatusSubscribers))
	mux.HandleFunc("GET /api/v1/status-page/subscribers/export", rt.requireAbilityForResource(AbilityReadSensitive, statusPageResource, rt.handleExportStatusSubscribers))
	mux.HandleFunc("DELETE /api/v1/status-page/subscribers/{id}", rt.requireAbilityForResource(AbilityWrite, statusPageResource, rt.handleDeleteStatusSubscriber))
}
