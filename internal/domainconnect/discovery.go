package domainconnect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Memory bound for the result cache, not a tunable.
const maxCacheEntries = 512

var dnsLabel = lazyre.New(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

type txtLookup func(ctx context.Context, name string) ([]string, error)

type cacheEntry struct {
	d       Discovery
	expires time.Time
}

// Discoverer finds the Domain Connect provider of a domain.
type Discoverer struct {
	fetch     *Fetcher
	lookupTXT txtLookup
	ttl       time.Duration
	timeout   time.Duration
	now       func() time.Time

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// NewDiscoverer builds a Discoverer from the domainconnect.* setting values.
func NewDiscoverer(cfg Config) (*Discoverer, error) {
	f, err := NewFetcher(cfg.DiscoveryTimeout, cfg.MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	if cfg.CacheTTL <= 0 {
		return nil, fmt.Errorf("%w: cache ttl is required", ErrBadInput)
	}
	return &Discoverer{
		fetch: f, ttl: cfg.CacheTTL, timeout: cfg.DiscoveryTimeout, now: time.Now,
		lookupTXT: net.DefaultResolver.LookupTXT, cache: map[string]cacheEntry{},
	}, nil
}

// NormalizeDomain lowercases and validates a public DNS name with at least two labels.
func NormalizeDomain(raw string) (string, error) {
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if d == "" || len(d) > 253 {
		return "", fmt.Errorf("%w: domain", ErrBadInput)
	}
	if _, err := netip.ParseAddr(d); err == nil {
		return "", fmt.Errorf("%w: IP literals are not domains", ErrBadInput)
	}
	labels := strings.Split(d, ".")
	if len(labels) < 2 {
		return "", fmt.Errorf("%w: domain needs at least two labels", ErrBadInput)
	}
	for _, l := range labels {
		if !dnsLabel.MatchString(l) {
			return "", fmt.Errorf("%w: label %q", ErrBadInput, l)
		}
	}
	return d, nil
}

// ZoneCandidates lists the names to try for the zone root, longest first,
// ending at the registrable domain (public suffix plus one label).
func ZoneCandidates(domain string) ([]string, error) {
	d, err := NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	root, err := publicsuffix.EffectiveTLDPlusOne(d)
	if err != nil {
		return nil, fmt.Errorf("%w: %s is a public suffix or has none", ErrBadInput, d)
	}
	var out []string
	for name := d; ; {
		out = append(out, name)
		if name == root {
			break
		}
		i := strings.IndexByte(name, '.')
		name = name[i+1:]
	}
	return out, nil
}

// parseProviderHost reads the _domainconnect TXT value: a host, optionally with a port and a path.
func parseProviderHost(txt string) (string, error) {
	v := strings.TrimSpace(txt)
	u, err := url.Parse("https://" + v)
	if err != nil || v == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" || strings.ContainsAny(v, " \t\\") {
		return "", ErrBadSettings
	}
	if _, err := netip.ParseAddr(u.Hostname()); err == nil {
		return "", ErrBadSettings
	}
	return strings.TrimSuffix(v, "/"), nil
}

func registrable(host string) string {
	h := strings.ToLower(host)
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	r, err := publicsuffix.EffectiveTLDPlusOne(h)
	if err != nil {
		return h
	}
	return r
}

// checkSyncURL requires https, a host name (never an IP) and the provider's own registrable domain.
func checkSyncURL(raw, providerHost string) error {
	u, err := checkURL(raw)
	if err != nil {
		return ErrBadSettings
	}
	if _, err := netip.ParseAddr(u.Hostname()); err == nil {
		return ErrBadSettings
	}
	ph := providerHost
	if pu, perr := url.Parse("https://" + providerHost); perr == nil && pu.Hostname() != "" {
		ph = pu.Hostname()
	}
	if registrable(u.Hostname()) != registrable(ph) {
		return fmt.Errorf("%w: sync url is on another domain", ErrBadSettings)
	}
	return nil
}

// Discover finds the provider for domain, walking up to the zone root.
// Results, including "no sync flow", are cached; errors are not.
func (d *Discoverer) Discover(ctx context.Context, domain string) (*Discovery, error) {
	cands, err := ZoneCandidates(domain)
	if err != nil {
		return nil, err
	}
	key := cands[0]
	if hit, ok := d.cached(key); ok {
		return &hit, nil
	}
	notHosted := false
	for _, zone := range cands {
		res, err := d.discoverZone(ctx, zone)
		switch {
		case err == nil:
			res.Domain = key
			if zone != key {
				res.Host = strings.TrimSuffix(key, "."+zone)
			}
			d.store(key, *res)
			return res, nil
		case errors.Is(err, ErrNotHosted):
			notHosted = true
		case errors.Is(err, ErrNotSupported):
		default:
			return nil, err
		}
	}
	if notHosted {
		return nil, ErrNotHosted
	}
	return nil, ErrNotSupported
}

func (d *Discoverer) discoverZone(ctx context.Context, zone string) (*Discovery, error) {
	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()
	txts, err := d.lookupTXT(ctx, "_domainconnect."+zone)
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			return nil, ErrNotSupported
		}
		return nil, err
	}
	if len(txts) == 0 {
		return nil, ErrNotSupported
	}
	host, err := parseProviderHost(txts[0])
	if err != nil {
		return nil, err
	}
	body, status, err := d.fetch.Get(ctx, "https://"+host+"/v2/"+zone+"/settings")
	if err != nil {
		return nil, err
	}
	if status == 404 {
		return nil, ErrNotHosted
	}
	if status != 200 {
		return nil, fmt.Errorf("%w: settings answered %d", ErrBadSettings, status)
	}
	var s providerSettings
	if err := json.Unmarshal(body, &s); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadSettings, err)
	}
	out := &Discovery{Zone: zone, ProviderID: s.ProviderID, ProviderName: strings.TrimSpace(s.ProviderName), URLAPI: s.URLAPI}
	if s.URLSyncUX == "" {
		return out, nil
	}
	if out.ProviderName == "" {
		return nil, fmt.Errorf("%w: provider name is missing", ErrBadSettings)
	}
	if err := checkSyncURL(s.URLSyncUX, host); err != nil {
		return nil, err
	}
	out.URLSyncUX = strings.TrimSuffix(s.URLSyncUX, "/")
	out.SyncAvailable = true
	return out, nil
}

func (d *Discoverer) cached(key string) (Discovery, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.cache[key]
	if !ok || !d.now().Before(e.expires) {
		delete(d.cache, key)
		return Discovery{}, false
	}
	return e.d, true
}

func (d *Discoverer) store(key string, v Discovery) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.cache) >= maxCacheEntries {
		now := d.now()
		for k, e := range d.cache {
			if !now.Before(e.expires) {
				delete(d.cache, k)
			}
		}
		if len(d.cache) >= maxCacheEntries {
			d.cache = map[string]cacheEntry{}
		}
	}
	d.cache[key] = cacheEntry{d: v, expires: d.now().Add(d.ttl)}
}
