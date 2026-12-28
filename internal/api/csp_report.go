package api

import (
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
)

const (
	cspReportBodyLimit = 8 << 10
	cspReportMaxKeys   = 100
	cspReportPerMinute = 60
	cspReportFieldMax  = 120
)

var cspDirectives = map[string]bool{
	"base-uri": true, "child-src": true, "connect-src": true, "default-src": true, "font-src": true,
	"form-action": true, "frame-ancestors": true, "frame-src": true, "img-src": true, "manifest-src": true,
	"media-src": true, "object-src": true, "script-src": true, "script-src-attr": true, "script-src-elem": true,
	"style-src": true, "style-src-attr": true, "style-src-elem": true, "worker-src": true,
}

// cspReports counts violations in memory; the zero value is ready.
type cspReports struct {
	mu     sync.Mutex
	counts map[cspViolation]int
	order  []cspViolation
	perIP  *apiRateLimiter
}

type cspViolation struct {
	Directive string `json:"directive"`
	Blocked   string `json:"blocked"`
}

type cspViolationCount struct {
	cspViolation
	Count int `json:"count"`
}

func (c *cspReports) allow(ip string) bool {
	// ref: 77ec89bd06f0
	c.mu.Lock()
	if c.perIP == nil {
		c.perIP = newAPIRateLimiter(cspReportPerMinute)
	}
	l := c.perIP
	c.mu.Unlock()
	ok, _ := l.allow(ip)
	return ok
}

// add reports whether this violation is new, so it is logged once.
func (c *cspReports) add(v cspViolation) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counts == nil {
		c.counts = map[cspViolation]int{}
	}
	n, seen := c.counts[v]
	if !seen {
		if len(c.order) >= cspReportMaxKeys {
			delete(c.counts, c.order[0])
			c.order = c.order[1:]
		}
		c.order = append(c.order, v)
	}
	c.counts[v] = n + 1
	return !seen
}

func (c *cspReports) list() []cspViolationCount {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]cspViolationCount, 0, len(c.counts))
	for v, n := range c.counts {
		out = append(out, cspViolationCount{v, n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

// cspOrigin keeps only the scheme and host (or the keyword), never a path or query.
func cspOrigin(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		raw = u.Scheme + "://" + u.Host
	} else {
		raw, _, _ = strings.Cut(raw, "?")
		raw, _, _ = strings.Cut(raw, ":")
	}
	return raw[:min(len(raw), cspReportFieldMax)]
}

// handleCSPReport records a content security policy violation sent by a browser.
// It is public because browsers send it unauthenticated, and always answers 204.
func (rt *Router) handleCSPReport(w http.ResponseWriter, r *http.Request) {
	if !rt.cspReports.allow(clientIP(r)) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var body struct {
		Report struct {
			Effective string `json:"effective-directive"`
			Violated  string `json:"violated-directive"`
			Blocked   string `json:"blocked-uri"`
		} `json:"csp-report"`
	}
	if !decodeReqLimit(w, r, &body, cspReportBodyLimit) {
		return
	}
	defer w.WriteHeader(http.StatusNoContent)
	directive := body.Report.Effective
	if directive == "" {
		directive = body.Report.Violated
	}
	directive, _, _ = strings.Cut(directive, " ")
	if !cspDirectives[directive] {
		return
	}
	v := cspViolation{Directive: directive, Blocked: cspOrigin(body.Report.Blocked)}
	if rt.cspReports.add(v) {
		rt.logger.Warn("api: content security policy violation", slog.String("directive", v.Directive), slog.String("blocked", v.Blocked))
	}
}

// handleListCSPReports lists the recent content security policy violations.
func (rt *Router) handleListCSPReports(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, rt.cspReports.list())
}
