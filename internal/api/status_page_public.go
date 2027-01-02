package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/statuspage"
)

const (
	statusPageCacheSeconds = 30
	statusHostCacheTTL     = 30 * time.Second
	statusPageCSP          = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	statusAssetCSP         = "default-src 'none'; base-uri 'none'; frame-ancestors 'none'"
)

// statusHTMLCSP admits images from the configured logo origin only.
func statusHTMLCSP(logoURL string) string {
	u, err := url.Parse(logoURL)
	if logoURL == "" || err != nil || u.Scheme != "https" || u.Host == "" {
		return statusPageCSP
	}
	return statusPageCSP + "; img-src https://" + u.Host
}

// statusHostCache remembers the configured custom domain for a short
// time so every request does not hit the settings table.
type statusHostCache struct {
	mu      sync.Mutex
	domain  string
	expires time.Time
	// primary is the last dashboard domain read, for when the database stops answering.
	primary string
	// gate guards the optional public page password.
	gate statusPasswordGate
	// saveMu keeps one settings save from writing over the password of another.
	saveMu sync.Mutex
}

func (c *statusHostCache) invalidate() {
	c.mu.Lock()
	c.expires = time.Time{}
	c.mu.Unlock()
}

// statusCustomDomain returns known=false when the settings cannot be read and
// no domain is cached, so nobody can tell which host is the status page.
func (rt *Router) statusCustomDomain(r *http.Request) (domain string, known bool) {
	c := &rt.statusHost
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.expires) {
		return c.domain, true
	}
	// Keep the domain while the page is disabled or settings are unreadable so
	// the host stays locked to public routes (servePublicStatus 404s when off).
	s, err := rt.statusPage.GetStatusPageSettings(r.Context())
	if err != nil {
		rt.logger.Warn("api: status host: read settings failed", "error", err.Error())
		if c.domain == "" {
			return "", false
		}
	} else {
		c.domain = comparableHost(s.CustomDomain)
		// A stored dashboard host would lock admins out, so it never takes the lock.
		if c.domain != "" && rt.isDashboardHost(r.Context(), c.domain) {
			c.domain = ""
		}
		if rt.ingressSettings != nil {
			if in, err := rt.ingressSettings.GetIngressSettings(r.Context()); err == nil {
				c.primary = comparableHost(in.PrimaryDomain)
			}
		}
	}
	c.expires = time.Now().Add(statusHostCacheTTL)
	return c.domain, true
}

// surelyDashboardHost reports a host that can never be the status page: an
// address, a single label, or a known dashboard name.
func (rt *Router) surelyDashboardHost(ctx context.Context, host string) bool {
	if !strings.Contains(host, ".") || net.ParseIP(strings.Trim(host, "[]")) != nil {
		return true
	}
	rt.statusHost.mu.Lock()
	primary := rt.statusHost.primary
	rt.statusHost.mu.Unlock()
	return host == primary || rt.isDashboardHost(ctx, host)
}

func (rt *Router) isDashboardHost(ctx context.Context, host string) bool {
	if host == comparableHost(rt.publicHost) || (host != "" && host == rt.dashboardURLHost(ctx)) {
		return true
	}
	if rt.ingressSettings == nil {
		return false
	}
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	return err == nil && s.PrimaryDomain != "" && host == comparableHost(s.PrimaryDomain)
}

// statusMailBase is the status page's own origin once it can serve HTTPS, so
// mailed links keep readers off the dashboard host.
func (rt *Router) statusMailBase(ctx context.Context) string {
	fallback := rt.emailLinkBase(ctx)
	if rt.statusPage == nil {
		return fallback
	}
	s, err := rt.statusPage.GetStatusPageSettings(ctx)
	host := comparableHost(s.CustomDomain)
	if err != nil || !s.Enabled || host == "" || rt.isDashboardHost(ctx, host) || !rt.hostServesHTTPS(ctx, host) {
		return fallback
	}
	return rt.publicHTTPSURL(ctx, host)
}

func (rt *Router) hostServesHTTPS(ctx context.Context, host string) bool {
	if rt.ingressSettings != nil {
		if in, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil && in.TLSTerminatedUpstream {
			return true
		}
	}
	if rt.domainTLSCert != nil {
		if _, found, err := rt.domainTLSCert.GetDomainTLSCert(ctx, host); err == nil && found {
			return true
		}
	}
	if rt.certs == nil {
		return false
	}
	now := time.Now()
	infos, err := alerting.ListCertificates(ctx, rt.certs, alerting.DefaultCertExpiryWarningWindow, now, rt.logger)
	if err != nil {
		rt.logger.Warn("api: status mail links: list certificates failed", "error", err.Error())
		return false
	}
	return slices.ContainsFunc(infos, func(i alerting.CertInfo) bool {
		staging := strings.Contains(strings.ToUpper(i.Issuer+i.IssuerOrg), "STAGING")
		return !i.Internal && !staging && i.NotAfter.After(now) && certInfoCovers(i, host)
	})
}

// StatusHostHandler serves only the public status page when a request's
// Host matches the configured custom domain, and 404s everything else on
// that host so the dashboard and API are never reachable through it.
// Requests for any other host pass through to next untouched.
func (rt *Router) StatusHostHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rt.statusPage == nil || rt.statusView == nil {
			next.ServeHTTP(w, r)
			return
		}
		host := comparableHost(r.Host)
		domain, known := rt.statusCustomDomain(r)
		if !known && !rt.surelyDashboardHost(r.Context(), host) {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		// A session never widens this host: a sibling subdomain can plant a cookie.
		if domain == "" || host != domain {
			next.ServeHTTP(w, r)
			return
		}
		path := r.URL.Path
		switch path {
		case "/", statuspage.PagePath:
			rt.servePublicStatus(w, r, "html")
		case "/status.json", statuspage.SummaryPath:
			rt.servePublicStatus(w, r, "json")
		case "/status.rss", statuspage.FeedPath:
			rt.servePublicStatus(w, r, "rss")
		case "/status.atom", statuspage.AtomPath:
			rt.servePublicStatus(w, r, "atom")
		case statusSubscribePath:
			rt.handlePublicStatusSubscribe(w, r)
		case statusConfirmPath:
			rt.handlePublicStatusConfirm(w, r)
		case unsubscribePath:
			if r.Method == http.MethodPost {
				rt.handleUnsubscribe(w, r)
				return
			}
			rt.handleUnsubscribePage(w, r)
		case "/status/history", statuspage.HistoryPath:
			rt.servePublicStatus(w, r, "history")
		case "/status/badge.svg", statuspage.BadgePath:
			rt.servePublicStatus(w, r, "badge")
		default:
			id, ok := strings.CutPrefix(path, "/status/incidents/")
			if !ok {
				id, ok = strings.CutPrefix(path, statuspage.IncidentDir)
			}
			if !ok || id == "" || strings.Contains(id, "/") {
				http.NotFound(w, r)
				return
			}
			r.SetPathValue("id", id)
			rt.servePublicStatus(w, r, "incident")
		}
	})
}

func (rt *Router) handlePublicStatusHTML(w http.ResponseWriter, r *http.Request) {
	rt.servePublicStatus(w, r, "html")
}

func (rt *Router) handlePublicStatusJSON(w http.ResponseWriter, r *http.Request) {
	rt.servePublicStatus(w, r, "json")
}

func (rt *Router) handlePublicStatusRSS(w http.ResponseWriter, r *http.Request) {
	rt.servePublicStatus(w, r, "rss")
}

func (rt *Router) handlePublicStatusAtom(w http.ResponseWriter, r *http.Request) {
	rt.servePublicStatus(w, r, "atom")
}

func (rt *Router) handlePublicStatusHistory(w http.ResponseWriter, r *http.Request) {
	rt.servePublicStatus(w, r, "history")
}

func (rt *Router) handlePublicStatusIncident(w http.ResponseWriter, r *http.Request) {
	rt.servePublicStatus(w, r, "incident")
}

func (rt *Router) handlePublicStatusBadge(w http.ResponseWriter, r *http.Request) {
	rt.servePublicStatus(w, r, "badge")
}

// servePublicStatus is the single public read path: opt-in, rate
// limited, cacheable, and rendered only from statuspage.View.
// allowPublicStatus applies the method, wiring and rate limit checks every
// public status read shares. It reports false after writing the response.
func (rt *Router) allowPublicStatus(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	if rt.statusPage == nil || rt.statusView == nil {
		http.NotFound(w, r)
		return false
	}
	if rt.statusLimiter != nil {
		if ok, retry := rt.statusLimiter.allow("status|" + clientIP(r)); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return false
		}
	}
	return true
}

func (rt *Router) servePublicStatus(w http.ResponseWriter, r *http.Request, format string) {
	if !rt.allowPublicStatus(w, r) {
		return
	}
	enabled, err := rt.statusView.Enabled(r.Context())
	if err != nil {
		rt.logger.Error("api: public status: read settings failed", "error", err.Error())
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if !enabled {
		http.NotFound(w, r)
		return
	}
	protected, ok := rt.statusAccess(w, r)
	if !ok {
		return
	}
	var v statuspage.View
	if format == "history" || format == "incident" {
		v, err = rt.statusView.History(r.Context())
	} else {
		v, err = rt.statusView.View(r.Context())
	}
	if err != nil {
		rt.logger.Error("api: public status: build view failed", "error", err.Error())
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}

	rt.writePublicStatus(w, r, format, v, statuspage.PagePath, protected)
}

// writePublicStatus renders v for the page at base in the asked format.
func (rt *Router) writePublicStatus(w http.ResponseWriter, r *http.Request, format string, v statuspage.View, base string, protected bool) {
	var (
		body []byte
		ctyp string
		csp  = statusHTMLCSP(v.LogoURL)
	)
	var err error
	switch format {
	case "json":
		body, err = json.Marshal(v)
		ctyp = "application/json; charset=utf-8"
	case "rss":
		body, err = statuspage.RenderRSSAt(base, v, publicBaseURL(r))
		ctyp = "application/rss+xml; charset=utf-8"
	case "atom":
		body, err = statuspage.RenderAtomAt(base, v, publicBaseURL(r))
		ctyp, csp = "application/atom+xml; charset=utf-8", statusAssetCSP
	case "badge":
		body = renderStatusBadge(v, r.URL.Query().Get("component"), r.URL.Query().Get("window"))
		if body == nil {
			http.NotFound(w, r)
			return
		}
		ctyp, csp = "image/svg+xml", statusAssetCSP
	case "history":
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		body, err = statuspage.RenderHistoryAt(base, v, r.URL.Query().Get("tab"), page, statuspage.TuningFromEnv().HistoryPage)
		ctyp = "text/html; charset=utf-8"
	case "incident":
		var found bool
		body, found, err = statuspage.RenderIncidentAt(base, v, r.PathValue("id"))
		if err == nil && !found {
			http.NotFound(w, r)
			return
		}
		ctyp = "text/html; charset=utf-8"
	default:
		body, err = statuspage.RenderHTMLAt(base, v)
		ctyp = "text/html; charset=utf-8"
		if err == nil {
			if charts := rt.statusResponseCharts(r.Context(), v); charts != nil {
				body = bytes.Replace(body, []byte("<footer>"), append(charts, []byte("<footer>")...), 1)
			}
		}
		// Subscriptions belong to the default page.
		if err == nil && base == statuspage.PagePath && rt.statusSubscriptionsOn(r.Context()) {
			body = bytes.Replace(body, []byte("<footer>"), append(statusSubscribeForm(), []byte("<footer>")...), 1)
			csp = strings.Replace(csp, "form-action 'none'", "form-action 'self'", 1)
		}
	}
	if err != nil {
		rt.logger.Error("api: public status: render failed", "error", err.Error())
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}

	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	h := w.Header()
	h.Set("Content-Type", ctyp)
	h.Set("Cache-Control", "public, max-age="+strconv.Itoa(statusPageCacheSeconds))
	h.Set("ETag", etag)
	h.Set("Vary", "Host")
	if protected {
		h.Set("Cache-Control", "private, no-store")
		h.Set("Vary", "Host, Authorization")
	}
	h.Set("Content-Security-Policy", csp)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body) //nolint:gosec // G705: body is rendered by internal/statuspage, which escapes every operator-supplied value
}

func publicBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// renderStatusBadge returns the overall badge, or the badge of the
// component with the given ID; with window=30d or 90d a component shows its
// uptime instead. Nil means the component or window does not exist.
func renderStatusBadge(v statuspage.View, componentID, window string) []byte {
	if componentID == "" {
		if window != "" {
			return nil
		}
		return statuspage.RenderBadge("status", v.Status)
	}
	for _, c := range v.Components {
		if c.ID != componentID {
			continue
		}
		switch window {
		case "":
			return statuspage.RenderBadge(c.Name, c.Status)
		case "30d":
			return statuspage.RenderUptimeBadge(c.Name+" 30d", c.Status, statuspage.UptimeOver(c.Days, 30))
		case "90d":
			return statuspage.RenderUptimeBadge(c.Name+" 90d", c.Status, c.Uptime90)
		}
		return nil
	}
	return nil
}
