package ingress

import "strings"

// WakePath is the control plane endpoint a wake route proxies to.
const WakePath = "/api/v1/hooks/wake"

// Headers the wake route sends so the control plane knows which app to start.
const (
	WakeTokenHeader = "X-Wake-Token" //nolint:gosec // header name, not a credential
	WakeAppHeader   = "X-Wake-App"
	WakeURIHeader   = "X-Wake-Uri"
	// WakeMethodHeader carries the client's method, which the rewrite below replaces with GET.
	WakeMethodHeader = "X-Wake-Method"
	// WakeHeldHeader marks the hook's response so the edge record is flagged
	// as a cold start; the edge strips it before the client sees it.
	WakeHeldHeader = "X-Wake-Held"
)

// WakeRoute is a sleeping app's domains: any request starts the app and gets
// the control plane's waking response instead of an error.
type WakeRoute struct {
	Hosts []string
	// Dial is the control plane's own listener, Token its shared wake secret.
	Dial  string
	Token string
	App   string
	// CachePolicy, set only for a public host with caching on, lets stored pages answer without a wake.
	CachePolicy *RoutePolicy
	// Hidden keeps the noindex headers on those answers.
	Hidden bool

	// The host's access controls, run before a request may reach the cache or wake the app.
	BasicAuth *BasicAuthAccount
	WAF       *WAFConfig
	AuthGate  *AuthGate
	// PreviewGuest works as on an awake route.
	PreviewGuest *AuthGate
	// AppKey works as on an awake route.
	AppKey *AuthGate
	Abuse  *AbusePolicy
	// FrontPolicy is the host's shield, redirect, geo and header rules when CachePolicy is unset.
	FrontPolicy *RoutePolicy
	// Stable makes this the wake chain of the app's switch route (stable_route.go).
	Stable bool

	// stats, set by BuildRoutesConfig, records the route's requests at its front.
	stats *RequestStatsHandler
}

// RewriteHandler is Caddy's "rewrite" handler: it replaces the request URI
// and, when set, the method. The wake hook is GET-only whatever the client sent.
type RewriteHandler struct {
	Handler string        `json:"handler"`
	URI     string        `json:"uri,omitempty"`
	Method  string        `json:"method,omitempty"`
	Query   *RewriteQuery `json:"query,omitempty"`
}

// RewriteQuery is the part of Caddy's rewrite query operations used here.
type RewriteQuery struct {
	Delete []string `json:"delete,omitempty"`
}

func (r WakeRoute) handlers() ([]any, error) {
	proxy := NewReverseProxyHandler(r.Dial)
	proxy.Headers = &ProxyHeaders{Request: &HeaderOps{Set: map[string][]string{
		WakeTokenHeader: {r.Token},
		WakeAppHeader:   {r.App},
		// Caddy fills this per request; the rewrite above replaced the path.
		WakeURIHeader:    {"{http.request.orig_uri}"},
		WakeMethodHeader: {"{http.request.orig_method}"},
	}, Delete: []string{"Authorization", "Cookie"}}}
	// The hook answers the waking page (503) or the 307 replay itself, so its
	// response passes through untouched.
	wake := []any{NewPlatformProbeHandler()}
	if r.BasicAuth == nil && r.AuthGate == nil && r.AppKey == nil {
		wake = append(wake, asleepBotRoutes(r.Hidden))
	}
	wake = append(wake, RewriteHandler{Handler: "rewrite", URI: WakePath, Method: "GET"}, proxy)
	handle := wake
	policy := r.FrontPolicy
	if p := r.CachePolicy; p != nil && len(r.Hosts) == 1 && p.Policy.Cache != nil && p.Policy.Cache.Enabled && len(p.Policy.Cache.Rules) > 0 {
		cache := newCacheHandler(r.Hosts[0], *p.Policy.Cache, p.Limits)
		cache.AsleepOnly = true
		handle, policy = append([]any{cache}, wake...), p
	}
	if r.stats != nil {
		// Marks what got past the checks in front, as an awake route does.
		handle = append([]any{ReachedAppHandler{Handler: "levelrail_reached_app"}}, handle...)
	}
	// Same order as an awake route: WAF and rate limit, basic auth, auth gate, app key.
	access, err := accessHandlers(r.BasicAuth, r.AuthGate, r.PreviewGuest, r.AppKey)
	if err != nil {
		return nil, err
	}
	handle = append(access, handle...)
	if r.WAF != nil {
		var waf []any
		if r.WAF.RateLimitRPS > 0 {
			waf = append(waf, NewRateLimitHandler(strings.Join(r.Hosts, "+"), r.WAF.RateLimitRPS, r.WAF.RateLimitBurst))
		}
		if r.WAF.Enabled {
			waf = append(waf, NewCorazaWAFHandler(r.WAF.Blocking, r.WAF.ExcludedRuleIDs...))
		}
		handle = append(waf, handle...)
	}
	if r.Hidden {
		handle = append([]any{NewNoIndexHeadersHandler()}, handle...)
	}
	// Redirects, geo rules, shield, headers and abuse stay in front, as when awake.
	if len(r.Hosts) == 1 {
		handle = policy.wrapFront(r.Hosts[0], handle)
	}
	handle = r.Abuse.wrap(handle)
	if r.stats != nil {
		handle = append([]any{*r.stats}, handle...)
	}
	return handle, nil
}
