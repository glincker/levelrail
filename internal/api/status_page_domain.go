package api

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/domaindoctor"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

const (
	statusRouteUnset    = "unset"
	statusRouteOff      = "off"
	statusRouteOK       = "ok"
	statusRouteConflict = "conflict"

	statusHTTPOK      = "ok"
	statusHTTPFailed  = "failed"
	statusHTTPSkipped = "skipped"
)

type statusDomainResource struct {
	Host    string               `json:"host"`
	Enabled bool                 `json:"enabled"`
	Ready   bool                 `json:"ready"`
	URL     string               `json:"url,omitempty"`
	Route   statusDomainRoute    `json:"route"`
	DNS     *statusDomainDNS     `json:"dns,omitempty"`
	TLS     *statusDomainTLS     `json:"certificate,omitempty"`
	HTTP    *statusDomainHTTPRes `json:"http,omitempty"`
}

type statusDomainRoute struct {
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
}

type statusDomainDNS struct {
	// Status is connected, propagating, resolves_elsewhere, not_resolving or unconfigured.
	Status   string   `json:"status"`
	Resolved []string `json:"resolved,omitempty"`
	// Record is the exact record to add at the DNS host.
	Record *dnsRecordResource `json:"record,omitempty"`
	// WildcardCovered is true when a wildcard record already answers for this name.
	WildcardCovered bool   `json:"wildcard_covered"`
	WildcardName    string `json:"wildcard_name,omitempty"`
	Provider        string `json:"provider,omitempty"`
	Zone            string `json:"zone,omitempty"`
	CanApply        bool   `json:"can_apply"`
	Message         string `json:"message,omitempty"`
}

type statusDomainWildcardCert struct {
	Domain   string    `json:"domain"`
	NotAfter time.Time `json:"not_after"`
	// Used is true when the ingress manages this wildcard, so it also serves the status host.
	Used bool   `json:"used"`
	Note string `json:"note"`
}

const statusCertUpstream = "upstream"

type statusDomainTLS struct {
	// State is off, upstream, pending, issued or failed.
	State       string     `json:"state"`
	Issuer      string     `json:"issuer,omitempty"`
	NotAfter    *time.Time `json:"not_after,omitempty"`
	DaysLeft    *int       `json:"days_left,omitempty"`
	Error       string     `json:"error,omitempty"`
	Explanation string     `json:"explanation,omitempty"`
	Hint        string     `json:"hint,omitempty"`
	Uploaded    bool       `json:"uploaded"`
	Renewable   bool       `json:"renewable"`
	// NextSafeAt is set while another attempt would hit the CA rate limit.
	NextSafeAt *time.Time                `json:"next_safe_at,omitempty"`
	Wildcard   *statusDomainWildcardCert `json:"wildcard,omitempty"`
}

type statusDomainHTTPRes struct {
	State      string `json:"state"`
	StatusCode int    `json:"status_code,omitempty"`
	Message    string `json:"message,omitempty"`
}

func (rt *Router) statusPageSettingsForDomain(w http.ResponseWriter, r *http.Request) (store.StatusPageSettings, bool) {
	// ref: 831d98d6e789
	if !rt.statusPageReady(w) {
		return store.StatusPageSettings{}, false
	}
	s, err := rt.statusPage.GetStatusPageSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: status page domain: read settings failed", err)
		return store.StatusPageSettings{}, false
	}
	s.CustomDomain = comparableHost(s.CustomDomain)
	return s, true
}

// statusRoute reports whether the ingress can route host to the status page.
func (rt *Router) statusRoute(r *http.Request, s store.StatusPageSettings) (statusDomainRoute, error) {
	if s.CustomDomain == "" {
		return statusDomainRoute{State: statusRouteUnset, Message: "no custom domain is set"}, nil
	}
	// A wildcard above the host is fine here: the exact status route is matched first.
	owner, err := rt.statusDomainConflict(r, s.CustomDomain, false)
	if err != nil {
		return statusDomainRoute{}, err
	}
	switch {
	case owner != "":
		return statusDomainRoute{State: statusRouteConflict, Message: statusDomainConflictMessage(s.CustomDomain, owner)}, nil
	case !s.Enabled:
		return statusDomainRoute{State: statusRouteOff, Message: "the status page is not published, so the host is not routed yet"}, nil
	}
	return statusDomainRoute{State: statusRouteOK}, nil
}

func (rt *Router) statusDNS(r *http.Request, host string, refresh bool) (*statusDomainDNS, domainCheckResponse, error) {
	ctx := r.Context()
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return nil, domainCheckResponse{}, fmt.Errorf("get ingress settings: %w", err)
	}
	expectedHost, inferred := advertisedHost(r, rt.advertisedPublicHost(ctx))
	check := rt.runDomainCheckOpts(ctx, host, expectedHost, inferred, refresh)
	out := &statusDomainDNS{Status: check.Status, Resolved: check.ResolvedHosts}
	if typ, val, err := rt.serverDNSTarget(ctx, settings); err != nil {
		out.Message = err.Error()
	} else {
		ttl := settings.DNSTTLSeconds
		if ttl <= 0 {
			ttl = int(dnsAutoTTLDefault.Seconds())
		}
		out.Record = &dnsRecordResource{Name: host, Type: typ, Value: strings.TrimSuffix(val, "."), TTLSeconds: ttl}
	}
	if _, parent, ok := strings.Cut(host, "."); ok && strings.Contains(parent, ".") {
		lookupCtx, cancel := context.WithTimeout(ctx, domainCheckLookupTimeout)
		defer cancel()
		got, err := rt.lookupHost(lookupCtx, wildcardProbeHost("*."+parent))
		expected := append(slices.Clone(check.ExpectedIPv4), check.ExpectedIPv6...)
		if err == nil && hostsOverlap(got, expected) {
			out.WildcardCovered, out.WildcardName = true, "*."+parent
		}
	}
	if target, err := rt.resolveDNSTarget(ctx, host); err == nil && target != nil {
		if ok, serr := rt.callerSeesZone(r, target.Zone); serr == nil && ok {
			out.Provider, out.Zone = target.Provider, target.Zone
			out.CanApply = out.Record != nil && rt.callerIsRoot(r)
		}
	}
	return out, check, nil
}

// statusWildcardCert finds a stored wildcard certificate covering host. It is
// served for host only while the ingress itself manages that wildcard name.
func (rt *Router) statusWildcardCert(ctx context.Context, host string) (*statusDomainWildcardCert, error) {
	infos, err := alerting.ListCertificates(ctx, rt.certs, alerting.DefaultCertExpiryWarningWindow, time.Now(), rt.logger)
	if err != nil {
		return nil, fmt.Errorf("list certificates: %w", err)
	}
	var out *statusDomainWildcardCert
	for _, info := range infos {
		for _, name := range append([]string{info.Domain}, info.SANs...) {
			name = strings.ToLower(name)
			if wildcardCovers(name, host) && info.NotAfter.After(time.Now()) && (out == nil || info.NotAfter.After(out.NotAfter)) {
				out = &statusDomainWildcardCert{Domain: name, NotAfter: info.NotAfter}
			}
		}
	}
	if out == nil {
		return nil, nil
	}
	claims, err := rt.routeClaims(ctx)
	if err != nil {
		return nil, err
	}
	out.Used = slices.ContainsFunc(claims, func(c hostClaim) bool { return c.domain == out.Domain }) ||
		"*."+comparableHost(rt.previewDomainSetting(ctx)) == out.Domain
	if out.Used {
		out.Note = "covered: the ingress manages this wildcard certificate and serves the status host with it"
	} else {
		out.Note = "reusing this wildcard certificate is not supported because no route manages it; the status host gets its own certificate"
	}
	return out, nil
}

func (rt *Router) statusCertificate(ctx context.Context, host string, routed bool) (*statusDomainTLS, error) {
	st, err := rt.domainCertStatus(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("certificate status: %w", err)
	}
	out := &statusDomainTLS{State: st.State, Issuer: st.Issuer, NotAfter: st.NotAfter, DaysLeft: st.DaysLeft,
		Error: st.Error, Explanation: st.Explanation, Hint: st.Hint, NextSafeAt: st.NextSafeAt}
	if _, found, err := rt.domainTLSCert.GetDomainTLSCert(ctx, host); err != nil {
		return nil, fmt.Errorf("get uploaded certificate: %w", err)
	} else if found {
		out.Uploaded = true
	}
	if out.Wildcard, err = rt.statusWildcardCert(ctx, host); err != nil {
		return nil, err
	}
	viaWildcard := out.Wildcard != nil && out.Wildcard.Used && out.State != certFlowIssued && out.State != certFlowOff
	if viaWildcard {
		days := int(time.Until(out.Wildcard.NotAfter).Hours() / 24)
		out.State, out.NotAfter, out.DaysLeft = certFlowIssued, &out.Wildcard.NotAfter, &days
		out.Error, out.Explanation, out.Hint = "", "", ""
	}
	out.Renewable = routed && !out.Uploaded && !viaWildcard && out.State != certFlowOff
	return out, nil
}

// statusReachability fetches the public summary on the address host resolves to.
// Only public or this server's own addresses are dialled.
func (rt *Router) statusReachability(ctx context.Context, s store.StatusPageSettings, check domainCheckResponse, port int) *statusDomainHTTPRes {
	skip := func(msg string) *statusDomainHTTPRes {
		return &statusDomainHTTPRes{State: statusHTTPSkipped, Message: msg}
	}
	if !s.Enabled {
		return skip("publish the page first")
	}
	if check.Status != domainCheckStatusConnected {
		return skip("DNS does not point at this server yet")
	}
	own := append(slices.Clone(check.ExpectedIPv4), check.ExpectedIPv6...)
	i := slices.IndexFunc(check.ResolvedHosts, func(a string) bool {
		ip := net.ParseIP(a)
		return ip != nil && (ingress.IsPubliclyRoutable(ip) || slices.Contains(own, a))
	})
	if i < 0 {
		return skip("the name resolves to no address that can be probed")
	}
	if port <= 0 {
		port = 443
	}
	probe := domaindoctor.DefaultProbes().HTTP
	if rt.traffic != nil && rt.traffic.doctorProbes != nil {
		probe = rt.traffic.doctorProbes.HTTP
	}
	ctx, cancel := context.WithTimeout(ctx, envDuration(envDomainDoctorProbeTimeout, defaultDomainDoctorProbe))
	defer cancel()
	res, err := probe.Get(ctx, net.JoinHostPort(check.ResolvedHosts[i], strconv.Itoa(port)), "https", s.CustomDomain, statuspage.SummaryPath)
	switch {
	case err != nil:
		return &statusDomainHTTPRes{State: statusHTTPFailed, Message: "no HTTPS response from the status host"}
	case res.Status != http.StatusOK:
		return &statusDomainHTTPRes{State: statusHTTPFailed, StatusCode: res.Status, Message: "the status host did not serve the status page"}
	}
	return &statusDomainHTTPRes{State: statusHTTPOK, StatusCode: res.Status}
}

// handleGetStatusPageDomain reports the custom domain: route, DNS record, certificate and
// reachability. Read only.
func (rt *Router) handleGetStatusPageDomain(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.statusPageSettingsForDomain(w, r)
	if !ok {
		return
	}
	out := statusDomainResource{Host: s.CustomDomain, Enabled: s.Enabled}
	var err error
	if out.Route, err = rt.statusRoute(r, s); err != nil {
		rt.internalError(w, "api: status page domain: route check failed", err)
		return
	}
	if s.CustomDomain == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	refresh := r.URL.Query().Get("refresh") == "true"
	// A refresh bypasses the DNS cache, so it shares the status page request budget.
	if refresh && rt.statusLimiter != nil {
		if ok, retry := rt.statusLimiter.allow("status-domain-refresh|" + clientIP(r)); !ok {
			writeRateLimited(w, retry)
			return
		}
	}
	dns, check, err := rt.statusDNS(r, s.CustomDomain, refresh)
	if err != nil {
		rt.internalError(w, "api: status page domain: dns check failed", err)
		return
	}
	out.DNS = dns
	if out.TLS, err = rt.statusCertificate(r.Context(), s.CustomDomain, out.Route.State == statusRouteOK); err != nil {
		rt.internalError(w, "api: status page domain: certificate check failed", err)
		return
	}
	settings, err := rt.ingressSettings.GetIngressSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: status page domain: read ingress settings failed", err)
		return
	}
	out.URL = "https://" + s.CustomDomain
	if p := settings.PublicLinkPort(); p > 0 && p != 443 {
		out.URL += ":" + strconv.Itoa(p)
	}
	out.HTTP = rt.statusReachability(r.Context(), s, check, settings.PublicLinkPort())
	if out.Route.State != statusRouteOK {
		out.HTTP = &statusDomainHTTPRes{State: statusHTTPSkipped, Message: out.Route.Message}
	}
	// A proxy in front holds the certificate, so no local one is expected.
	if settings.TLSTerminatedUpstream && out.TLS.State == certFlowOff {
		out.TLS.State = statusCertUpstream
	}
	out.Ready = out.HTTP.State == statusHTTPOK && (out.TLS.State == certFlowIssued || out.TLS.State == statusCertUpstream)
	writeJSON(w, http.StatusOK, out)
}

type statusDomainDNSRequest struct {
	// Confirm writes the record; without it the response is a preview.
	Confirm bool `json:"confirm"`
	Replace bool `json:"replace"`
}

// requireStatusHost returns the stored host when it is set and free to act on.
func (rt *Router) requireStatusHost(w http.ResponseWriter, r *http.Request) (store.StatusPageSettings, bool) {
	s, ok := rt.statusPageSettingsForDomain(w, r)
	if !ok {
		return s, false
	}
	route, err := rt.statusRoute(r, s)
	if err != nil {
		rt.internalError(w, "api: status page domain: route check failed", err)
		return s, false
	}
	if route.State == statusRouteUnset || route.State == statusRouteConflict {
		writeError(w, http.StatusConflict, route.Message)
		return s, false
	}
	return s, true
}

// handleStatusPageDomainDNS handles POST /api/v1/status-page/domain/dns. The
// name always comes from settings, never from the request.
func (rt *Router) handleStatusPageDomainDNS(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.requireStatusHost(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[statusDomainDNSRequest](w, r, 1<<12, decodeAllowEmpty())
	if !ok {
		return
	}
	opts := dnsOpts{Mode: dnsModePreview, Replace: req.Replace, CanWrite: rt.callerIsRoot(r)}
	if req.Confirm {
		opts.Mode = dnsModeAuto
	}
	res, undo := rt.applyDomainDNS(r.Context(), r, "", s.CustomDomain, opts)
	res = rt.keepDNSUndo(r.Context(), "", s.CustomDomain, res, undo)
	if req.Confirm {
		rt.logger.Info("api: status page dns record requested", slog.String("domain", s.CustomDomain), slog.String("outcome", res.DNS))
		rt.nudgeReconciler()
	}
	writeJSON(w, http.StatusOK, res)
}

// handleRenewStatusPageCert forces a new certificate for the status page host. The host
// always comes from settings.
func (rt *Router) handleRenewStatusPageCert(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.requireStatusHost(w, r)
	if !ok {
		return
	}
	if !s.Enabled {
		writeError(w, http.StatusConflict, "publish the status page first: an unrouted host gets no certificate")
		return
	}
	wild, err := rt.statusWildcardCert(r.Context(), s.CustomDomain)
	if err != nil {
		rt.internalError(w, "api: renew status page certificate: wildcard check failed", err)
		return
	}
	if wild != nil && wild.Used {
		writeError(w, http.StatusConflict, fmt.Sprintf("the status host is served by the wildcard certificate %q; renew it on the app that owns it", wild.Domain))
		return
	}
	rt.renewCertificateFor(w, r, s.CustomDomain)
}
