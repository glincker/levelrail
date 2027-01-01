package ingress

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// rewriteHandler is Caddy's rewrite handler (http.handlers.rewrite).
type rewriteHandler struct {
	Handler         string `json:"handler"`
	StripPathPrefix string `json:"strip_path_prefix,omitempty"`
	URI             string `json:"uri,omitempty"`
}

// forwardProxyHeaders is reverse_proxy's headers block with delete support.
type forwardProxyHeaders struct {
	Request  *policyHeaderOps    `json:"request,omitempty"`
	Response *forwardResponseOps `json:"response,omitempty"`
}

// forwardProxyHandler is reverse_proxy for one forwarder target.
type forwardProxyHandler struct {
	Handler   string               `json:"handler"`
	Upstreams []Upstream           `json:"upstreams"`
	Transport *HTTPTransport       `json:"transport,omitempty"`
	Headers   *forwardProxyHeaders `json:"headers,omitempty"`
	// StreamCloseDelay keeps forwarded WebSockets open across config reloads.
	StreamCloseDelay string `json:"stream_close_delay,omitempty"`
}

// forwardersHandler compiles ordered path rules into one subroute; the
// first matching route ends the request, and a request no rule matches
// falls through to the domain's own reverse proxy.
func (p *RoutePolicy) forwardersHandler(fw trafficpolicy.Forwarders, streamCloseDelay time.Duration) policySubroute {
	routes := make([]policyRoute, 0, len(fw.Rules))
	for _, f := range fw.Rules {
		routes = append(routes, policyRoute{
			Match:    []policyMatcher{forwardMatcher(f.Match)},
			Handle:   p.forwardHandle(f, streamCloseDelay),
			Terminal: true,
		})
	}
	return newPolicySubroute(routes)
}

// forwardMatcher maps a trafficpolicy.Match to Caddy's path, path_regexp
// and method matchers. A prefix is segment aware: /api matches /api and
// /api/..., never /apix.
func forwardMatcher(m trafficpolicy.Match) policyMatcher {
	pm := policyMatcher{Method: m.Methods}
	switch m.Kind {
	case trafficpolicy.MatchExact:
		pm.Path = []string{m.Path}
	case trafficpolicy.MatchRegex:
		pm.PathRegexp = &pathRegexpMatcher{Pattern: m.Path}
	default:
		if prefix := strings.TrimSuffix(m.Path, "/"); prefix != "" {
			pm.Path = []string{prefix, prefix + "/*"}
		}
	}
	for _, h := range m.Headers {
		if h.Regex {
			if pm.HeaderRegexp == nil {
				pm.HeaderRegexp = map[string]*pathRegexpMatcher{}
			}
			pm.HeaderRegexp[h.Name] = &pathRegexpMatcher{Pattern: h.Value}
			continue
		}
		if pm.Header == nil {
			pm.Header = map[string][]string{}
		}
		pm.Header[h.Name] = append(pm.Header[h.Name], h.Value)
	}
	return pm
}

func (p *RoutePolicy) forwardHandle(f trafficpolicy.Forwarder, streamCloseDelay time.Duration) []any {
	if f.Action == trafficpolicy.ActionRedirect {
		status := f.RedirectStatus
		if status == 0 {
			status = http.StatusFound
		}
		return []any{NewRedirectResponseHandler(f.URL, status)}
	}
	var dial, upstreamHost, serverName string
	switch f.Action {
	case trafficpolicy.ActionApp:
		dial = p.AppDials[f.App]
		if wake, asleep := p.AppWake[f.App]; dial == "" && asleep {
			handle, err := wake.handlers()
			if err != nil {
				return []any{forwardUnavailable(fmt.Sprintf("The app %s this path forwards to cannot be woken.", f.App))}
			}
			return handle
		}
		if dial == "" {
			return []any{forwardUnavailable(fmt.Sprintf("The app %s this path forwards to is not running.", f.App))}
		}
	default:
		t, ok := p.Targets[f.URL]
		if !ok {
			return []any{forwardUnavailable("The address this path forwards to is blocked by the egress policy or could not be resolved.")}
		}
		dial, serverName = t.Dial(), t.ServerName
		upstreamHost = upstreamHostPort(t)
	}

	var handle []any
	prefix, strip := forwardPaths(f, p.Targets[f.URL].BasePath)
	if strip != "" {
		handle = append(handle, rewriteHandler{Handler: "rewrite", StripPathPrefix: strip})
	}
	if prefix != "" {
		handle = append(handle, rewriteHandler{Handler: "rewrite", URI: escapePlaceholders(prefix) + "{http.request.uri}"})
	}

	timeout := p.Limits.ForwardTimeout
	if f.TimeoutSeconds > 0 {
		timeout = time.Duration(f.TimeoutSeconds) * time.Second
	}
	rp := forwardProxyHandler{
		Handler:          "reverse_proxy",
		Upstreams:        []Upstream{{Dial: dial}},
		Transport:        &HTTPTransport{Protocol: "http", DialTimeout: durationString(p.Limits.ForwardDialTimeout), ResponseHeaderTimeout: durationString(timeout)},
		StreamCloseDelay: durationString(streamCloseDelay),
	}
	if serverName != "" {
		rp.Transport.TLS = &UpstreamTLSConfig{ServerName: serverName}
	}
	ops := &policyHeaderOps{}
	switch f.HostMode() {
	case trafficpolicy.HostUpstream:
		if upstreamHost == "" {
			upstreamHost = "{http.reverse_proxy.upstream.hostport}"
		}
		ops.Set = map[string][]string{"Host": {upstreamHost}}
	case trafficpolicy.HostCustom:
		ops.Set = map[string][]string{"Host": {f.HostValue}}
	}
	if !f.WebSocketEnabled() {
		ops.Delete = []string{"Upgrade"}
	}
	headers := forwardProxyHeaders{}
	if ops.Set != nil || ops.Delete != nil {
		headers.Request = ops
	}
	if f.Action == trafficpolicy.ActionURL {
		headers.Response = locationRewrite(f, p.Targets[f.URL], prefix, strip)
	}
	if headers.Request != nil || headers.Response != nil {
		rp.Headers = &headers
	}
	return append(handle, rp)
}

// forwardPaths is what a rule does to a request path: strip is removed from
// the front, then prefix is put there. The target test uses the same two.
func forwardPaths(f trafficpolicy.Forwarder, basePath string) (prefix, strip string) {
	if f.StripPrefix && f.Match.Kind == trafficpolicy.MatchPrefix {
		strip = strings.TrimSuffix(f.Match.Path, "/")
	}
	prefix = f.RewritePrefix
	if prefix == "" && f.Action == trafficpolicy.ActionURL {
		prefix = basePath
	}
	return strings.TrimSuffix(prefix, "/"), strip
}

func durationString(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return d.String()
}

func forwardUnavailable(message string) StaticResponseHandler {
	return StaticResponseHandler{
		Handler:    "static_response",
		StatusCode: http.StatusBadGateway,
		Body:       escapePlaceholders(message) + "\n",
		Headers:    map[string][]string{"Content-Type": {"text/plain; charset=utf-8"}},
	}
}
