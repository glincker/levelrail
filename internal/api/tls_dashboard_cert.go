package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditActionTLSLibraryDashboard           = "tls_library.dashboard"
	auditActionTLSLibraryDashboardRolledBack = "tls_library.dashboard_rolled_back"
	auditActionTLSLibraryDashboardPending    = "tls_library.dashboard_pending"
	errCodeTLSDashboardCheckFailed           = "tls_dashboard_check_failed"

	dashboardSourceAutomatic  = "automatic"
	dashboardSourceOwn        = "own_certificate"
	dashboardSourceAppUpload  = "app_upload"
	dashboardSourceInternalCA = "internal_ca"

	// dashboardDefaultLabel names the dashboard under a wildcard when no current host hints a better one.
	dashboardDefaultLabel = "levelrail"
)

// tlsDashboardMu serializes dashboard certificate switches, check and rollback included.
var tlsDashboardMu sync.Mutex

// tlsDashboardCertRequest serves one library certificate on the dashboard host.
type tlsDashboardCertRequest struct {
	Domain    string `json:"domain,omitempty"`
	DryRun    bool   `json:"dry_run,omitempty"`
	SwapCheck *bool  `json:"swap_check,omitempty"`
}

type tlsDashboardCertResponse struct {
	Domain         string              `json:"domain"`
	PreviousDomain string              `json:"previous_domain,omitempty"`
	CertID         string              `json:"cert_id"`
	CertName       string              `json:"cert_name"`
	DryRun         bool                `json:"dry_run,omitempty"`
	SwapCheck      []tlsSwapHostResult `json:"swap_check,omitempty"`
	SwapWarning    string              `json:"swap_warning,omitempty"`
}

type tlsDashboardCertFailedResponse struct {
	Error      string              `json:"error"`
	Code       string              `json:"code"`
	RolledBack bool                `json:"rolled_back"`
	Domain     string              `json:"domain"`
	SwapCheck  []tlsSwapHostResult `json:"swap_check"`
}

// dashboardCertSuggestion is a library certificate that could serve the dashboard with one click.
type dashboardCertSuggestion struct {
	CertID   string `json:"cert_id"`
	CertName string `json:"cert_name"`
	Domain   string `json:"domain"`
}

// dashboardDomainFor picks the dashboard host a certificate should serve: a
// current host it already covers, else its first exact name, else a name under its wildcard.
func dashboardDomainFor(sans []string, current ...string) string {
	// ref: f62f4c013fff
	cert := []ingress.LibraryCert{{ID: "c", SANs: sans}}
	label := ""
	for _, h := range current {
		h = tlsLibraryHostName(h)
		if h == "" {
			continue
		}
		if _, ok := ingress.SelectLibraryCert(h, false, cert); ok {
			return h
		}
		if label == "" {
			label, _, _ = strings.Cut(h, ".")
		}
	}
	for _, s := range sans {
		if !strings.HasPrefix(s, "*.") && ingress.PrimaryDomainAllowed(s) {
			return strings.ToLower(s)
		}
	}
	if label == "" || strings.ContainsAny(label, "*:[") {
		label = dashboardDefaultLabel
	}
	for _, s := range sans {
		if base, ok := strings.CutPrefix(s, "*."); ok && ingress.PrimaryDomainAllowed(base) {
			return label + "." + strings.ToLower(base)
		}
	}
	return ""
}

// suggestDashboardDomain is the one-click suggestion: a covered current host,
// else a name under the most specific wildcard, so an apex stays free for apps.
func suggestDashboardDomain(sans []string, current ...string) string {
	cert := []ingress.LibraryCert{{ID: "c", SANs: sans}}
	label := ""
	for _, h := range current {
		if h = tlsLibraryHostName(h); h == "" {
			continue
		}
		if _, ok := ingress.SelectLibraryCert(h, false, cert); ok {
			return h
		}
		if label == "" {
			label, _, _ = strings.Cut(h, ".")
		}
	}
	if label == "" || strings.ContainsAny(label, "*:[") {
		label = dashboardDefaultLabel
	}
	best := ""
	for _, s := range sans {
		if base, ok := strings.CutPrefix(strings.ToLower(s), "*."); ok && ingress.PrimaryDomainAllowed(base) && strings.Count(base, ".") >= strings.Count(best, ".") {
			best = label + "." + base
		}
	}
	if best != "" {
		return best
	}
	return dashboardDomainFor(sans, current...)
}

// handleUseTLSLibraryForDashboard handles POST /api/v1/tls/library/{id}/dashboard.
func (rt *Router) handleUseTLSLibraryForDashboard(w http.ResponseWriter, r *http.Request) {
	rt.auditedTLSLibrary(auditActionTLSLibraryDashboard, rt.useTLSLibraryForDashboard)(w, r)
}

func (rt *Router) useTLSLibraryForDashboard(w http.ResponseWriter, r *http.Request, info *tlsLibraryAuditInfo) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return
	}
	var req tlsDashboardCertRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	ctx := r.Context()
	c, found, err := s.GetTLSLibraryCert(ctx, r.PathValue("id"))
	if err != nil {
		rt.internalError(w, "api: dashboard certificate: load", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "certificate not found")
		return
	}
	info.cert, info.dryRun = c, req.DryRun
	if c.Status != store.TLSLibraryStatusActive || !c.Active.NotAfter.After(time.Now()) {
		writeError(w, http.StatusConflict, "this certificate is not active or has expired, so it cannot serve the dashboard")
		return
	}
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyTLSLibraryEnabled) || rt.domainTLSCertSecrets == nil {
		writeError(w, http.StatusConflict, "own certificates are turned off on this server (tls.library.enabled)")
		return
	}
	// Held through the check or rollback so two switches never interleave.
	tlsDashboardMu.Lock()
	defer tlsDashboardMu.Unlock()
	cur, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		rt.internalError(w, "api: dashboard certificate: settings", err)
		return
	}
	if cur.TLSTerminatedUpstream {
		writeError(w, http.StatusConflict, "HTTPS is handled by your proxy: turn off tls_terminated_upstream to serve your own certificate here")
		return
	}
	domain := tlsLibraryHostName(req.Domain)
	if domain == "" {
		domain = dashboardDomainFor(c.Active.SANs, cur.PrimaryDomain, rt.dashboardURLHost(ctx))
	}
	if code, msg := rt.dashboardCertProblem(ctx, s, c, domain, cur.PrimaryDomain); code != 0 {
		writeError(w, code, msg)
		return
	}
	out := tlsDashboardCertResponse{Domain: domain, PreviousDomain: cur.PrimaryDomain, CertID: c.ID, CertName: c.Name, DryRun: req.DryRun}
	if req.DryRun {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if domain != cur.PrimaryDomain {
		// Recorded before the write, so the attempt is audited even if the process stops mid switch.
		rt.auditTLSLibrary(r, &tlsLibraryAuditInfo{action: auditActionTLSLibraryDashboardPending, cert: c}, http.StatusAccepted)
		next := cur
		next.PrimaryDomain = domain
		if err := rt.ingressSettings.UpdateIngressSettings(ctx, next); err != nil {
			rt.internalError(w, "api: dashboard certificate: save", err)
			return
		}
		rt.statusHost.invalidate()
		rt.nudgeReconciler()
	}
	hosts, warning, ok := rt.checkDashboardCertOrRollBack(w, r, req.SwapCheck, cur, domain, c)
	if !ok {
		return
	}
	out.SwapCheck, out.SwapWarning = hosts, warning
	writeJSON(w, http.StatusOK, out)
}

// dashboardCertProblem returns a status and message when c cannot serve domain as the dashboard host.
func (rt *Router) dashboardCertProblem(ctx context.Context, s tlsLibraryStore, c store.TLSLibraryCert, domain, current string) (int, string) {
	if domain == "" {
		return http.StatusBadRequest, "domain is required: name the dashboard host this certificate should serve"
	}
	if validateHostname(domain) != nil || !ingress.PrimaryDomainAllowed(domain) {
		return http.StatusBadRequest, "domain " + domain + " is not a host name the dashboard can use, for example levelrail.corp.example"
	}
	if domain != current && rt.localNameRefused(ctx, domain) {
		return http.StatusBadRequest, localNameRefusedMessage(domain)
	}
	if _, ok := ingress.SelectLibraryCert(domain, false, []ingress.LibraryCert{{ID: c.ID, SANs: c.Active.SANs}}); !ok {
		return http.StatusUnprocessableEntity, "certificate " + c.Name + " covers " + strings.Join(c.Active.SANs, ", ") + " but not " + domain
	}
	lib, err := rt.tlsLibraryMatchable(ctx, s)
	if err != nil {
		return http.StatusInternalServerError, "own certificates could not be listed"
	}
	_, perApp, err := rt.tlsLibraryHosts(ctx)
	if err != nil {
		return http.StatusInternalServerError, "routed hosts could not be listed"
	}
	if perApp[domain] {
		return http.StatusConflict, domain + " has its own uploaded certificate, which always wins: remove it first"
	}
	if win, ok := ingress.SelectLibraryCert(domain, false, lib); ok && win.ID != c.ID {
		return http.StatusConflict, "certificate " + win.Name + " serves " + domain + " first (an exact name beats a wildcard, then the later expiry wins)"
	}
	if domain != current {
		owner, err := rt.primaryDomainOwner(ctx, domain)
		if err != nil {
			return http.StatusInternalServerError, "the domain owner could not be checked"
		}
		if owner != "" {
			return http.StatusConflict, (&store.ErrDomainTaken{Domain: domain, Owner: owner}).Error()
		}
	}
	return 0, ""
}

// checkDashboardCertOrRollBack confirms the dashboard host serves c with a real
// handshake. On failure it restores the previous host, answers 502 and returns false.
func (rt *Router) checkDashboardCertOrRollBack(w http.ResponseWriter, r *http.Request, want *bool,
	prev store.IngressSettings, domain string, c store.TLSLibraryCert) ([]tlsSwapHostResult, string, bool) {
	if want != nil && !*want {
		return nil, "the handshake check was skipped, so nothing confirms the dashboard serves this certificate", true
	}
	if rt.doctorHTTPSPort == 0 {
		return nil, "the handshake check was skipped: this server does not know its ingress HTTPS port", true
	}
	// A client that hangs up must not look like a failed certificate.
	ctx := context.WithoutCancel(r.Context())
	hosts := rt.verifyTLSSwap(ctx, []string{domain}, c.Active.Fingerprint)
	if len(hosts) == 1 && hosts[0].OK {
		return hosts, "", true
	}
	out := tlsDashboardCertFailedResponse{Code: errCodeTLSDashboardCheckFailed, Domain: domain, SwapCheck: hosts}
	outcome := "the dashboard host was already " + domain + ", so nothing changed"
	if prev.PrimaryDomain != domain {
		out.Domain = domain
		outcome = "restoring the previous dashboard host failed, so " + domain + " stays"
		if err := rt.restoreDashboardHost(ctx, prev.PrimaryDomain, domain); err == nil {
			out.RolledBack, out.Domain = true, prev.PrimaryDomain
			outcome = "the previous dashboard host was restored"
			if prev.PrimaryDomain == "" {
				outcome = "the dashboard host was cleared again"
			}
			rt.auditTLSLibrary(r, &tlsLibraryAuditInfo{action: auditActionTLSLibraryDashboardRolledBack, cert: c}, http.StatusBadGateway)
		} else {
			rt.logger.Error("api: restore dashboard host failed", slog.String("error", err.Error()), slog.String("cert_id", c.ID))
		}
	}
	detail := ""
	if len(hosts) > 0 {
		detail = " (" + hosts[0].Detail + ")"
	}
	out.Error = "the handshake check failed for " + domain + detail + ": " + outcome
	writeJSON(w, http.StatusBadGateway, out)
	return hosts, "", false
}

// restoreDashboardHost puts back previous only while the host is still the one this request set.
func (rt *Router) restoreDashboardHost(ctx context.Context, previous, set string) error {
	cur, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return err
	}
	if cur.PrimaryDomain != set {
		return errors.New("the dashboard host changed meanwhile")
	}
	cur.PrimaryDomain = previous
	if err := rt.ingressSettings.UpdateIngressSettings(ctx, cur); err != nil {
		return err
	}
	rt.statusHost.invalidate()
	rt.nudgeReconciler()
	return nil
}

// dashboardCertView reports which certificate source serves the dashboard host
// and, when none of the library does, one that could. Best effort.
func (rt *Router) dashboardCertView(ctx context.Context, s store.IngressSettings, dashboardURL string) (source string, own *dashboardCertSuggestion, suggest *dashboardCertSuggestion) {
	domain := tlsLibraryHostName(s.PrimaryDomain)
	lib := []ingress.LibraryCert{}
	perApp := map[string]bool{}
	if ls, ok := rt.domainTLSCert.(tlsLibraryStore); ok {
		if got, err := rt.tlsLibraryMatchable(ctx, ls); err == nil {
			lib = got
		}
		if _, p, err := rt.tlsLibraryHosts(ctx); err == nil {
			perApp = p
		}
	}
	if domain != "" {
		switch c, ok := ingress.SelectLibraryCert(domain, perApp[domain], lib); {
		case perApp[domain]:
			source = dashboardSourceAppUpload
		case ok:
			return dashboardSourceOwn, &dashboardCertSuggestion{CertID: c.ID, CertName: c.Name, Domain: domain}, nil
		case !s.EffectiveACMEEnabled() || !ingress.ACMEIssuable(domain, rt.internalSuffixes(ctx)...):
			source = dashboardSourceInternalCA
		default:
			source = dashboardSourceAutomatic
		}
	}
	for _, c := range lib {
		d := suggestDashboardDomain(c.SANs, domain, urlHost(dashboardURL))
		if d == "" || perApp[d] {
			continue
		}
		if win, ok := ingress.SelectLibraryCert(d, false, lib); ok && win.ID == c.ID {
			return source, nil, &dashboardCertSuggestion{CertID: c.ID, CertName: c.Name, Domain: d}
		}
	}
	return source, nil, nil
}
