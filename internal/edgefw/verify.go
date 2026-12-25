package edgefw

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// VerifiedClient is a good bot or monitor. A request counts as verified only
// when the user agent matches and its address proves who it is: a listed
// range, or a reverse name under a listed domain that resolves back to it.
type VerifiedClient struct {
	Name        string   `json:"name"`
	UserAgent   string   `json:"user_agent"`
	DNSSuffixes []string `json:"dns_suffixes,omitempty"`
	Ranges      []string `json:"ranges,omitempty"`
}

// DefaultVerifiedClients are the search crawlers whose operators document
// reverse DNS as the way to recognize them.
func DefaultVerifiedClients() []VerifiedClient {
	return []VerifiedClient{
		{Name: "Google Search", UserAgent: "googlebot", DNSSuffixes: []string{"googlebot.com", "google.com"}},
		{Name: "Bing", UserAgent: "bingbot", DNSSuffixes: []string{"search.msn.com"}},
		{Name: "Apple", UserAgent: "applebot", DNSSuffixes: []string{"applebot.apple.com"}},
		{Name: "Yandex", UserAgent: "yandex", DNSSuffixes: []string{"yandex.ru", "yandex.net", "yandex.com"}},
		{Name: "Baidu", UserAgent: "baiduspider", DNSSuffixes: []string{"baidu.com", "baidu.jp"}},
	}
}

const (
	minVerifiedUA  = 3
	maxVerifySet   = 16
	minVerifyBits4 = 16
	minVerifyBits6 = 32
	verifyRetry    = time.Minute
)

func normalizeVerified(list []VerifiedClient) {
	for i := range list {
		c := &list[i]
		c.Name, c.UserAgent = strings.TrimSpace(c.Name), strings.TrimSpace(c.UserAgent)
		for j, d := range c.DNSSuffixes {
			c.DNSSuffixes[j] = strings.ToLower(strings.Trim(strings.TrimSpace(d), "."))
		}
		for j, r := range c.Ranges {
			c.Ranges[j] = strings.TrimSpace(r)
		}
	}
}

func validateVerified(v *verrs, list []VerifiedClient, limit int) {
	if len(list) > limit {
		v.add("verified_clients", "at most %d entries", limit)
		return
	}
	normalizeVerified(list)
	for i, c := range list {
		validateVerifiedClient(v, "verified_clients["+strconv.Itoa(i)+"]", c)
	}
}

func validateVerifiedClient(v *verrs, at string, c VerifiedClient) {
	if c.Name == "" || len(c.Name) > maxNameLen {
		v.add(at+".name", "use 1 to %d characters", maxNameLen)
	}
	if len(c.UserAgent) < minVerifiedUA || len(c.UserAgent) > 128 || !trafficpolicy.SafeHeaderValue(c.UserAgent) {
		v.add(at+".user_agent", "must be %d to 128 printable characters", minVerifiedUA)
	}
	if len(c.DNSSuffixes)+len(c.Ranges) == 0 {
		v.add(at+".dns_suffixes", "add a domain or an address range, a user agent alone proves nothing")
	}
	if len(c.DNSSuffixes) > maxVerifySet || len(c.Ranges) > maxVerifySet {
		v.add(at+".ranges", "at most %d domains and %d ranges", maxVerifySet, maxVerifySet)
	}
	for _, d := range c.DNSSuffixes {
		if !validHost(d) || !strings.Contains(d, ".") {
			v.add(at+".dns_suffixes", "%q must be a domain such as example.com", d)
		}
	}
	for _, r := range c.Ranges {
		p, err := trafficpolicy.ParseIPOrPrefix(r)
		if err != nil {
			v.add(at+".ranges", "%q must be an IP address or CIDR range", r)
			continue
		}
		if (p.Addr().Is4() && p.Bits() < minVerifyBits4) || (!p.Addr().Is4() && p.Bits() < minVerifyBits6) {
			v.add(at+".ranges", "%q is too wide, use /%d or narrower (/%d for IPv6)", r, minVerifyBits4, minVerifyBits6)
		}
	}
}

type verifiedMatcher struct {
	ua       string
	suffixes []string
	ranges   []netip.Prefix
}

type verifiedSet struct {
	list []verifiedMatcher
	// suffixes of every entry, so one cached answer serves all of them.
	suffixes []string
}

func compileVerified(s Settings) *verifiedSet {
	out := &verifiedSet{}
	if !s.VerifiedBots {
		return out
	}
	for _, c := range append(DefaultVerifiedClients(), s.VerifiedClients...) {
		m := verifiedMatcher{ua: strings.ToLower(c.UserAgent)}
		for _, d := range c.DNSSuffixes {
			m.suffixes = append(m.suffixes, strings.ToLower(d))
		}
		for _, r := range c.Ranges {
			if p, err := trafficpolicy.ParseIPOrPrefix(r); err == nil {
				m.ranges = append(m.ranges, p)
			}
		}
		out.list = append(out.list, m)
		out.suffixes = append(out.suffixes, m.suffixes...)
	}
	return out
}

func underSuffix(name string, suffixes []string) bool {
	return slices.ContainsFunc(suffixes, func(s string) bool { return name == s || strings.HasSuffix(name, "."+s) })
}

// Resolver is the part of net.Resolver verification needs.
type Resolver interface {
	LookupAddr(ctx context.Context, addr string) ([]string, error)
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

type verdictEntry struct {
	names []string
	until time.Time
}

// verifier confirms addresses by reverse then forward DNS in the background,
// so a request never waits on a lookup. Cache and concurrency are capped.
type verifier struct {
	mu       sync.Mutex
	lim      Limits
	resolver Resolver
	cache    map[netip.Addr]verdictEntry
	inflight map[netip.Addr]bool
}

func newVerifier(l Limits) *verifier {
	return &verifier{lim: l, resolver: net.DefaultResolver, cache: make(map[netip.Addr]verdictEntry), inflight: make(map[netip.Addr]bool)}
}

// SetResolver replaces the DNS resolver.
func (e *Engine) SetResolver(r Resolver) {
	e.verify.mu.Lock()
	e.verify.resolver = r
	e.verify.cache = make(map[netip.Addr]verdictEntry)
	e.verify.mu.Unlock()
}

func (v *verifier) names(ip netip.Addr, suffixes []string, now time.Time) []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if c, ok := v.cache[ip]; ok && now.Before(c.until) {
		return c.names
	}
	if v.inflight[ip] || len(v.inflight) >= v.lim.VerifyLookups {
		return nil
	}
	v.inflight[ip] = true
	go v.lookup(ip, suffixes, v.resolver, now)
	return nil
}

func (v *verifier) lookup(ip netip.Addr, suffixes []string, res Resolver, now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), v.lim.VerifyTimeout)
	defer cancel()
	names, ttl := confirm(ctx, res, ip, suffixes), v.lim.VerifyTTL
	if len(names) == 0 {
		ttl = verifyRetry
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.inflight, ip)
	if len(v.cache) >= v.lim.VerifyCache {
		v.makeRoom(now)
	}
	v.cache[ip] = verdictEntry{names: names, until: now.Add(ttl)}
}

// makeRoom drops expired and failed answers first, so spoofed user agents
// cannot push real crawlers out of the cache.
func (v *verifier) makeRoom(now time.Time) {
	for k, c := range v.cache {
		if !now.Before(c.until) || len(c.names) == 0 {
			delete(v.cache, k)
		}
	}
	for k := range v.cache {
		if len(v.cache) < v.lim.VerifyCache {
			return
		}
		delete(v.cache, k)
	}
}

// confirm returns ip's reverse names under suffixes that resolve back to ip.
func confirm(ctx context.Context, res Resolver, ip netip.Addr, suffixes []string) []string {
	ptrs, err := res.LookupAddr(ctx, ip.String())
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range ptrs[:min(len(ptrs), maxVerifySet)] {
		name := strings.ToLower(strings.TrimSuffix(p, "."))
		if !underSuffix(name, suffixes) {
			continue
		}
		addrs, err := res.LookupNetIP(ctx, "ip", name)
		if err != nil {
			continue
		}
		if slices.ContainsFunc(addrs, func(a netip.Addr) bool { return a.Unmap() == ip }) {
			out = append(out, name)
		}
	}
	return out
}

// Verified reports whether req comes from a known good bot or monitor. The
// first request of a new address answers false while DNS is checked.
func (e *Engine) Verified(req *Request, now time.Time) bool {
	set := e.verified.Load()
	if len(set.list) == 0 || !req.IP.IsValid() || req.UserAgent == "" {
		return false
	}
	ua := req.UserAgent[:min(len(req.UserAgent), maxUA)]
	for i := range set.list {
		m := &set.list[i]
		if !containsFold(ua, m.ua) {
			continue
		}
		if slices.ContainsFunc(m.ranges, func(p netip.Prefix) bool { return p.Contains(req.IP) }) {
			return true
		}
		if len(m.suffixes) == 0 {
			continue
		}
		if slices.ContainsFunc(e.verify.names(req.IP, set.suffixes, now), func(n string) bool { return underSuffix(n, m.suffixes) }) {
			return true
		}
	}
	return false
}
