package ingress

import (
	"slices"
	"strconv"
)

// ACMEChallengePath is never handed to the default app.
const ACMEChallengePath = "/.well-known/acme-challenge/*"

// DefaultRoute sends plain IP and unmatched host requests to one app.
type DefaultRoute struct {
	// Route carries the app's backend and access controls. Its Hosts only key
	// per host handlers and are never matched or certified.
	Route ProxyRoute
	// ExcludeHosts are hostnames the default app must never answer, routed or not.
	ExcludeHosts []string
}

// PlainHTTPAllowed is false when serving without TLS would send credentials in the clear.
func (d *DefaultRoute) PlainHTTPAllowed() bool {
	// ref: 17f69b18cb44
	return d.Route.BasicAuth == nil && d.Route.AuthGate == nil
}

// rematch keeps r's path matchers and source limit, and replaces its host match with "no known host".
func (d *DefaultRoute) rematch(r Route) Route {
	var m Matcher
	if len(r.Match) > 0 {
		m = r.Match[0]
	}
	m.Host = nil
	if len(d.Route.SourceRanges) > 0 {
		m.RemoteIP = &ClientIPMatcher{Ranges: slices.Clone(d.Route.SourceRanges)}
	}
	not := []Matcher{{Path: []string{ACMEChallengePath}}}
	// An empty host matcher set would match everything, so negating it would match nothing.
	if hosts := safeMatcherHosts(d.ExcludeHosts); len(hosts) > 0 {
		not = append(not, Matcher{Host: hosts})
	}
	m.Not = not
	r.Match = []Matcher{m}
	return r
}

// plainRoutes is the main server's route list for a plain HTTP listener, which
// serves the default app even when the TLS listener could not.
func (o RoutesOptions) plainRoutes(main, fallback []Route, inMain bool) []Route {
	if inMain || len(fallback) == 0 {
		return main
	}
	at := len(main)
	if o.Hardening != nil {
		at--
	}
	out := append(append([]Route{}, main[:at]...), fallback...)
	return append(out, main[at:]...)
}

// servePort80 puts the default app first on the redirecting HTTP server, so a
// bare address is served there instead of being sent to a certificate it may
// not have. A protected app keeps the redirect to HTTPS.
func (o RoutesOptions) servePort80(cfg *Config, fallback []Route) bool {
	if o.Default == nil || len(fallback) == 0 || o.PlainHTTP || !o.Default.PlainHTTPAllowed() {
		return false
	}
	name := o.ServerName + "-http"
	srv := cfg.Apps.HTTP.Servers[name]
	if srv == nil {
		if !o.HTTPRedirect || o.Inherited.Active() {
			return false
		}
		port := o.HTTPPort
		if port == 0 {
			port = 80
		}
		srv = certRedirectServer(":"+strconv.Itoa(port), &AutoHTTPSConfig{DisableRedir: true}, false, nil, 0, o.Hardening)
		cfg.Apps.HTTP.Servers[name] = srv
	}
	var first []Route
	if o.Firewall {
		first = []Route{{Handle: []any{NewFirewallHandler()}}}
	}
	srv.Routes = append(append(first, fallback...), srv.Routes...)
	return true
}

// DefaultListeners reports where this config actually built the default app's catch all.
func (c *Config) DefaultListeners() (plain, tls bool) { return c.defaultPlain, c.defaultTLS }
