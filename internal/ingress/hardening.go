package ingress

import (
	"fmt"
	"html"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// Environment variables that tune Hardening. Durations use Go syntax ("10s"),
// "0" disables a timeout or limit where noted.
const (
	EnvReadHeaderTimeout = "APP_INGRESS_READ_HEADER_TIMEOUT"
	EnvReadTimeout       = "APP_INGRESS_READ_TIMEOUT"
	EnvWriteTimeout      = "APP_INGRESS_WRITE_TIMEOUT"
	EnvIdleTimeout       = "APP_INGRESS_IDLE_TIMEOUT"
	EnvMaxHeaderBytes    = "APP_INGRESS_MAX_HEADER_BYTES"
	EnvMaxBodyBytes      = "APP_INGRESS_MAX_BODY_BYTES"
	EnvProtocols         = "APP_INGRESS_PROTOCOLS"
	EnvTrustedProxies    = "APP_INGRESS_TRUSTED_PROXIES"
	EnvClientIPHeaders   = "APP_INGRESS_CLIENT_IP_HEADERS"
	EnvRetryWindow       = "APP_INGRESS_RETRY_WINDOW"
	EnvRetryInterval     = "APP_INGRESS_RETRY_INTERVAL"
	EnvDialTimeout       = "APP_INGRESS_DIAL_TIMEOUT"
	EnvFailDuration      = "APP_INGRESS_PASSIVE_FAIL_DURATION"
	EnvRetryAfter        = "APP_INGRESS_UNAVAILABLE_RETRY_AFTER"
	EnvGracePeriod       = "APP_INGRESS_GRACE_PERIOD"
	EnvStreamCloseDelay  = "APP_INGRESS_STREAM_CLOSE_DELAY"
	EnvReloadDrain       = "APP_INGRESS_RELOAD_DRAIN"
)

// Hardening is the edge policy applied to every proxied route and to the shared
// HTTP server: slowloris and size limits, protocols, trusted proxies, and the
// failover behaviour that replaces a raw 502 with a friendly 503.
type Hardening struct {
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	MaxHeaderBytes    int
	MaxBodyBytes      int64
	// BodyReadTimeout and MaxConnsPerIP stay zero (off) here; runtime settings fill them.
	BodyReadTimeout   time.Duration
	MaxConnsPerIP     int
	Protocols         []string
	TrustedProxies    []string
	ClientIPHeaders   []string
	RetryWindow       time.Duration
	RetryInterval     time.Duration
	DialTimeout       time.Duration
	FailDuration      time.Duration
	RetryAfterSeconds int
	// GracePeriod lets in-flight requests finish when the config is replaced or
	// the process stops. Zero closes them at once.
	GracePeriod time.Duration
	// StreamCloseDelay keeps upgraded connections (WebSockets) open on the old
	// proxy handler after a config reload; Caddy closes them at once by default,
	// and every app route reloads whenever any app changes. Zero restores that.
	StreamCloseDelay time.Duration
	// ReloadDrain caps how long a config load holds new connections while just
	// accepted ones send their request. Zero loads at once and can drop them.
	ReloadDrain time.Duration
	// BrandName and DocsURL label the diagnostic page for unmatched hosts and
	// backendless apps; both come from the brand layer.
	BrandName string
	DocsURL   string
	// DiagnosticDial and DiagnosticToken send the catch-all to the control
	// plane for the live-state page; empty keeps the static page.
	DiagnosticDial  string
	DiagnosticToken string
	// UnmatchedMode and UnmatchedRedirectURL pick the catch-all answer; empty keeps the diagnostic page.
	UnmatchedMode        string
	UnmatchedRedirectURL string
	// TLSMinVersion ("1.2" or "1.3") and TLSCipherProfile ("modern" or "compatible"); empty TLSMinVersion leaves Caddy's own policy.
	TLSMinVersion    string
	TLSCipherProfile string
}

// TLS cipher profiles; modern keeps Caddy's defaults.
const (
	TLSProfileModern     = "modern"
	TLSProfileCompatible = "compatible"
)

// compatibleCipherSuites is Caddy's default TLS 1.2 list plus the wider ECDHE CBC suites some older clients need.
var compatibleCipherSuites = []string{
	"TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384", "TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384",
	"TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256", "TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256",
	"TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256", "TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256",
	"TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA", "TLS_ECDHE_RSA_WITH_AES_256_CBC_SHA",
	"TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA", "TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA",
}

// tlsPolicies builds the catch-all policy; anything below 1.2 is raised to 1.2.
func (h Hardening) tlsPolicies() []TLSConnectionPolicy {
	if h.TLSMinVersion == "" {
		return nil
	}
	p := TLSConnectionPolicy{ProtocolMin: "tls1.2"}
	if h.TLSMinVersion == "1.3" {
		p.ProtocolMin = "tls1.3"
	}
	if h.TLSCipherProfile == TLSProfileCompatible && p.ProtocolMin == "tls1.2" {
		p.CipherSuites = compatibleCipherSuites
	}
	return []TLSConnectionPolicy{p}
}

// DefaultHardening returns defaults that are safe for general web apps: no
// whole-request read or write deadline (uploads and SSE must keep working), but
// bounded headers, idle connections and dial time.
func DefaultHardening() Hardening {
	return Hardening{
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    128 << 10,
		MaxBodyBytes:      1 << 30,
		Protocols:         []string{"h1", "h2", "h3"},
		RetryWindow:       2 * time.Second,
		RetryInterval:     250 * time.Millisecond,
		DialTimeout:       2 * time.Second,
		FailDuration:      5 * time.Second,
		RetryAfterSeconds: 5,
		StreamCloseDelay:  24 * time.Hour,
		ReloadDrain:       time.Second,
	}
}

// HardeningFromEnv reads every APP_INGRESS_* tuning variable over the defaults.
func HardeningFromEnv(getenv func(string) string) (Hardening, error) {
	h := DefaultHardening()
	durations := []struct {
		env string
		dst *time.Duration
	}{
		{EnvReadHeaderTimeout, &h.ReadHeaderTimeout},
		{EnvReadTimeout, &h.ReadTimeout},
		{EnvWriteTimeout, &h.WriteTimeout},
		{EnvIdleTimeout, &h.IdleTimeout},
		{EnvRetryWindow, &h.RetryWindow},
		{EnvRetryInterval, &h.RetryInterval},
		{EnvDialTimeout, &h.DialTimeout},
		{EnvFailDuration, &h.FailDuration},
		{EnvGracePeriod, &h.GracePeriod},
		{EnvStreamCloseDelay, &h.StreamCloseDelay},
		{EnvReloadDrain, &h.ReloadDrain},
	}
	for _, d := range durations {
		raw := strings.TrimSpace(getenv(d.env))
		if raw == "" {
			continue
		}
		v, err := time.ParseDuration(raw)
		if err != nil || v < 0 {
			return h, fmt.Errorf("ingress: %s=%q is not a non-negative duration", d.env, raw)
		}
		*d.dst = v
	}
	if raw := strings.TrimSpace(getenv(EnvMaxHeaderBytes)); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return h, fmt.Errorf("ingress: %s=%q is not a non-negative integer", EnvMaxHeaderBytes, raw)
		}
		h.MaxHeaderBytes = v
	}
	if raw := strings.TrimSpace(getenv(EnvMaxBodyBytes)); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			return h, fmt.Errorf("ingress: %s=%q is not a non-negative integer", EnvMaxBodyBytes, raw)
		}
		h.MaxBodyBytes = v
	}
	if raw := strings.TrimSpace(getenv(EnvRetryAfter)); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return h, fmt.Errorf("ingress: %s=%q is not a non-negative integer", EnvRetryAfter, raw)
		}
		h.RetryAfterSeconds = v
	}
	if raw := getenv(EnvProtocols); strings.TrimSpace(raw) != "" {
		protos, err := parseProtocols(raw)
		if err != nil {
			return h, err
		}
		h.Protocols = protos
	}
	if raw := getenv(EnvTrustedProxies); strings.TrimSpace(raw) != "" {
		ranges, err := parseTrustedProxies(raw)
		if err != nil {
			return h, err
		}
		h.TrustedProxies = ranges
	}
	h.ClientIPHeaders = splitList(getenv(EnvClientIPHeaders))
	return h, nil
}

// ClientIPHeadersFromEnv returns the operator's client address header list.
func ClientIPHeadersFromEnv(getenv func(string) string) []string {
	return splitList(getenv(EnvClientIPHeaders))
}

func splitList(raw string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func parseProtocols(raw string) ([]string, error) {
	var out []string
	for _, p := range splitList(raw) {
		switch p = strings.ToLower(p); p {
		case "h1", "h2", "h2c", "h3":
			out = append(out, p)
		default:
			return nil, fmt.Errorf("ingress: %s: unknown protocol %q (want h1, h2, h2c or h3)", EnvProtocols, p)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("ingress: %s lists no protocols", EnvProtocols)
	}
	return out, nil
}

// privateRanges is expanded here instead of relying on Caddy's own shorthand so
// the effective list is visible in the applied config.
var privateRanges = []string{
	"192.168.0.0/16", "172.16.0.0/12", "10.0.0.0/8", "127.0.0.1/8", "fd00::/8", "::1",
}

func parseTrustedProxies(raw string) ([]string, error) {
	var out []string
	for _, entry := range splitList(raw) {
		if strings.EqualFold(entry, "private_ranges") {
			out = append(out, privateRanges...)
			continue
		}
		if _, err := netip.ParsePrefix(entry); err != nil {
			if _, addrErr := netip.ParseAddr(entry); addrErr != nil {
				return nil, fmt.Errorf("ingress: %s: %q is not an IP or CIDR", EnvTrustedProxies, entry)
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

// ParseTrustedProxyList expands a raw list (IPs, CIDRs, private_ranges) the same
// way the edge does, so the API reads the entries Caddy is given.
func ParseTrustedProxyList(raw string) ([]string, error) { return parseTrustedProxies(raw) }

// ExpandTrustedProxies is ParseTrustedProxyList for entries that are already split.
func ExpandTrustedProxies(entries []string) ([]string, error) {
	return parseTrustedProxies(strings.Join(entries, ","))
}

// TrustedProxiesConfig is Caddy's static trusted_proxies source.
type TrustedProxiesConfig struct {
	Source string   `json:"source"`
	Ranges []string `json:"ranges"`
}

// RequestBodyHandler is Caddy's request_body handler: it caps how much of a
// request body the proxy will read.
type RequestBodyHandler struct {
	Handler string `json:"handler"`
	MaxSize int64  `json:"max_size"`
}

// HeaderOps is Caddy's headers.HeaderOps.
type HeaderOps struct {
	Set     map[string][]string        `json:"set,omitempty"`
	Delete  []string                   `json:"delete,omitempty"`
	Replace map[string][]HeaderReplace `json:"replace,omitempty"`
}

// HeaderReplace is one regexp substitution in a header value.
type HeaderReplace struct {
	SearchRegexp string `json:"search_regexp"`
	Replace      string `json:"replace"`
}

// ProxyHeaders is reverse_proxy's headers block.
type ProxyHeaders struct {
	Request  *HeaderOps `json:"request,omitempty"`
	Response *HeaderOps `json:"response,omitempty"`
}

func (h Hardening) durationOrNil(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return d.String()
}

// applyServer copies the server-level limits and client IP policy onto s.
func (h Hardening) applyServer(s *Server) {
	s.ReadHeaderTimeout = h.durationOrNil(h.ReadHeaderTimeout)
	s.ReadTimeout = h.durationOrNil(h.ReadTimeout)
	s.WriteTimeout = h.durationOrNil(h.WriteTimeout)
	s.IdleTimeout = h.durationOrNil(h.IdleTimeout)
	s.MaxHeaderBytes = h.MaxHeaderBytes
	s.Protocols = h.Protocols
	if len(h.TrustedProxies) > 0 {
		s.TrustedProxies = &TrustedProxiesConfig{Source: "static", Ranges: h.TrustedProxies}
		s.ClientIPHeaders = h.ClientIPHeaders
		s.TrustedProxiesStrict = 1
	}
	s.Errors = &ErrorsConfig{Routes: h.unavailableRoutes()}
}

// applyProxy gives a reverse_proxy handler the failover defaults: a short retry
// window over dial failures, a bounded dial time, passive ejection for pools
// with more than one upstream, and the real client address for the app.
func (h Hardening) applyProxy(rp *ReverseProxyHandler) {
	if h.RetryWindow > 0 {
		if rp.LoadBalancing == nil {
			rp.LoadBalancing = &LoadBalancing{}
		}
		if rp.LoadBalancing.TryDuration == "" {
			rp.LoadBalancing.TryDuration = h.RetryWindow.String()
			if rp.LoadBalancing.TryInterval == "" && h.RetryInterval > 0 {
				rp.LoadBalancing.TryInterval = h.RetryInterval.String()
			}
		}
	}
	if len(rp.Upstreams) > 1 && rp.HealthChecks == nil && h.FailDuration > 0 {
		rp.HealthChecks = &HealthChecks{Passive: &PassiveHealthChecks{FailDuration: h.FailDuration.String(), MaxFails: 1}}
	}
	if h.DialTimeout > 0 {
		if rp.Transport == nil {
			rp.Transport = &HTTPTransport{Protocol: "http"}
		}
		if rp.Transport.DialTimeout == "" {
			rp.Transport.DialTimeout = h.DialTimeout.String()
		}
	}
	if rp.StreamCloseDelay == "" {
		rp.StreamCloseDelay = durationString(h.StreamCloseDelay)
	}
	if rp.Headers == nil {
		rp.Headers = &ProxyHeaders{}
	}
	if rp.Headers.Request == nil {
		rp.Headers.Request = &HeaderOps{Set: map[string][]string{}}
	}
	if _, ok := rp.Headers.Request.Set["X-Real-IP"]; !ok {
		rp.Headers.Request.Set["X-Real-IP"] = []string{"{http.vars.client_ip}"}
	}
}

// streamCloseDelay is nil-safe so route builders can pass it without checking Hardening.
func (h *Hardening) streamCloseDelay() time.Duration {
	if h == nil {
		return 0
	}
	return h.StreamCloseDelay
}

// bodyLimitFor returns the request_body handler to prepend, or nil when
// unlimited. A positive override beats the instance cap; h may be nil.
func (h *Hardening) bodyLimitFor(override int64) any {
	limit := override
	if limit <= 0 && h != nil {
		limit = h.MaxBodyBytes
	}
	if limit <= 0 {
		return nil
	}
	return RequestBodyHandler{Handler: "request_body", MaxSize: limit}
}

// connGuard returns the per-IP and body-read guard to prepend, or nil when both are off.
func (h *Hardening) connGuard() any {
	if h == nil || (h.BodyReadTimeout <= 0 && h.MaxConnsPerIP <= 0) {
		return nil
	}
	g := ConnGuardHandler{Handler: "levelrail_conn_guard", MaxPerIP: h.MaxConnsPerIP}
	if h.BodyReadTimeout > 0 {
		g.BodyReadTimeout = h.BodyReadTimeout.String()
	}
	return g
}

const unavailablePageTemplate = `<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta http-equiv="refresh" content="%d"><title>%s</title></head>
<body style="font-family:sans-serif;text-align:center;padding:4rem 1rem">
<h1>%s</h1>
<p>%s</p>
</body>
</html>
`

func (h Hardening) retryAfter() int {
	if h.RetryAfterSeconds <= 0 {
		return 5
	}
	return h.RetryAfterSeconds
}

func (h Hardening) unavailableHeaders() map[string][]string {
	return map[string][]string{
		"Content-Type":  {"text/html; charset=utf-8"},
		"Retry-After":   {strconv.Itoa(h.retryAfter())},
		"Cache-Control": {"no-store"},
	}
}

// UnavailableResponse is the friendly 503 served when no backend can answer
// right now: it carries Retry-After, is never cached, and refreshes itself.
func (h Hardening) UnavailableResponse(title, message string) StaticResponseHandler {
	return StaticResponseHandler{
		Handler:    "static_response",
		StatusCode: 503,
		Body:       fmt.Sprintf(unavailablePageTemplate, h.retryAfter(), html.EscapeString(title), html.EscapeString(title), html.EscapeString(message)),
		Headers:    h.unavailableHeaders(),
	}
}

func (h Hardening) unavailableRoutes() []Route {
	page := h.UnavailableResponse("Temporarily unavailable", "This site is restarting or being updated. This page will retry on its own.")
	gateway := page
	gateway.StatusCode = 504
	return []Route{
		diagnostic503Route(h),
		{
			Match:  []Matcher{{Expression: &ExpressionMatcher{Expr: "{http.error.status_code} == 502"}}},
			Handle: []any{page},
		},
		{
			Match:  []Matcher{{Expression: &ExpressionMatcher{Expr: "{http.error.status_code} == 504"}}},
			Handle: []any{gateway},
		},
	}
}

// HoldRoute is a domain whose backend is momentarily absent (mid-deploy or
// restarting): it answers the friendly 503 and keeps the host in the TLS
// automation set so the handshake still succeeds.
type HoldRoute struct {
	Hosts []string
	// Reason picks the page wording and status; empty keeps the generic page.
	Reason HoldReason
}
