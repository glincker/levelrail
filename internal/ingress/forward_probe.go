package ingress

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

const maxProbeLocation = 2048

// ForwardProbe is one "test this target" request for an external URL forwarder.
type ForwardProbe struct {
	Forwarder trafficpolicy.Forwarder
	Domain    string
	Guard     trafficpolicy.EgressGuard
	Resolver  trafficpolicy.Resolver
	Timeout   time.Duration
	// Logger gets the details a refused caller is not shown.
	Logger *slog.Logger
}

// ForwardProbeResult is what the target answered, in words a person can act on.
type ForwardProbeResult struct {
	OK             bool   `json:"ok"`
	Message        string `json:"message"`
	URL            string `json:"url,omitempty"`
	Host           string `json:"host,omitempty"`
	Status         int    `json:"status,omitempty"`
	Location       string `json:"location,omitempty"`
	PublicLocation string `json:"public_location,omitempty"`
	LatencyMS      int64  `json:"latency_ms,omitempty"`
}

// ProbeForwarder sends one GET the way the rule would: to the address the
// egress guard checked, with the same Host, without following redirects.
func ProbeForwarder(ctx context.Context, p ForwardProbe) ForwardProbeResult {
	// ref: f919d390373e
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	f := p.Forwarder
	t, err := p.Guard.CheckTarget(ctx, p.Resolver, f.URL)
	if err != nil {
		p.Logger.WarnContext(ctx, "ingress: forwarder test refused",
			slog.String("domain", p.Domain), slog.String("host", hostOf(f.URL)), slog.String("error", err.Error()))
		if errors.Is(err, trafficpolicy.ErrBlockedTarget) {
			return ForwardProbeResult{Message: fmt.Sprintf("Nothing was sent, %s %s.", hostOf(f.URL), trafficpolicy.BlockedTargetMessage)}
		}
		return ForwardProbeResult{Message: fmt.Sprintf("The name %s does not resolve.", hostOf(f.URL))}
	}
	prefix, strip := forwardPaths(f, t.BasePath)
	path := "/"
	if strip == "" && f.Match.Kind != trafficpolicy.MatchRegex {
		path = (&url.URL{Path: f.Match.Path}).EscapedPath()
	}
	res := ForwardProbeResult{URL: t.Scheme + "://" + upstreamHostPort(t) + prefix + path}
	switch f.HostMode() {
	case trafficpolicy.HostPreserve:
		res.Host = p.Domain
	case trafficpolicy.HostCustom:
		res.Host = f.HostValue
	default:
		res.Host = upstreamHostPort(t)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, res.URL, nil)
	if err != nil {
		res.Message = "That URL cannot be requested."
		return res
	}
	req.Host = res.Host
	transport := &http.Transport{
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{ServerName: t.ServerName, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return guardedDialer(p.Guard).DialContext(ctx, network, t.Dial())
		},
	}
	start := time.Now()
	resp, err := transport.RoundTrip(req)
	res.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		res.Message = probeFailure(ctx, err, t, p.Timeout)
		return res
	}
	_ = resp.Body.Close()
	res.Status = resp.StatusCode
	res.OK = resp.StatusCode < http.StatusBadRequest
	if loc := resp.Header.Get("Location"); loc != "" {
		if len(loc) > maxProbeLocation {
			loc = loc[:maxProbeLocation]
		}
		res.Location = loc
		res.PublicLocation = publicLocation(f, t, loc)
	}
	res.Message = probeMessage(res, f, t, p.Domain)
	return res
}

// guardedDialer rechecks the address being connected to, so nothing past CheckTarget reaches a refused one.
func guardedDialer(g trafficpolicy.EgressGuard) *net.Dialer {
	return &net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("%w: %s", trafficpolicy.ErrBlockedTarget, address)
		}
		return g.Check(ap.Addr())
	}}
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Hostname()
}

func probeFailure(ctx context.Context, err error, t trafficpolicy.ResolvedTarget, timeout time.Duration) string {
	var cert *tls.CertificateVerificationError
	switch {
	case errors.As(err, &cert):
		return fmt.Sprintf("The certificate of %s is not valid for that name, so traffic would fail.", t.Host)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Sprintf("%s did not answer within %s.", upstreamHostPort(t), timeout)
	}
	return fmt.Sprintf("Could not connect to %s.", upstreamHostPort(t))
}

// publicLocation applies the compiled Location rules the way Caddy does.
func publicLocation(f trafficpolicy.Forwarder, t trafficpolicy.ResolvedTarget, location string) string {
	prefix, strip := forwardPaths(f, t.BasePath)
	fill := strings.NewReplacer(`\{`, "{", `\}`, "}")
	for _, op := range locationRewrite(f, t, prefix, strip).Replace["Location"] {
		re, err := regexp.Compile(op.SearchRegexp)
		if err != nil {
			continue
		}
		location = re.ReplaceAllString(location, fill.Replace(op.Replace))
	}
	return location
}

// httpsUpgrade is the https URL to use when a plain http target only moves visitors to https, or "".
func httpsUpgrade(f trafficpolicy.Forwarder, t trafficpolicy.ResolvedTarget, location string) string {
	u, err := url.Parse(location)
	if err != nil || t.Scheme != "http" || !defaultPort(t) || !strings.EqualFold(u.Scheme, "https") {
		return ""
	}
	host := u.Hostname()
	if !strings.EqualFold(host, t.Host) && (f.HostMode() != trafficpolicy.HostCustom || !strings.EqualFold(host, f.HostValue)) {
		return ""
	}
	return "https://" + u.Host + t.BasePath
}

func probeMessage(res ForwardProbeResult, f trafficpolicy.Forwarder, t trafficpolicy.ResolvedTarget, domain string) string {
	if secure := httpsUpgrade(f, t, res.Location); secure != "" {
		return fmt.Sprintf("The target answered %d and only moves visitors to https, so use %s as the target URL.", res.Status, secure)
	}
	if res.PublicLocation != "" {
		u, err := url.Parse(res.PublicLocation)
		if err == nil && u.Host != "" && !strings.EqualFold(u.Host, domain) {
			return fmt.Sprintf("The target answered %d and sends visitors to %s, so they leave %s.", res.Status, res.PublicLocation, domain)
		}
		return fmt.Sprintf("The target answered %d and visitors are redirected to %s.", res.Status, res.PublicLocation)
	}
	if res.OK {
		return fmt.Sprintf("The target answered %d.", res.Status)
	}
	if res.Status < http.StatusInternalServerError && f.HostMode() != trafficpolicy.HostUpstream {
		return fmt.Sprintf("The target answered %d for Host %s. Hosts such as GitHub Pages and Cloudflare pick the site by Host, so try the upstream Host mode.", res.Status, res.Host)
	}
	return fmt.Sprintf("The target answered %d for Host %s, so check the URL and its path.", res.Status, res.Host)
}
