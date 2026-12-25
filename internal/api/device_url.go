package api

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

const (
	envDashboardURL   = "APP_DASHBOARD_URL"
	envTrustedProxies = "APP_INGRESS_TRUSTED_PROXIES" //nolint:gosec // env var name
	deviceCLIPath     = "/settings/cli-access"
)

// APP_DASHBOARD_URL wins when set; X-Forwarded-Host is trusted only from loopback or listed proxies.
func deviceVerificationBase(r *http.Request) string {
	if base := configuredDashboardURL(); base != "" {
		return base
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))); (proto == "http" || proto == "https") && peerIsTrustedProxy(r) {
		scheme = proto
	}
	host := r.Host
	if fwd := firstForwardedValue(r.Header.Get("X-Forwarded-Host")); fwd != "" && validHostPort(fwd) && peerIsTrustedProxy(r) {
		host = fwd
	}
	return scheme + "://" + host
}

// advertisedURL is the address to print in links: the saved dashboard address, the pinned one, or the
// primary domain once it serves HTTPS. Empty when there is none; it never comes from the request Host.
// Only signed-in callers get it, so nobody learns the domain by calling the server's IP address.
func (rt *Router) advertisedURL(ctx context.Context) string {
	if rt.ingressSettings == nil {
		return configuredDashboardURL()
	}
	if saved, err := rt.ingressSettings.GetDashboardURL(ctx); err == nil {
		if base, nerr := normalizeDashboardURL(saved); nerr == nil && base != "" {
			return base
		}
	}
	if base := configuredDashboardURL(); base != "" {
		return base
	}
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil || s.PrimaryDomain == "" || (!s.ACMEEnabled && !s.TLSTerminatedUpstream) {
		return ""
	}
	return httpsURL(s.PrimaryDomain, s.PublicLinkPort())
}

func configuredDashboardURL() string {
	raw := strings.TrimRight(strings.TrimSpace(os.Getenv(envDashboardURL)), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return raw
}

func firstForwardedValue(v string) string {
	first, _, _ := strings.Cut(v, ",")
	return strings.TrimSpace(first)
}

func validHostPort(h string) bool {
	return h != "" && !strings.ContainsAny(h, "/\\@ \t?#")
}

// PeerIsTrustedProxy is peerIsTrustedProxy for wiring outside this package.
func PeerIsTrustedProxy(r *http.Request) bool { return peerIsTrustedProxy(r) }

// peerIsTrustedProxy reports whether the request may carry forwarding headers: it came
// through this process's ingress, or its TCP peer is loopback or a listed proxy.
func peerIsTrustedProxy(r *http.Request) bool {
	if requestFromIngress(r) {
		return true
	}
	if hop := ingressHopOf(r); hop.tunnel {
		return hop.peerTrust
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return isTrustedPeer(host, trustedProxyPrefixes())
}
