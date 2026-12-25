package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
)

const statusDomainFormatMsg = "custom_domain must be a plain hostname such as status.example.com"

// normalizeStatusDomain returns raw in stored form (lowercase, no trailing dot, punycode), "" for none.
func normalizeStatusDomain(raw string) (string, error) {
	// ref: 65c9a49dab5e
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	d, err := spec.ValidateAppDomain(raw)
	if err != nil || !statusDomainRe.MatchString(d) {
		return "", errors.New(statusDomainFormatMsg)
	}
	return d, nil
}

// comparableHost is host without port or trailing dot, lowercased and punycoded when it parses.
func comparableHost(host string) string {
	host = strings.TrimSpace(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimRight(strings.ToLower(host), ".")
	if d, err := spec.ValidateAppDomain(host); err == nil {
		return d
	}
	return host
}

// wildcardCovers reports whether claim is "*.parent" and host is exactly one label under parent.
func wildcardCovers(claim, host string) bool {
	rest, ok := strings.CutPrefix(claim, "*")
	if !ok || !strings.HasPrefix(rest, ".") {
		return false
	}
	label, ok := strings.CutSuffix(host, rest)
	return ok && label != "" && !strings.Contains(label, ".")
}

type hostClaim struct {
	domain, label, app string
}

// statusReservedHost names the platform use that makes host unusable for the status page.
func (rt *Router) statusReservedHost(ctx context.Context, host string) (string, error) {
	if host == comparableHost(rt.publicHost) {
		return "the dashboard (public host)", nil
	}
	if host == rt.dashboardURLHost(ctx) {
		return "the dashboard (dashboard URL)", nil
	}
	if rt.ingressSettings != nil {
		s, err := rt.ingressSettings.GetIngressSettings(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("read ingress settings: %w", err)
		}
		for _, p := range []struct{ value, label string }{
			{s.PrimaryDomain, "the dashboard (primary domain)"},
			{s.AppsBaseDomain, "the apps base domain"},
			{s.DNSCNAMETarget, "the server's DNS target host"},
		} {
			if p.value != "" && host == comparableHost(p.value) {
				return p.label, nil
			}
		}
	}
	if base := rt.fallbackResolver(ctx).Default().CustomBase; base != "" && host == comparableHost(base) {
		return "the base domain of automatic app hostnames", nil
	}
	if base := rt.previewDomainSetting(ctx); base != "" && host == comparableHost(base) {
		return "the preview base domain", nil
	}
	platform, err := rt.platformHostSet(ctx)
	if err != nil {
		return "", err
	}
	for h, label := range platform {
		if label != statusPageHostLabel && host == comparableHost(h) {
			return label, nil
		}
	}
	return "", nil
}

// dashboardURLHost is the host of the configured dashboard URL, "" when unset or unreadable.
func (rt *Router) dashboardURLHost(ctx context.Context) string {
	if rt.ingressSettings == nil {
		return ""
	}
	raw, err := rt.ingressSettings.GetDashboardURL(ctx)
	if err != nil {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return comparableHost(u.Host)
}

const errCodeDashboardRisk = "dashboard_risk_unconfirmed"

// dashboardHostsUnknown reports a setup where a tunnel or proxy may serve the
// dashboard under names the server cannot learn: a connector, or a loopback caller.
func (rt *Router) dashboardHostsUnknown(r *http.Request) (bool, error) {
	origin := comparableHost(r.Host)
	if ip := net.ParseIP(strings.Trim(origin, "[]")); origin == "localhost" || (ip != nil && ip.IsLoopback()) {
		return true, nil
	}
	if rt.cloudflareTunnel == nil {
		return false, nil
	}
	s, err := rt.cloudflareTunnel.GetCloudflareTunnelSettings(r.Context())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("read tunnel settings: %w", err)
	}
	return s.Enabled, nil
}

// confirmStatusDomainRisk asks for an explicit yes before claiming a host that
// might be one of those unknown dashboard names.
func (rt *Router) confirmStatusDomainRisk(w http.ResponseWriter, r *http.Request, host string, confirmed bool) bool {
	if confirmed {
		return true
	}
	unknown, err := rt.dashboardHostsUnknown(r)
	if err != nil {
		rt.internalError(w, "api: check status page domain risk failed", err)
		return false
	}
	if unknown {
		writeCodedError(w, http.StatusConflict, errCodeDashboardRisk, fmt.Sprintf("a tunnel or proxy may serve this dashboard under names the server cannot see. If %q is one of them, signing in there will stop working. Confirm with confirm_dashboard_risk (CLI: --confirm-dashboard-risk)", host))
		return false
	}
	return true
}

// routeClaims lists every hostname an app, site or standalone entry holds.
func (rt *Router) routeClaims(ctx context.Context) ([]hostClaim, error) {
	var out []hostClaim
	add := func(domain, label, app string) { out = append(out, hostClaim{comparableHost(domain), label, app}) }
	rows, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return nil, fmt.Errorf("list service domains: %w", err)
	}
	for _, d := range rows {
		add(d.Domain, fmt.Sprintf("app %q", d.ServiceName), d.ServiceName)
	}
	if env, ok := rt.apps.(serviceEnvironmentDomainStore); ok {
		svcs, err := rt.apps.ListDesiredServices(ctx)
		if err != nil {
			return nil, fmt.Errorf("list apps: %w", err)
		}
		for _, svc := range svcs {
			sets, err := env.ListServiceEnvironmentDomains(ctx, svc.Name)
			if err != nil {
				return nil, fmt.Errorf("list environment domains: %w", err)
			}
			for _, hosts := range sets {
				for _, h := range hosts {
					add(h, fmt.Sprintf("app %q", svc.Name), svc.Name)
				}
			}
		}
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	for _, res := range rt.servedResolvers(ctx) {
		for _, svc := range svcs {
			if d, ok := res.Domain(svc.Name); ok {
				add(d, fmt.Sprintf("app %q (its automatic hostname)", svc.Name), svc.Name)
			}
		}
	}
	sites, err := rt.staticSites.ListStaticSites(ctx)
	if err != nil {
		return nil, fmt.Errorf("list static sites: %w", err)
	}
	for _, s := range sites {
		for _, d := range s.Domains {
			add(d, fmt.Sprintf("static site %q", s.Name), s.Name)
		}
	}
	if st := rt.standaloneStore(); st != nil {
		list, err := st.ListStandaloneDomains(ctx)
		if err != nil {
			return nil, fmt.Errorf("list standalone domains: %w", err)
		}
		for _, d := range list {
			add(d.Domain, "a standalone domain", "")
		}
	}
	if st := rt.parkedStore(); st != nil {
		list, err := st.ListParkedDomains(ctx)
		if err != nil {
			return nil, fmt.Errorf("list parked domains: %w", err)
		}
		for _, d := range list {
			add(d.Domain, "a parked domain", "")
		}
	}
	return out, nil
}

// statusDomainConflict names what already serves host, "" when free. App
// names the caller may not read are not revealed. Read errors refuse.
// wildcards also counts a wildcard claim above host.
func (rt *Router) statusDomainConflict(r *http.Request, host string, wildcards bool) (string, error) {
	reserved, err := rt.statusReservedHost(r.Context(), host)
	if err != nil || reserved != "" {
		return reserved, err
	}
	claims, err := rt.routeClaims(r.Context())
	if err != nil {
		return "", err
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		return "", fmt.Errorf("app visibility: %w", err)
	}
	for _, c := range claims {
		exact := c.domain == host
		if !exact && (!wildcards || !wildcardCovers(c.domain, host)) {
			continue
		}
		label := c.label
		if c.app != "" && !canSee(c.app) {
			label = "another app"
		}
		if !exact {
			label = fmt.Sprintf("the wildcard %q of %s", c.domain, label)
		}
		return label, nil
	}
	return "", nil
}

func statusDomainConflictMessage(host, owner string) string {
	return fmt.Sprintf("custom domain %q is already used by %s; choose a hostname nothing else serves", host, owner)
}

// allowStatusDomain refuses a status page host that would capture another route
// or lock the caller out of the dashboard they are using.
func (rt *Router) allowStatusDomain(w http.ResponseWriter, r *http.Request, host string) bool {
	if host == comparableHost(r.Host) {
		writeError(w, http.StatusConflict, statusDomainConflictMessage(host, "the dashboard you are using now"))
		return false
	}
	owner, err := rt.statusDomainConflict(r, host, true)
	if err != nil {
		rt.internalError(w, "api: check status page domain failed", err)
		return false
	}
	if owner != "" {
		writeError(w, http.StatusConflict, statusDomainConflictMessage(host, owner))
		return false
	}
	return true
}

// isStatusPageHost reports whether domain is the configured status page host.
func (rt *Router) isStatusPageHost(ctx context.Context, domain string) (bool, error) {
	if rt.statusPage == nil || domain == "" {
		return false, nil
	}
	s, err := rt.statusPage.GetStatusPageSettings(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("read status page settings: %w", err)
	}
	return s.CustomDomain != "" && comparableHost(domain) == comparableHost(s.CustomDomain), nil
}
