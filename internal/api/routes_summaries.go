package api

import "net/http"

// registerSummaryRoutes wires the small read-only fleet summaries for dashboard
// widgets. They are not tenant routes, so members of other orgs get no access.
func (rt *Router) registerSummaryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/backups/summary", rt.requireAbility(AbilityRead, rt.handleBackupsSummary))
	mux.HandleFunc("GET /api/v1/security/summary", rt.requireAbility(AbilityRead, rt.handleSecuritySummary))
	mux.HandleFunc("GET /api/v1/slo/summary", rt.requireAbility(AbilityRead, rt.handleSLOSummary))
	mux.HandleFunc("GET /api/v1/cloud/summary", rt.requireAbility(AbilityRead, rt.handleCloudSummary))
	mux.HandleFunc("GET /api/v1/security/findings", rt.requireAbility(AbilityRead, rt.handleSecurityFindings))
	mux.HandleFunc("GET /api/v1/security/certificates/expiring", rt.requireAbility(AbilityRead, rt.handleExpiringCertificates))
	mux.HandleFunc("GET /api/v1/backups/fleet", rt.requireAbility(AbilityRead, rt.handleBackupsFleet))
}
