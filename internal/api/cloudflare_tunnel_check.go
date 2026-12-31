package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/cutoververify"
	"github.com/glincker/levelrail/internal/lazyre"
)

const (
	tunnelCheckTimeoutEnv = "APP_CLOUDFLARE_TUNNEL_CHECK_TIMEOUT"
	tunnelCheckTimeout    = 15 * time.Second
	tunnelCheckBodyLimit  = 4 << 10

	tunnelCheckOK                = "ok"
	tunnelCheckOriginUnreachable = "origin_unreachable"
	tunnelCheckConnectorDown     = "connector_down"
	tunnelCheckNoRoute           = "no_route"
	tunnelCheckDNSMissing        = "dns_missing"
	tunnelCheckNotPublic         = "not_public"
	tunnelCheckNotCloudflare     = "not_cloudflare"
	tunnelCheckUnreachable       = "unreachable"
	tunnelCheckOther             = "other"
)

var (
	// The alphabetic last label rules out IP literals in any notation.
	tunnelHostnamePattern = lazyre.New(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$`)
	tunnelPrivateSuffixes = []string{".local", ".localhost", ".internal", ".lan", ".home.arpa"}
	errTunnelCheckPrivate = errors.New("address is not public")
)

var tunnelCheckMessages = map[string]string{
	tunnelCheckOK:                "The hostname answers through Cloudflare.",
	tunnelCheckOriginUnreachable: "Cloudflare reached the connector, but the connector cannot reach the service (502). Set the public hostname's service to the URL below; an https URL by IP also needs Origin Server Name or No TLS Verify.",
	tunnelCheckConnectorDown:     "Cloudflare has no running connector for this hostname (1033 or 530). Start the connector, or point the DNS record at this tunnel.",
	tunnelCheckNoRoute:           "The request got a 404. Add a public hostname to the tunnel for this exact name, with the service URL below.",
	tunnelCheckDNSMissing:        "This name has no DNS record yet. Add the public hostname in Cloudflare, or wait a minute for DNS.",
	tunnelCheckNotPublic:         "This name resolves to a private address, so it is not requested. Check the DNS record, or a local DNS override.",
	tunnelCheckNotCloudflare:     "The answer did not come from Cloudflare. The DNS record should be a proxied record for the tunnel.",
	tunnelCheckUnreachable:       "The hostname could not be reached over https. A name two levels below your domain (a.b.example.com) is not covered by Cloudflare's free certificate.",
	tunnelCheckOther:             "Cloudflare answered with an unexpected status.",
}

type cloudflareTunnelCheckRequest struct {
	Hostname string `json:"hostname"`
}

type cloudflareTunnelCheck struct {
	Hostname   string `json:"hostname"`
	Result     string `json:"result"`
	StatusCode int    `json:"status_code,omitempty"`
	Message    string `json:"message"`
	Service    string `json:"service,omitempty"`
	// ThisServer is true only when the request arrived at this instance over https, through Cloudflare or not,
	// and this server itself routes the name to the dashboard.
	ThisServer bool `json:"this_server"`
}

// tunnelCheckTransport is replaced in tests.
var tunnelCheckTransport http.RoundTripper = &http.Transport{
	// No proxy and a check at connect time, so a rebinding name cannot reach a private address.
	DialContext:       (&net.Dialer{Control: publicDialOnly}).DialContext,
	DisableKeepAlives: true,
}

func publicDialOnly(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !cutoververify.IsPublicAddr(ap.Addr()) {
		return errTunnelCheckPrivate
	}
	return nil
}

// tunnelCheckHostname accepts a public DNS name only: no scheme, port, path or IP address.
func tunnelCheckHostname(raw string) (string, bool) {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if len(h) > 253 || !tunnelHostnamePattern.MatchString(h) {
		return "", false
	}
	for _, s := range tunnelPrivateSuffixes {
		if strings.HasSuffix(h, s) {
			return "", false
		}
	}
	return h, true
}

func classifyTunnelResponse(status int, fromCloudflare bool, body string) string {
	switch {
	case !fromCloudflare:
		return tunnelCheckNotCloudflare
	case status == 530 || strings.Contains(body, "error code: 1033"):
		return tunnelCheckConnectorDown
	case status == http.StatusBadGateway || status == http.StatusGatewayTimeout || (status >= 521 && status <= 524):
		return tunnelCheckOriginUnreachable
	case status == http.StatusNotFound:
		return tunnelCheckNoRoute
	case status < http.StatusInternalServerError:
		return tunnelCheckOK
	}
	return tunnelCheckOther
}

// probeTunnelHostname requests the hostname once; redirects are not followed and the body stays here.
func probeTunnelHostname(ctx context.Context, host, nonce string) (result string, status int) {
	ctx, cancel := context.WithTimeout(ctx, envDurationOr(tunnelCheckTimeoutEnv, tunnelCheckTimeout))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/", nil)
	if err != nil {
		return tunnelCheckUnreachable, 0
	}
	if nonce != "" {
		req.Header.Set(tunnelProbeHeader, nonce)
	}
	client := &http.Client{Transport: tunnelCheckTransport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := client.Do(req)
	if err != nil {
		var dns *net.DNSError
		switch {
		case errors.Is(err, errTunnelCheckPrivate):
			return tunnelCheckNotPublic, 0
		case errors.As(err, &dns):
			return tunnelCheckDNSMissing, 0
		}
		return tunnelCheckUnreachable, 0
	}
	defer func() { _ = res.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(res.Body, tunnelCheckBodyLimit))
	cf := res.Header.Get("CF-RAY") != "" || strings.EqualFold(res.Header.Get("Server"), "cloudflare")
	return classifyTunnelResponse(res.StatusCode, cf, string(body)), res.StatusCode
}

// servesDashboard says whether host is meant to serve the dashboard rather than an app.
func (rt *Router) servesDashboard(ctx context.Context, host, requestHost string) bool {
	if h, _, err := net.SplitHostPort(requestHost); err == nil {
		requestHost = h
	}
	if strings.EqualFold(host, requestHost) {
		return true
	}
	u, err := rt.effectiveDashboardURL(ctx)
	return err == nil && strings.EqualFold(host, urlHost(u))
}

func (rt *Router) handleCheckCloudflareTunnelHostname(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[cloudflareTunnelCheckRequest](w, r, 1<<10)
	if !ok {
		return
	}
	host, ok := tunnelCheckHostname(req.Hostname)
	if !ok {
		writeError(w, http.StatusBadRequest, "enter a public hostname such as app.example.com, without https://, port or path")
		return
	}
	probe := probeDashboardHost(r.Context(), host)
	result := probe.result
	thisServer := probe.here()
	if thisServer {
		// An app can relay the probe to us, and setup sends a sign-in link to a name marked as ours.
		routed, _, err := rt.pointsAtDashboard(r.Context(), host)
		if err != nil {
			rt.logger.Warn("api: hostname check: read dashboard routes failed", slog.String("error", err.Error()))
		}
		thisServer = err == nil && routed
	}
	out := cloudflareTunnelCheck{
		Hostname: host, Result: result, StatusCode: probe.status, Message: tunnelCheckMessages[result],
		ThisServer: thisServer,
	}
	if result == tunnelCheckOriginUnreachable || result == tunnelCheckNoRoute {
		services := rt.tunnelServiceURLs()
		out.Service = services.Apps
		if services.Dashboard != "" && rt.servesDashboard(r.Context(), host, r.Host) {
			out.Service = services.Dashboard
		}
	}
	writeJSON(w, http.StatusOK, out)
}
