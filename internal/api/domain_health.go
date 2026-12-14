package api

import (
	"context"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	defaultDomainHealthTTLSecs     = 300
	defaultDomainHealthTimeoutSecs = 6
	domainHealthDialTimeout        = 3 * time.Second
	domainHealthMaxRedirects       = 3
	domainHealthBodyLimit          = 4096
	// domainHealthKeepFactor keeps a stale result around long enough to serve while a refresh runs.
	domainHealthKeepFactor = 12
)

type domainHealthEntry struct {
	checkedAt time.Time
	dns       bool
	https     bool
	reachable bool
	latencyMS int64
	// addrs are the sorted answers of the probe lookup, reused by the domain detail DNS section.
	addrs []string
}

var (
	domainHealthCache   hubReadCache[domainHealthEntry]
	domainHealthFlights singleflight.Group
	// domainHealthProbe is a variable so tests can run without the network.
	domainHealthProbe = probeDomainHealth
)

// probeDomainHealth resolves host and sends one HEAD over the guarded client.
func probeDomainHealth(ctx context.Context, host string, timeout time.Duration) domainHealthEntry {
	// ref: 9f9c2b94651b
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out := domainHealthEntry{checkedAt: time.Now().UTC()}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	out.dns = err == nil && len(addrs) > 0
	for _, a := range addrs {
		out.addrs = append(out.addrs, a.IP.String())
	}
	sort.Strings(out.addrs)
	if !out.dns {
		return out
	}
	c := newGuardedClient(guardedClientConfig{policy: platformimport.NetworkPolicy{}, dial: domainHealthDialTimeout, total: timeout, maxRedirects: domainHealthMaxRedirects})
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+host+"/", nil)
	if err != nil {
		return out
	}
	req.Header.Set("User-Agent", "levelrail-health/1")
	start := time.Now()
	resp, err := c.Do(req) //nolint:gosec // https only, host checked at dial time by the network policy
	if err != nil {
		return out
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, domainHealthBodyLimit))
	out.latencyMS = time.Since(start).Milliseconds()
	out.https = resp.TLS != nil
	out.reachable = resp.StatusCode < http.StatusInternalServerError
	return out
}

// domainHealthFor serves the stored probe and refreshes it behind the request when stale or missing.
func (rt *Router) domainHealthFor(ctx context.Context, host string) (e domainHealthEntry, found bool) {
	ttl := time.Duration(rt.settingInt(ctx, runtimesettings.KeyDomainsHealthProbeTTLSecs, defaultDomainHealthTTLSecs)) * time.Second
	e, found = domainHealthCache.get(host)
	if !found || time.Since(e.checkedAt) >= ttl {
		rt.startDomainHealthProbe(ctx, host, ttl)
	}
	return e, found
}

func (rt *Router) startDomainHealthProbe(ctx context.Context, host string, ttl time.Duration) {
	if !strings.Contains(host, ".") || !cloudflarePurgeHostRE.MatchString(host) {
		return
	}
	timeout := time.Duration(rt.settingInt(ctx, runtimesettings.KeyDomainsHealthProbeTimeoutSecs, defaultDomainHealthTimeoutSecs)) * time.Second
	maxEntries := rt.hubReadCacheMax(ctx)
	go func() {
		_, _, _ = domainHealthFlights.Do(host, func() (any, error) {
			bg, cancel := context.WithTimeout(context.Background(), timeout+faviconSlotWait)
			defer cancel()
			if !faviconSlot(bg) {
				return nil, nil
			}
			defer faviconRelease()
			domainHealthCache.put(host, domainHealthProbe(bg, host, timeout), ttl*domainHealthKeepFactor, maxEntries)
			return nil, nil
		})
	}()
}
