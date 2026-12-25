package api

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

// errNoPrimaryDomain means neither a primary domain nor a public dashboard URL
// exists, so callers can tell this actionable case from a store error.
var errNoPrimaryDomain = errors.New("api: set the dashboard URL")

// controlPlaneBaseURL is this control plane's public https origin, shared by
// git provider callbacks, webhooks and the login gate.
func (rt *Router) controlPlaneBaseURL(ctx context.Context) (string, error) {
	base, _, err := rt.controlPlaneBase(ctx)
	return base, err
}

// controlPlaneBase also reports which setting the origin came from. There is no
// env or request Host fallback, so a forged Host never moves a callback.
func (rt *Router) controlPlaneBase(ctx context.Context) (base, source string, err error) {
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return "", "", fmt.Errorf("api: get ingress settings: %w", err)
	}
	if settings.PrimaryDomain != "" {
		return httpsURL(settings.PrimaryDomain, settings.PublicLinkPort()), webhookSourcePrimary, nil
	}
	saved, err := rt.ingressSettings.GetDashboardURL(ctx)
	if err != nil {
		return "", "", fmt.Errorf("api: get dashboard url: %w", err)
	}
	if u, ok := publicHTTPSOrigin(saved); ok {
		return u, webhookSourceDashboard, nil
	}
	return "", "", errNoPrimaryDomain
}

// publicHTTPSOrigin accepts raw only as an https origin on a public host.
func publicHTTPSOrigin(raw string) (string, bool) {
	u, err := normalizeDashboardURL(raw)
	if err != nil {
		return "", false
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme != "https" || !isPublicCallbackHost(parsed.Hostname()) {
		return "", false
	}
	return u, true
}

// isPublicCallbackHost fails closed: browsers read forms like 127.1 or
// non-ASCII digits as IP addresses, so only plain names and public IPs pass.
func isPublicCallbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if isPrivateWebhookHost(h) {
		return false
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return addr.Zone() == "" && ciPublicAddr(addr)
	}
	for _, suffix := range []string{".home.arpa", ".home", ".localdomain"} {
		if strings.HasSuffix(h, suffix) {
			return false
		}
	}
	if strings.Trim(h, "abcdefghijklmnopqrstuvwxyz0123456789-._") != "" {
		return false
	}
	last := h[strings.LastIndex(h, ".")+1:]
	return last != "" && (last[0] < '0' || last[0] > '9')
}
