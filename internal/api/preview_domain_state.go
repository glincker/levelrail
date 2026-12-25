package api

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/dnsrecords"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"golang.org/x/net/publicsuffix"
)

// previewDomainState holds the locks and cached provider answers for the preview domain.
type previewDomainState struct {
	setupMu sync.Mutex // one setup or disable at a time, so two requests cannot both write
	mu      sync.Mutex
	wild    previewWildcardEntry
	zone    previewZoneEntry
	warned  string
	refresh bool             // a background wildcard refresh is running
	now     func() time.Time // nil uses time.Now; tests stub it
	spawn   func(func())     // nil runs the ingress refresh in a goroutine; tests stub it
}

// previewWildcardEntry is the last provider answer for the wildcard record. found only changes on a
// definite answer, so a provider error never flips it.
type previewWildcardEntry struct {
	domain      string
	value       string
	found       bool
	confirmedAt time.Time
	triedAt     time.Time
}

type previewZoneEntry struct {
	domain string
	zone   dnsZoneResponse
	at     time.Time
}

func (s *previewDomainState) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (rt *Router) previewWildcardTTL(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return 0
	}
	return rt.runtimeSettings.Duration(ctx, runtimesettings.KeyPreviewsDomainStateTTL)
}

// previewDomainStructureError is why domain can never be a preview domain next to primary, or "".
func previewDomainStructureError(domain, primary string) string {
	if suffix, _ := publicsuffix.PublicSuffix(domain); suffix == domain {
		return "the preview domain must not be a public suffix"
	}
	primary = strings.ToLower(primary)
	if primary != "" && (domain == primary || strings.HasSuffix(primary, "."+domain)) {
		return "the preview domain must be a dedicated subdomain, not the primary domain or a parent of it"
	}
	return ""
}

// previewWildcardLookup reads the zone once. err is set only when the provider gave no answer, so
// a missing zone, no provider or an absent record are definite "not found".
func (rt *Router) previewWildcardLookup(ctx context.Context, domain string) (value string, found bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, dnsAutomationBudget())
	defer cancel()
	t, err := rt.resolveDNSTarget(ctx, "*."+domain)
	if errors.Is(err, dnsrecords.ErrZoneNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if t == nil {
		return "", false, nil
	}
	recs, err := t.Manager.GetRecords(ctx, t.Zone)
	if err != nil {
		return "", false, err
	}
	want := dnsrecords.RelativeName("*."+domain, t.Zone)
	for _, rec := range recs {
		rr := rec.RR()
		if strings.EqualFold(rr.Name, want) && (rr.Type == "A" || rr.Type == "AAAA" || rr.Type == "CNAME") {
			return rr.Data, true, nil
		}
	}
	return "", false, nil
}

// previewWildcardCached returns the wildcard record state. live forces a provider read (the ingress
// pass); otherwise a read within the state lifetime is reused. A provider error keeps the previous
// answer until it is older than the lifetime, a definite absence drops it at once.
func (rt *Router) previewWildcardCached(ctx context.Context, domain string, live bool) (string, bool) {
	ttl := rt.previewWildcardTTL(ctx)
	st := &rt.pdState
	st.mu.Lock()
	e := st.wild
	if e.domain != domain {
		e = previewWildcardEntry{domain: domain}
	}
	now := st.clock()
	fresh := !e.triedAt.IsZero() && now.Sub(e.triedAt) < ttl
	st.mu.Unlock()
	if live || !fresh {
		// The answer is shared by every caller, so it is read as the server, not as this caller.
		v, found, err := rt.previewWildcardLookup(asCloudflareSystem(ctx), domain)
		st.mu.Lock()
		now = st.clock()
		e.triedAt = now
		if err == nil {
			e.value, e.found, e.confirmedAt = v, found, now
		} else {
			rt.logger.Warn("api: preview domain: wildcard read failed, keeping the last state", slog.String("error", err.Error()))
		}
		st.wild = e
		st.mu.Unlock()
	}
	if e.found && now.Sub(e.confirmedAt) <= ttl {
		return e.value, true
	}
	return "", false
}

// previewWildcardForIngress answers from the cached state only, so an ingress pass never waits on
// the DNS provider. A background read (one at a time, bounded by dnsAutomationBudget) refreshes
// it once a third of the lifetime has passed, so a short outage still leaves the state in time.
func (rt *Router) previewWildcardForIngress(domain string) bool {
	ctx := context.Background()
	ttl := rt.previewWildcardTTL(ctx)
	st := &rt.pdState
	st.mu.Lock()
	e := st.wild
	now := st.clock()
	stale := e.domain != domain || e.triedAt.IsZero() || now.Sub(e.triedAt) >= ttl/3
	start := stale && !st.refresh
	if start {
		st.refresh = true
	}
	confirmed := e.domain == domain && e.found && now.Sub(e.confirmedAt) <= ttl
	st.mu.Unlock()
	if start {
		run := func() { rt.refreshPreviewWildcard(domain) }
		if st.spawn != nil {
			st.spawn(run)
		} else {
			go run()
		}
	}
	return confirmed
}

func (rt *Router) refreshPreviewWildcard(domain string) {
	defer func() {
		rt.pdState.mu.Lock()
		rt.pdState.refresh = false
		rt.pdState.mu.Unlock()
	}()
	rt.previewWildcardCached(context.Background(), domain, true)
}

// previewZoneCached is zoneLookup reused for the state lifetime, so a read token cannot drive provider calls.
func (rt *Router) previewZoneCached(ctx context.Context, domain string) dnsZoneResponse {
	ttl := rt.previewWildcardTTL(ctx)
	st := &rt.pdState
	st.mu.Lock()
	if z := st.zone; z.domain == domain && st.clock().Sub(z.at) < ttl {
		st.mu.Unlock()
		return z.zone
	}
	st.mu.Unlock()
	zone := rt.zoneLookup(ctx, domain)
	st.mu.Lock()
	st.zone = previewZoneEntry{domain: domain, zone: zone, at: st.clock()}
	st.mu.Unlock()
	return zone
}

// warnPreviewDomainOnce logs an ignored preview domain once per value.
func (rt *Router) warnPreviewDomainOnce(domain, why string) {
	st := &rt.pdState
	st.mu.Lock()
	seen := st.warned == domain
	st.warned = domain
	st.mu.Unlock()
	if !seen {
		rt.logger.Warn("api: preview domain: ignoring an unsafe previews.domain value", slog.String("domain", domain), slog.String("reason", why))
	}
}
