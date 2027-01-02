package api

import "net/http"

func (rt *Router) registerAlertNoiseRoutes(mux *http.ServeMux) {
	rt.registerOnCallRoutes(mux)
	rt.registerDeployFreezeRoutes(mux)
	rt.registerCloudflareHubRoutes(mux)
	rt.registerObsExplainRoutes(mux)
	rt.registerAlertRoutingRoutes(mux)
	rt.registerActionLinkRoutes(mux)
	mux.HandleFunc("GET /api/v1/alert-silences", rt.requireAbility(AbilityRead, rt.handleListAlertSilences))
	// Counts what a silence would cover and says if the caller may create it.
	mux.HandleFunc("GET /api/v1/alert-silences/preview", rt.requireAbility(AbilityRead, rt.handlePreviewAlertSilence))
	mux.HandleFunc("POST /api/v1/alert-silences", rt.requireAbility(AbilityWrite, rt.handleCreateAlertSilence))
	mux.HandleFunc("DELETE /api/v1/alert-silences/{id}", rt.requireAbility(AbilityWrite, rt.handleExpireAlertSilence))
	mux.HandleFunc("GET /api/v1/alert-maintenance-windows", rt.requireAbility(AbilityRead, rt.handleListMaintenanceWindows))
	mux.HandleFunc("POST /api/v1/alert-maintenance-windows", rt.requireAbility(AbilityWrite, rt.handleCreateMaintenanceWindow))
	mux.HandleFunc("PUT /api/v1/alert-maintenance-windows/{id}", rt.requireAbility(AbilityWrite, rt.handleUpdateMaintenanceWindow))
	mux.HandleFunc("DELETE /api/v1/alert-maintenance-windows/{id}", rt.requireAbility(AbilityWrite, rt.handleDeleteMaintenanceWindow))
	mux.HandleFunc("GET /api/v1/alert-history", rt.requireAbility(AbilityRead, rt.handleListAlertHistory))
	mux.HandleFunc("POST /api/v1/apps/{name}/alerts/{id}/test", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleTestAlertRule))
	mux.HandleFunc("POST /api/v1/apps/{name}/alerts/{id}/silence", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSilenceAlertRule))
	// Tests another limit for one rule on past data. Changes nothing.
	mux.HandleFunc("GET /api/v1/apps/{name}/alerts/{id}/backtest", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleBacktestAlertRule))
	// Lists alert rules that are noisy, always muted, without data or without a channel, with a safer limit where one was found.
	mux.HandleFunc("GET /api/v1/alert-history/tuning", rt.requireAbility(AbilityRead, rt.handleListAlertTuning))
	// Applies chosen tuning rows, each only while the rule still has the limit that was shown.
	mux.HandleFunc("POST /api/v1/alert-history/tuning/apply", rt.requireAbility(AbilityWrite, rt.handleApplyAlertTuning))
	mux.HandleFunc("GET /api/v1/apps/{name}/alert-history", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppAlertHistory))
	mux.HandleFunc("GET /api/v1/alert-defaults", rt.requireAbility(AbilityRead, rt.handleListDefaultAlerts))
	// Restores every default alert. Default alerts cover every app and server, so changing them needs root.
	mux.HandleFunc("POST /api/v1/alert-defaults/reset", rt.requireAbility(AbilityRoot, rt.handleResetDefaultAlerts))
	mux.HandleFunc("GET /api/v1/alert-defaults/cert-expiry/email", rt.requireAbility(AbilityRead, rt.handleGetCertExpiryEmail))
	mux.HandleFunc("PUT /api/v1/alert-defaults/cert-expiry/email", rt.requireAbility(AbilityRoot, rt.handleSetCertExpiryEmail))
	mux.HandleFunc("GET /api/v1/alert-defaults/settings", rt.requireAbility(AbilityRead, rt.handleGetAlertDefaultsSettings))
	mux.HandleFunc("PUT /api/v1/alert-defaults/settings", rt.requireAbility(AbilityRoot, rt.handlePutAlertDefaultsSettings))
	mux.HandleFunc("GET /api/v1/alert-defaults/digest-preview", rt.requireAbility(AbilityRead, rt.handleAlertDigestPreview))
	mux.HandleFunc("PUT /api/v1/alert-defaults/{id}", rt.requireAbility(AbilityRoot, rt.handleSetDefaultAlertEnabled))
	mux.HandleFunc("GET /api/v1/inbox", rt.requireAbility(AbilityRead, rt.handleListInbox))
	mux.HandleFunc("GET /api/v1/inbox/unread-count", rt.requireAbility(AbilityRead, rt.handleInboxUnreadCount))
	mux.HandleFunc("POST /api/v1/inbox/read", rt.requireAbility(AbilityWrite, rt.handleInboxMarkRead))
	mux.HandleFunc("GET /api/v1/inbox/state", rt.requireAbility(AbilityRead, rt.handleInboxState))
	mux.HandleFunc("POST /api/v1/inbox/archive", rt.requireAbility(AbilityWrite, rt.handleInboxArchive))
	mux.HandleFunc("POST /api/v1/inbox/delete", rt.requireAbility(AbilityWrite, rt.handleInboxDelete))
	mux.HandleFunc("POST /api/v1/inbox/clear", rt.requireAbility(AbilityWrite, rt.handleInboxClear))
	mux.HandleFunc("GET /api/v1/inbox/preferences", rt.requireAbility(AbilityRead, rt.handleGetInboxPrefs))
	mux.HandleFunc("PUT /api/v1/inbox/preferences", rt.requireAbility(AbilityWrite, rt.handlePutInboxPrefs))
}

func (rt *Router) registerAlertRoutingRoutes(mux *http.ServeMux) {
	// Uptime, deploys, restarts, alerts and restore proofs of each readable app.
	mux.HandleFunc("GET /api/v1/reliability-report", rt.requireAbility(AbilityRead, rt.handleReliabilityReport))
	// Which failures of each readable app and database reach someone.
	mux.HandleFunc("GET /api/v1/alert-coverage", rt.requireAbility(AbilityRead, rt.handleAlertCoverage))
	mux.HandleFunc("GET /api/v1/alert-routes", rt.requireAbility(AbilityRead, rt.handleListAlertRoutes))
	mux.HandleFunc("POST /api/v1/alert-routes", rt.requireAbility(AbilityWrite, rt.handleCreateAlertRoute))
	mux.HandleFunc("GET /api/v1/alert-routes/preview", rt.requireAbility(AbilityRead, rt.handlePreviewAlertRoutes))
	mux.HandleFunc("PUT /api/v1/alert-routes/{id}", rt.requireAbility(AbilityWrite, rt.handleUpdateAlertRoute))
	mux.HandleFunc("DELETE /api/v1/alert-routes/{id}", rt.requireAbility(AbilityWrite, rt.handleDeleteAlertRoute))
}
