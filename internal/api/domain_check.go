package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/cloudflareips"
	"github.com/glincker/levelrail/internal/dnsinspect"
	"github.com/glincker/levelrail/internal/domaindoctor"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tlsowner"
	"github.com/glincker/levelrail/kit/netguard"
)

// Domain TLS probes verify against the operator's trusted CAs too.
func init() { domaindoctor.TrustRoots = netguard.DefaultTrust.Roots }

// Bounds each lookup so a blackholed resolver cannot hang the Check now button.
const domainCheckLookupTimeout = 4 * time.Second

// Short enough that Check now feels live, long enough that auto-polling does not flood DNS.
const domainCheckCacheTTL = 5 * time.Second

// Matches net.Resolver.LookupHost so the real implementation is a one-line wrapper.
type lookupHostFunc func(ctx context.Context, host string) ([]string, error)

func lookupVia(ctx context.Context, server, host string) ([]string, error) {
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, server)
		},
	}
	return r.LookupHost(ctx, host)
}

func defaultLookupHost(ctx context.Context, host string) ([]string, error) {
	hosts, err := net.DefaultResolver.LookupHost(ctx, host)
	if err == nil && len(hosts) > 0 {
		return hosts, nil
	}
	for _, server := range dnsinspect.PublicResolvers() {
		if got, perr := lookupVia(ctx, server, host); perr == nil && len(got) > 0 {
			return got, nil
		}
	}
	return hosts, err
}

// domainCheckResult is one lookup outcome, cached by domain.
type domainCheckResult struct {
	resolvedHosts []string
	resolved      bool
	at            time.Time
}

// A restart clearing it is accepted: the next request just does one fresh lookup.
type domainCheckCache struct {
	mu      sync.Mutex
	results map[string]domainCheckResult
	// unsettled remembers when a domain first looked unsettled, so the card
	// can escalate after the wait budget.
	unsettled map[string]time.Time
}

func newDomainCheckCache() *domainCheckCache {
	return &domainCheckCache{results: make(map[string]domainCheckResult), unsettled: make(map[string]time.Time)}
}

// waited returns how long domain has been unsettled, starting the clock on
// the first unsettled call and resetting it once settled.
func (c *domainCheckCache) waited(domain string, unsettled bool, now time.Time) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !unsettled {
		delete(c.unsettled, domain)
		return 0
	}
	since, ok := c.unsettled[domain]
	if !ok {
		c.unsettled[domain] = now
		return 0
	}
	return now.Sub(since)
}

func (c *domainCheckCache) get(domain string) (domainCheckResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	res, ok := c.results[domain]
	if !ok || time.Since(res.at) > domainCheckCacheTTL {
		return domainCheckResult{}, false
	}
	return res, true
}

func (c *domainCheckCache) set(domain string, res domainCheckResult) {
	c.mu.Lock()
	c.results[domain] = res
	c.mu.Unlock()
}

// Domain check status values: the four states DomainEditor's
// DomainDnsCheck component renders.
const (
	domainCheckStatusConnected         = "connected"
	domainCheckStatusNotResolving      = "not_resolving"
	domainCheckStatusResolvesElsewhere = "resolves_elsewhere"
	domainCheckStatusUnconfigured      = "unconfigured"
	// domainCheckStatusPropagating means public DNS already answers with this
	// server but the server's own resolver has not caught up (negative caching).
	domainCheckStatusPropagating = "propagating"
)

// Lets DomainEditor show the exact DNS record to add and whether it has taken effect.
type domainCheckResponse struct {
	Domain string `json:"domain"`
	// CheckedAt is when this answer was produced (RFC 3339), so a click on
	// "Check now" visibly changes something.
	CheckedAt string `json:"checked_at,omitempty"`
	// Resolvers lists what this server and public resolvers answered, set
	// when the domain is not yet connected.
	Resolvers []resolverResult `json:"resolvers,omitempty"`
	// The public host from config, or a best-effort guess from the Host header; empty if neither is set.
	ExpectedHost string `json:"expected_host,omitempty"`
	// Set when ExpectedHost came from the Host header, so the UI can label it as a guess.
	HostInferred  bool     `json:"host_inferred,omitempty"`
	Resolved      bool     `json:"resolved"`
	ResolvedHosts []string `json:"resolved_hosts,omitempty"`
	Status        string   `json:"status"`
	// ExpectedIPv4/ExpectedIPv6 split ExpectedHost's resolved addresses
	// by family, so the frontend can offer A/AAAA as alternatives to
	// CNAME when ExpectedHost is a hostname with both.
	ExpectedIPv4 []string `json:"expected_ipv4,omitempty"`
	ExpectedIPv6 []string `json:"expected_ipv6,omitempty"`
	// StaleIPv6 is the AAAA answers pointing elsewhere while IPv4 is correct.
	StaleIPv6 []string `json:"stale_ipv6,omitempty"`
	// ExpectedPrivate is true when the address Domain must point at is a
	// private/LAN one, so no public CA can validate it over HTTP-01.
	ExpectedPrivate bool `json:"expected_private,omitempty"`
	// Challenge is "http-01", "dns-01-required" or "upstream-proxy" (a proxy in front owns certificates).
	Challenge string `json:"challenge,omitempty"`
	// DNSProvider is the active DNS-01 provider: cloudflare, route53, none.
	DNSProvider string `json:"dns_provider,omitempty"`
	// ACMEFailure is the CA's last error for Domain, when one is recorded.
	ACMEFailure *acmeFailureResource `json:"acme_failure,omitempty"`
	// TLSOwner is who terminates TLS for Domain; ProxyCertificate is set
	// when a proxy owns it and its served certificate is known.
	TLSOwner         string                     `json:"tls_owner,omitempty"`
	ProxyCertificate *servedCertificateResource `json:"proxy_certificate,omitempty"`
	// Authoritative, Public and Local are what the zone's own name servers,
	// public resolvers and this host's resolver answered. Authoritative
	// answers are the source of truth.
	Authoritative []dnsinspect.Source `json:"authoritative,omitempty"`
	Public        []dnsinspect.Source `json:"public,omitempty"`
	Local         []dnsinspect.Source `json:"local,omitempty"`
	// Verdict is dns_ready, public_ready, not_found, points_elsewhere or unknown.
	Verdict string `json:"verdict,omitempty"`
	// LocalStale is true when DNS is right but this host's resolver still
	// holds an old answer; RetryAt is when that cache should expire.
	LocalStale bool   `json:"local_stale,omitempty"`
	RetryAt    string `json:"retry_at,omitempty"`
	// Escalated is true once the wait budget passed and Hints list concrete checks.
	Escalated    bool                   `json:"escalated,omitempty"`
	FlushCommand string                 `json:"flush_command,omitempty"`
	Hints        []domaindoctor.DNSHint `json:"hints,omitempty"`
	Zone         string                 `json:"zone,omitempty"`
	// Route is the HTTP status the domain's managed proxy route answered on
	// its last stored verification; absent when no probe has run yet.
	Route *routeStatusResource `json:"route,omitempty"`
	// NameserverProvider is cloudflare, route53, other or unknown, read from the zone's NS hostnames.
	NameserverProvider string `json:"nameserver_provider,omitempty"`
}

// Configured APP_PUBLIC_HOST wins: self-discovery breaks behind NAT, port mappings and load balancers.
func advertisedHost(r *http.Request, configured string) (host string, inferred bool) {
	if configured != "" {
		return configured, false
	}
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		return h, true
	}
	return r.Host, true
}

// Resolves a hostname target too, so APP_PUBLIC_HOST can be a stable name instead of a raw IP.
func expectedIPs(ctx context.Context, lookup lookupHostFunc, host string) []string {
	if ip := net.ParseIP(host); ip != nil {
		return []string{host}
	}
	hosts, err := lookup(ctx, host)
	if err != nil {
		return nil
	}
	return hosts
}

// splitByFamily buckets addrs into IPv4 and IPv6.
func splitByFamily(addrs []string) (v4, v6 []string) {
	for _, a := range addrs {
		ip := net.ParseIP(a)
		switch {
		case ip == nil:
		case ip.To4() != nil:
			v4 = append(v4, a)
		default:
			v6 = append(v6, a)
		}
	}
	return v4, v6
}

func hostsOverlap(a, b []string) bool {
	set := make(map[string]struct{}, len(b))
	for _, h := range b {
		set[h] = struct{}{}
	}
	for _, h := range a {
		if _, ok := set[h]; ok {
			return true
		}
	}
	return false
}

// runDomainCheck resolves domain against expectedHost; shared by per-app and platform checks so their rules match.
// detectedPublicIPs results are cached so a polling dashboard does not hammer the probe services.
func (rt *Router) detectedPublicIPs(ctx context.Context) []string {
	if ips := rt.serverAddressOverrideIPs(ctx); len(ips) > 0 {
		return ips
	}
	return rt.probedPublicIPs(ctx)
}

func (rt *Router) probedPublicIPs(ctx context.Context) []string {
	const key = "detected-public-ips"
	if cached, ok := rt.domainChecks.get(key); ok {
		return cached.resolvedHosts
	}
	detect := rt.detectPublicIPs
	if detect == nil {
		detect = ingress.DetectPublicIPs
	}
	ips := detect(ctx)
	rt.domainChecks.set(key, domainCheckResult{resolvedHosts: ips, at: time.Now()})
	return ips
}

func (rt *Router) runDomainCheck(ctx context.Context, domain, expectedHost string) domainCheckResponse {
	return rt.runDomainCheckOpts(ctx, domain, expectedHost, false, false)
}

// resolverResult is what one resolver answered for the domain, so the
// dashboard can show why a check says what it says.
type resolverResult struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// queryPublicResolvers asks well-known public resolvers directly, bypassing
// the local stub and its negative cache.
func queryPublicResolvers(ctx context.Context, host string) []resolverResult {
	servers := dnsinspect.PublicResolvers()
	out := make([]resolverResult, len(servers))
	// Parallel: one slow resolver must not add its timeout to every other answer.
	var wg sync.WaitGroup
	for i, server := range servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := lookupVia(ctx, server, host)
			rr := resolverResult{Name: strings.TrimSuffix(server, ":53"), Addresses: got}
			if err != nil {
				rr.Error = "no answer"
				var dnsErr *net.DNSError
				if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
					rr.Error = "not found"
				}
			}
			out[i] = rr
		}()
	}
	wg.Wait()
	return out
}

// runDomainCheckOpts is runDomainCheck with refresh, which skips the short
// result cache so a manual "Check now" always asks DNS again.
func (rt *Router) runDomainCheckOpts(ctx context.Context, domain, expectedHost string, inferred, refresh bool) domainCheckResponse {
	return rt.runDomainCheckAgainst(ctx, domain, expectedHost, inferred, refresh, rt.privateTargets(ctx, domain))
}

// runDomainCheckAgainst checks domain against the private addresses when there are any, else against expectedHost.
func (rt *Router) runDomainCheckAgainst(ctx context.Context, domain, expectedHost string, inferred, refresh bool, private []string) domainCheckResponse {
	resp := domainCheckResponse{Domain: domain, ExpectedHost: expectedHost, HostInferred: inferred, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	defer func() { rt.traffic.recordCheck(domain, resp.Status) }()
	// A dashboard opened on localhost must not become the DNS target.
	if expectedHost != "" && !domaindoctor.UsableTarget(expectedHost) {
		expectedHost = ""
		if ips := domaindoctor.UsableTargets(rt.detectedPublicIPs(ctx)); len(ips) > 0 {
			expectedHost = ips[0]
		}
		resp.ExpectedHost = expectedHost
	}
	if len(private) > 0 {
		expectedHost, resp.ExpectedHost, resp.HostInferred = private[0], private[0], false
	}
	if expectedHost == "" {
		resp.Status = domainCheckStatusUnconfigured
		return resp
	}

	result, cached := rt.domainChecks.get(domain)
	if !cached || refresh {
		var hosts []string
		err := errors.New("reserved test domain")
		if !reservedTestDomain(domain) {
			lookupCtx, cancel := context.WithTimeout(ctx, domainCheckLookupTimeout)
			hosts, err = rt.lookupHost(lookupCtx, wildcardProbeHost(domain))
			cancel()
		}
		result = domainCheckResult{resolvedHosts: hosts, resolved: err == nil && len(hosts) > 0, at: time.Now()}
		rt.domainChecks.set(domain, result)
	}
	resp.ResolvedHosts = result.resolvedHosts
	resp.Resolved = result.resolved

	// Cached under a prefix no real domain can collide with, so a hostname
	// APP_PUBLIC_HOST is not looked up again on every poll.
	expectedCacheKey := "expected:" + expectedHost
	expectedResult, expectedCached := rt.domainChecks.get(expectedCacheKey)
	var expected []string
	switch {
	case len(private) > 0:
		expected = private
	case expectedCached && !refresh:
		expected = expectedResult.resolvedHosts
	default:
		lookupCtx, cancel := context.WithTimeout(ctx, domainCheckLookupTimeout)
		expected = expectedIPs(lookupCtx, rt.lookupHost, expectedHost)
		cancel()
		// A dual-stack host answers on both families, so a domain pointed
		// at either is pointed at this server, not just at the configured one.
		for _, ip := range rt.detectedPublicIPs(ctx) {
			if !containsString(expected, ip) {
				expected = append(expected, ip)
			}
		}
		rt.domainChecks.set(expectedCacheKey, domainCheckResult{resolvedHosts: expected, at: time.Now()})
	}
	resp.ExpectedIPv4, resp.ExpectedIPv6 = splitByFamily(expected)

	switch {
	case result.resolved && rt.servedByTunnel(ctx, domain, result.resolvedHosts):
		// A tunnel name points at Cloudflare on purpose, so the server address is not the target.
		resp.Status, resp.Verdict = domainCheckStatusConnected, domaindoctor.VerdictReady
		rt.domainChecks.waited(domain, false, time.Now())
		return resp
	case result.resolved && hostsOverlap(result.resolvedHosts, expected):
		resp.Status = domainCheckStatusConnected
		rt.domainChecks.waited(domain, false, time.Now())
		rt.flagStaleIPv6(ctx, &resp, expected)
		return resp
	case result.resolved:
		resp.Status = domainCheckStatusResolvesElsewhere
	default:
		resp.Status = domainCheckStatusNotResolving
	}

	// Not connected from this server's point of view: say what this server's
	// resolver and public resolvers each answered, and report "propagating"
	// when the public answer is already right.
	local := resolverResult{Name: "this server", Addresses: result.resolvedHosts}
	if !result.resolved {
		local.Error = "not found"
	}
	resp.Resolvers = append(resp.Resolvers, local)
	lookup := rt.publicLookup
	if lookup == nil {
		lookup = queryPublicResolvers
	}
	pubCtx, cancel := context.WithTimeout(ctx, 2*domainCheckLookupTimeout)
	defer cancel()
	var public []resolverResult
	// Reserved test names never exist in public DNS, so asking resolvers only costs time.
	if !reservedTestDomain(domain) {
		public = lookup(pubCtx, wildcardProbeHost(domain))
	}
	for _, rr := range public {
		resp.Resolvers = append(resp.Resolvers, rr)
		if hostsOverlap(rr.Addresses, expected) {
			resp.Status = domainCheckStatusPropagating
		}
	}
	rt.applyDNSVerdict(ctx, &resp, domain, expected, result)
	rt.flagStaleIPv6(ctx, &resp, expected)
	return resp
}

// servedByTunnel is true when a tunnel owns the name and it resolves to Cloudflare's edge.
func (rt *Router) servedByTunnel(ctx context.Context, domain string, resolved []string) bool {
	if rt.tlsSnapshot(ctx).Owner(domain) != tlsowner.Tunnel {
		return false
	}
	edge := cloudflareips.Default()
	return slices.ContainsFunc(resolved, func(h string) bool {
		ip, err := netip.ParseAddr(h)
		return err == nil && edge.Contains(ip)
	})
}

// AbilityRead: reads live DNS state and performs no write.
func (rt *Router) handleCheckDomain(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	domain := strings.ToLower(strings.TrimSpace(r.PathValue("domain")))

	if err := rt.domainScopeExists(r.Context(), name); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return
		}
		rt.internalError(w, "api: check domain: get app failed", err, slog.String("name", name))
		return
	}
	if domain == "" {
		writeError(w, http.StatusBadRequest, "domain is required")
		return
	}

	expectedHost, inferred := advertisedHost(r, rt.advertisedPublicHost(r.Context()))
	resp := rt.runDomainCheckAgainst(r.Context(), domain, expectedHost, inferred, r.URL.Query().Get("refresh") == "true",
		rt.appPrivateTargets(r.Context(), name, domain))
	rt.enrichDomainCheck(r.Context(), &resp)
	writeJSON(w, http.StatusOK, resp)
}

// CheckDomainStatus exposes runDomainCheck to alerting's domain_health rule, using only the live server address since engine ticks have no Host header.
func (rt *Router) CheckDomainStatus(ctx context.Context, domain string) (string, error) {
	return rt.runDomainCheck(ctx, domain, rt.advertisedPublicHost(ctx)).Status, nil
}

// handleDomainDNSCheck handles GET and POST /api/v1/domains/{domain}/dns-check:
// the same lookup as the per-app check, addressed by domain alone. POST skips
// the short result cache. Only the safe resolver runs, never an HTTP fetch.
func (rt *Router) handleDomainDNSCheck(w http.ResponseWriter, r *http.Request) {
	app, domain := rt.diagnoseOwner(w, r)
	if app == "" {
		return
	}
	refresh := r.Method == http.MethodPost || r.URL.Query().Get("refresh") == "true"
	expectedHost, inferred := advertisedHost(r, rt.advertisedPublicHost(r.Context()))
	resp := rt.runDomainCheckOpts(r.Context(), domain, expectedHost, inferred, refresh)
	rt.enrichDomainCheck(r.Context(), &resp)
	writeJSON(w, http.StatusOK, resp)
}

// reservedTestDomain reports RFC 6761 names that no public resolver can answer.
func reservedTestDomain(domain string) bool {
	d := strings.TrimSuffix(strings.ToLower(domain), ".")
	for _, tld := range []string{"invalid", "test", "example", "localhost"} {
		if d == tld || strings.HasSuffix(d, "."+tld) {
			return true
		}
	}
	return false
}
