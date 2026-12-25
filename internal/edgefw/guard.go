package edgefw

import (
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const acmePrefix = "/.well-known/acme-challenge/"

// hookPrefixes are the control plane's own signed callback endpoints.
var hookPrefixes = []string{"/api/v1/hooks/", "/api/v1/webhooks/"}

const githubAppHook = "/api/v1/github-app/webhook"

// certValidation reports a certificate validation request. The ingress
// answers its own before the firewall runs, so this only covers apps that
// validate for themselves: address denies, bans and attack limits still apply.
func certValidation(req *Request) bool {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		return false
	}
	token, ok := strings.CutPrefix(req.Path, acmePrefix)
	return ok && token != "" && validToken(token)
}

// exempt reports the control plane's own webhooks, which no rule, ban or
// challenge may stop.
func (e *Engine) exempt(req *Request) bool {
	if req.Method != http.MethodPost || !e.isDashboard(req.Host) || strings.Contains(req.Path, "..") || strings.Contains(req.Path, "//") {
		return false
	}
	if req.Path == githubAppHook {
		return true
	}
	for _, p := range hookPrefixes {
		if strings.HasPrefix(req.Path, p) {
			return true
		}
	}
	return false
}

func (e *Engine) isDashboard(host string) bool {
	m := e.dashboards.Load()
	return m != nil && (*m)[host]
}

// SetDashboardHosts names the hosts that serve the control plane itself.
func (e *Engine) SetDashboardHosts(hosts []string) {
	m := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			m[h] = true
		}
	}
	e.dashboards.Store(&m)
}

// DashboardHosts returns the hosts that serve the control plane.
func (e *Engine) DashboardHosts() []string {
	m := e.dashboards.Load()
	if m == nil {
		return nil
	}
	out := make([]string, 0, len(*m))
	for h := range *m {
		out = append(out, h)
	}
	return out
}

// adminGrace remembers addresses that just changed the firewall while signed
// in, so a rule or a ban cannot take the dashboard away from them. A rule that
// denies the address itself still does.
type adminGrace struct {
	mu  sync.Mutex
	ips map[netip.Addr]time.Time
}

const maxGraceIPs = 256

// GrantAdmin keeps the dashboard hosts open for ip. The caller must have
// authenticated a browser session with the ability to change the firewall.
func (e *Engine) GrantAdmin(ip netip.Addr, now time.Time) {
	ip = ip.Unmap()
	if !ip.IsValid() || protected(ip) {
		return
	}
	g := &e.grace
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ips == nil {
		g.ips = make(map[netip.Addr]time.Time)
	}
	if _, ok := g.ips[ip]; !ok && len(g.ips) >= maxGraceIPs {
		var oldest netip.Addr
		var end time.Time
		for k, t := range g.ips {
			if end.IsZero() || t.Before(end) {
				oldest, end = k, t
			}
		}
		delete(g.ips, oldest)
	}
	g.ips[ip] = now.Add(e.lim.AdminGrace)
}

func (e *Engine) adminGranted(req *Request, now time.Time) bool {
	if !req.IP.IsValid() || !e.isDashboard(req.Host) {
		return false
	}
	g := &e.grace
	g.mu.Lock()
	defer g.mu.Unlock()
	until, ok := g.ips[req.IP]
	return ok && now.Before(until)
}

// Blocker returns the first enabled rule that would deny one of the probes,
// or nil. Challenges and rate limits do not count: a browser gets past them.
func Blocker(rules []Rule, probes []Request) *Rule {
	sorted := sortRules(rules)
	compiled := make([]*compiledRule, len(sorted))
	for i := range sorted {
		compiled[i] = compileRule(sorted[i])
	}
	for i := range probes {
		p := &probes[i]
		for j := range sorted {
			r := &sorted[j]
			if !r.Enabled || r.DryRun || (r.Action != ActionAllow && r.Action != ActionDeny) || (r.Scope != "" && r.Scope != p.Host) {
				continue
			}
			if !compiled[j].matches(p) {
				continue
			}
			if r.Action == ActionDeny {
				return r
			}
			break
		}
	}
	return nil
}

// CoversIP reports whether an IP list rule includes ip.
func CoversIP(r Rule, ip netip.Addr) bool {
	return compileRule(r).matches(&Request{IP: ip})
}
