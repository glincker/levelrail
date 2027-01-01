package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/proxyroutes"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

const defaultProxyCheckRate = 10

// Cause codes of a proxy check.
const (
	proxyCheckBadAddress    = "bad_address"
	proxyCheckBlocked       = "blocked_address"
	proxyCheckNoDomain      = "no_routed_domain"
	proxyCheckManagedOn     = "managed_routes_on"
	proxyCheckNoMarker      = "check_unavailable"
	proxyCheckDNS           = "dns_failed"
	proxyCheckRefused       = "connection_refused"
	proxyCheckTimeout       = "timeout"
	proxyCheckTLS           = "tls_failed"
	proxyCheckUnreachable   = "unreachable"
	proxyCheckNoRoute       = "proxy_no_route"
	proxyCheckUpstream      = "proxy_cannot_reach_server"
	proxyCheckErrorStatus   = "error_status"
	proxyCheckNotThisServer = "not_this_server"
	proxyCheckRedirectLoop  = "redirect_loop"
)

type proxyCheckRequest struct {
	Provider string `json:"provider"`
	// Address is the proxy's host or host:port (default 443).
	Address string `json:"address"`
	// Domain is the routed domain to ask for; empty picks the first app domain.
	Domain string `json:"domain"`
}

type proxyCheckResponse struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
	// Warning is set when the request arrived but something still needs work.
	Warning string `json:"warning,omitempty"`
	Domain  string `json:"domain,omitempty"`
	Address string `json:"address,omitempty"`
}

type proxyInUseResource struct {
	Provider  string `json:"provider"`
	Address   string `json:"address"`
	CheckedAt string `json:"checked_at"`
}

func applyProxyInUse(res *proxyIntegrationResource, p store.ProxyInUse) {
	// ref: db78e9162973
	if p.Provider == "" {
		return
	}
	res.InUse = &proxyInUseResource{Provider: p.Provider, Address: p.Address, CheckedAt: p.CheckedAt.UTC().Format(time.RFC3339)}
	res.Provider = p.Provider
	for i := range res.Providers {
		res.Providers[i].Selected = res.Providers[i].Kind == p.Provider
	}
}

func (rt *Router) proxyCheckLimit(deps *proxyIntegrationDeps) *apiRateLimiter {
	deps.checksOnce.Do(func() {
		deps.checks = newWindowRateLimiter(defaultProxyCheckRate, time.Minute)
		if rt.runtimeSettings != nil {
			rt.limitSource(deps.checks, runtimesettings.KeyProxyChecksPerMinute)
		}
	})
	return deps.checks
}

func writeProxyCheckRefusal(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "code": code, "message": msg, "error": msg})
}

// splitProxyAddress accepts host or host:port and nothing that looks like a URL.
func splitProxyAddress(raw string) (host, port string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 260 || strings.ContainsAny(raw, "/?#@ \t\r\n%") {
		return "", "", false
	}
	host, port, err := net.SplitHostPort(raw)
	if err != nil {
		host, port = strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]"), "443"
		if strings.Contains(host, ":") {
			if _, err := netip.ParseAddr(host); err != nil {
				return "", "", false
			}
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || host == "" {
		return "", "", false
	}
	return host, port, true
}

// checkedProxyIP resolves host once and refuses it if any answer is one no
// request may reach. Private and loopback are allowed: that is where a user's
// own proxy usually is, and the route is root only.
func checkedProxyIP(ctx context.Context, deps *proxyIntegrationDeps, host string) (netip.Addr, string, error) {
	answers := []string{host}
	if _, err := netip.ParseAddr(host); err != nil {
		if answers, err = deps.lookupIPs(ctx, host); err != nil || len(answers) == 0 {
			return netip.Addr{}, proxyCheckDNS, errors.New(host + " does not resolve from this server: check the name and its DNS record")
		}
	}
	var first netip.Addr
	for _, a := range answers {
		ip, err := netip.ParseAddr(a)
		if err != nil || netguard.NeverAllowed(ip) || ip.Unmap().IsUnspecified() || ip.IsMulticast() {
			return netip.Addr{}, proxyCheckBlocked, errors.New(host + " points at a link-local, metadata or unspecified address, which is never dialed")
		}
		if !first.IsValid() {
			first = ip.Unmap()
		}
	}
	return first, "", nil
}

// proxyCheckCause turns a probe that did not prove delivery into one cause.
func proxyCheckCause(res proxyroutes.ProbeResult, address, domain string) (code, msg string) {
	var netErr net.Error
	switch {
	case res.Cause != nil && errors.Is(res.Cause, syscall.ECONNREFUSED):
		return proxyCheckRefused, "nothing accepted the connection at " + address + ": check the port and that the proxy is running"
	case res.Cause != nil && (errors.Is(res.Cause, context.DeadlineExceeded) || errors.Is(res.Cause, os.ErrDeadlineExceeded) || (errors.As(res.Cause, &netErr) && netErr.Timeout())):
		return proxyCheckTimeout, "no answer from " + address + " in time: a firewall is probably dropping the connection"
	case res.Cause != nil && (strings.Contains(res.Cause.Error(), "tls:") || strings.Contains(res.Cause.Error(), "HTTP response to HTTPS")):
		return proxyCheckTLS, "the TLS handshake with " + address + " failed: the proxy has no HTTPS site or certificate for " + domain
	case res.Cause != nil:
		return proxyCheckUnreachable, "could not reach " + address + ": " + res.Cause.Error()
	case res.NoRoute:
		return proxyCheckNoRoute, "the proxy answered but has no route for " + domain + ": add the configuration and reload the proxy"
	case res.StatusCode == http.StatusBadGateway || res.StatusCode == http.StatusGatewayTimeout:
		return proxyCheckUpstream, "the proxy could not reach this server (status " + strconv.Itoa(res.StatusCode) + "): check the upstream host and port in its configuration"
	case res.StatusCode >= http.StatusInternalServerError:
		return proxyCheckErrorStatus, "the request came back with status " + strconv.Itoa(res.StatusCode) + " and did not reach this server"
	default:
		return proxyCheckNotThisServer, "something answered for " + domain + " (status " + strconv.Itoa(res.StatusCode) + "), but the request did not reach this server: another site on the proxy claims this host, or the upstream points elsewhere"
	}
}

// redirectsToItself reports a 3xx from https://domain/ straight back to HTTPS on domain.
func redirectsToItself(res proxyroutes.ProbeResult, domain string) bool {
	if res.StatusCode < http.StatusMultipleChoices || res.StatusCode >= http.StatusBadRequest {
		return false
	}
	u, err := url.Parse(res.Location)
	return err == nil && u.Scheme == "https" && strings.EqualFold(u.Hostname(), domain) && (u.Path == "" || u.Path == "/")
}

// ingressRedirectsPlainHTTP is true while the setting that stops the loop is off.
func (rt *Router) ingressRedirectsPlainHTTP(ctx context.Context) bool {
	if rt.ingressSettings == nil {
		return false
	}
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	return err == nil && !s.TLSTerminatedUpstream
}

func proxyCheckDomain(plan proxyroutes.Plan, want string) string {
	want = strings.ToLower(strings.TrimSpace(want))
	for _, it := range plan.Items {
		if it.Kind != proxyroutes.TargetDashboard && (want == "" || it.Domain == want) {
			return it.Domain
		}
	}
	return ""
}

// handleCheckProxyIntegration sends one request through your proxy and saves it as in use only if it reaches this server.
// POST /api/v1/system/proxy-integration/check.
func (rt *Router) handleCheckProxyIntegration(w http.ResponseWriter, r *http.Request) {
	deps, ok := rt.proxyIntegrationReady(w)
	if !ok {
		return
	}
	var body proxyCheckRequest
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	kind := strings.ToLower(strings.TrimSpace(body.Provider))
	if _, ok := proxyroutes.ProviderFor(kind); !ok {
		writeProxyCheckRefusal(w, http.StatusBadRequest, proxyCodeUnknownProvider, "provider must be traefik, nginx, caddy or haproxy")
		return
	}
	host, port, ok := splitProxyAddress(body.Address)
	if !ok {
		writeProxyCheckRefusal(w, http.StatusBadRequest, proxyCheckBadAddress, "address must be a host name or IP, with an optional port, for example proxy.example.com:443")
		return
	}
	plan, err := deps.syncer.Plan(r.Context())
	if err != nil {
		rt.internalError(w, "proxy check: plan", err)
		return
	}
	if plan.Settings.Enabled() {
		writeProxyCheckRefusal(w, http.StatusConflict, proxyCheckManagedOn, "managed proxy routes are on: switch back to the built-in ingress before checking a hand configured proxy")
		return
	}
	domain := proxyCheckDomain(plan, body.Domain)
	if domain == "" {
		writeProxyCheckRefusal(w, http.StatusConflict, proxyCheckNoDomain, "no app domain is routed by this server to check with: add a domain to an app first")
		return
	}
	if deps.marker == nil {
		writeProxyCheckRefusal(w, http.StatusConflict, proxyCheckNoMarker, "this control plane cannot prove delivery to its ingress, so it cannot check a proxy")
		return
	}
	if allowed, retryAfter := rt.proxyCheckLimit(deps).allow("proxy_check"); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "too many proxy checks, retry in a minute")
		return
	}
	address := net.JoinHostPort(host, port)
	out := proxyCheckResponse{Domain: domain, Address: address}
	ctx, cancel := context.WithTimeout(r.Context(), deps.timeout())
	defer cancel()
	ip, code, err := checkedProxyIP(ctx, deps, host)
	if code == proxyCheckBlocked {
		writeProxyCheckRefusal(w, http.StatusBadRequest, code, err.Error())
		return
	}
	if err != nil {
		out.Code, out.Message = code, err.Error()
		writeJSON(w, http.StatusOK, out)
		return
	}
	res := deps.probe(ctx, proxyroutes.ProbeTarget{Domain: domain, Address: net.JoinHostPort(ip.String(), port), Path: "/", Timeout: deps.timeout(), Marker: deps.marker})
	if !res.Delivered {
		out.Code, out.Message = proxyCheckCause(res, address, domain)
		if redirectsToItself(res, domain) && rt.ingressRedirectsPlainHTTP(r.Context()) {
			out.Code, out.Message = proxyCheckRedirectLoop, domain+" is answered with a redirect back to its own HTTPS address, so a browser loops: your proxy forwards plain HTTP here and \"a proxy in front terminates TLS\" is off"
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if err := deps.store.SetProxyInUse(r.Context(), store.ProxyInUse{Provider: kind, Address: address, CheckedAt: time.Now()}); err != nil {
		rt.internalError(w, "proxy check: save", err)
		return
	}
	out.OK, out.Message = true, "a request for "+domain+" went through "+address+" and reached this server"
	switch {
	case res.StatusCode >= http.StatusInternalServerError:
		out.Warning = "the app behind " + domain + " answered with status " + strconv.Itoa(res.StatusCode)
	case !res.CertTrusted:
		out.Warning = proxyroutes.UntrustedMessage(res.CertClass, res.CertIssuer)
	}
	writeJSON(w, http.StatusOK, out)
}
