package api

import "net/http"

// registerTrafficRoutes wires the domains, DNS and proxy health surface.
func (rt *Router) registerTrafficRoutes(mux *http.ServeMux) {
	// Counts for the sidebar attention badge and the domains health strip,
	// from stored state and the last known DNS checks only.
	mux.HandleFunc("GET /api/v1/traffic/summary", rt.requireAbility(AbilityRead, rt.handleTrafficSummary))
	// Domain doctor: ordered DNS, CAA, port, TLS, HTTP, redirect and HSTS
	// checks with one fix each. Read tier: it only reads and probes, and it
	// connects only when the domain resolves to this server.
	mux.HandleFunc("POST /api/v1/apps/{name}/domains/{domain}/doctor", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleDomainDoctor))
	// Guided public certificate: preflight, request, progress. Request is root tier.
	mux.HandleFunc("GET /api/v1/domains/{domain}/cert/preflight", rt.requireAbility(AbilityRead, rt.handleCertPreflight))
	mux.HandleFunc("GET /api/v1/domains/{domain}/cert/status", rt.requireAbility(AbilityRead, rt.handleCertStatus))
	mux.HandleFunc("POST /api/v1/domains/{domain}/cert", rt.requireAbility(AbilityRoot, rt.handleGetCert))
	// Test before you switch: the move-a-domain checklist, and the DNS-01
	// certificate request that runs before DNS points here. The probe dials only this server.
	mux.HandleFunc("GET /api/v1/domains/{domain}/cutover", rt.requireAbility(AbilityRead, rt.handleDomainCutover))
	// Read-only verifier for a domain that already moved: DNS, proxy, redirect, certificate, HSTS, response, www/apex.
	mux.HandleFunc("GET /api/v1/domains/{domain}/verify", rt.requireAbility(AbilityRead, rt.handleDomainCutoverVerify))
	mux.HandleFunc("POST /api/v1/domains/{domain}/cutover/certificate", rt.requireAbility(AbilityRoot, rt.handleCutoverCertificate))
	mux.HandleFunc("DELETE /api/v1/domains/{domain}/cutover/certificate", rt.requireAbility(AbilityRoot, rt.handleCutoverCertificateRevert))
	// Same doctor addressed by domain alone, as one JSON report or a
	// stream of checks; the owning app is looked up and visibility enforced.
	// DNS preflight addressed by domain alone: resolves through the safe resolver and compares with this server's addresses.
	mux.HandleFunc("GET /api/v1/domains/{domain}/dns-check", rt.requireAbility(AbilityRead, rt.handleDomainDNSCheck))
	mux.HandleFunc("POST /api/v1/domains/{domain}/dns-check", rt.requireAbility(AbilityRead, rt.handleDomainDNSCheck))
	mux.HandleFunc("POST /api/v1/domains/{domain}/diagnose", rt.requireAbility(AbilityRead, rt.handleDomainDiagnose))
	mux.HandleFunc("GET /api/v1/domains/{domain}/diagnose/stream", rt.requireAbility(AbilityRead, rt.withStreamReauth(domainDiagnoseResource, rt.handleDomainDiagnoseStream)))
	// One domain's activity timeline: audit rows plus certificate failures,
	// cursor paginated by ?before. Visible to callers who can see its app.
	// TLS 1.0 to 1.3 handshakes against the served domain.
	// Protocol versions, chain and days left for every domain the caller owns.
	mux.HandleFunc("GET /api/v1/domains/tls-report", rt.requireAbility(AbilityRead, rt.handleDomainTLSReport))
	mux.HandleFunc("GET /api/v1/domains/{domain}/tls-check", rt.requireAbility(AbilityRead, rt.handleDomainTLSCheck))
	mux.HandleFunc("GET /api/v1/domains/{domain}/activity", rt.requireAbility(AbilityRead, rt.handleDomainActivity))
	// Go live checklist: app, port, firewall, DNS, certificate and HTTPS in one
	// ordered report, a stream that refreshes it, and stored-state badges.
	// Fixes apply through the existing root routes (fixes, cert, dns-records).
	mux.HandleFunc("GET /api/v1/apps/{name}/go-live/checklist", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGoLiveChecklist))
	mux.HandleFunc("GET /api/v1/apps/{name}/go-live/stream", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.withStreamReauth(appResourceFromPath, rt.handleGoLiveChecklistStream)))
	mux.HandleFunc("GET /api/v1/go-live/status", rt.requireAbility(AbilityRead, rt.handleLiveBadges))
}
