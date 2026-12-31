package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/cutoververify"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/tlsreport"
)

const (
	tlsReportMaxDomains = 100
	tlsReportWorkers    = 8
	tlsReportTimeout    = 60 * time.Second

	envTLSReportCacheTTL     = "APP_DOMAIN_TLS_REPORT_CACHE_TTL"
	defaultTLSReportCacheTTL = time.Minute
)

type tlsReportEntry struct {
	report cutoververify.TLSVersionReport
	at     time.Time
}

// tlsReportCache keeps one probe result per domain, so callers with different access share the
// handshakes and never each other's domain list.
type tlsReportCache struct {
	mu      sync.Mutex
	entries map[string]tlsReportEntry
	group   singleflight.Group
}

func (c *tlsReportCache) fresh(domain string, ttl time.Duration) (cutoververify.TLSVersionReport, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[domain]
	return e.report, ok && time.Since(e.at) < ttl
}

func (c *tlsReportCache) save(domain string, rep cutoververify.TLSVersionReport, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]tlsReportEntry{}
	}
	for d, e := range c.entries {
		if time.Since(e.at) >= ttl {
			delete(c.entries, d)
		}
	}
	c.entries[domain] = tlsReportEntry{report: rep, at: time.Now()}
}

// get returns the cached result or joins the one probe running for the domain. The probe outlives a
// caller that leaves, since others may be waiting on it; a probe that ran out of time is not cached.
func (c *tlsReportCache) get(ctx context.Context, domain string, ttl time.Duration, probe tlsreport.Probe) cutoververify.TLSVersionReport {
	if rep, ok := c.fresh(domain, ttl); ok {
		return rep
	}
	if ctx.Err() != nil {
		return cutoververify.TLSVersionReport{}
	}
	done := c.group.DoChan(domain, func() (any, error) {
		if rep, ok := c.fresh(domain, ttl); ok {
			return rep, nil
		}
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tlsReportTimeout)
		defer cancel()
		rep := probe(pctx, domain)
		if pctx.Err() == nil {
			c.save(domain, rep, ttl)
		}
		return rep, nil
	})
	select {
	case res := <-done:
		rep, _ := res.Val.(cutoververify.TLSVersionReport)
		return rep
	case <-ctx.Done():
		return cutoververify.TLSVersionReport{}
	}
}

type domainTLSReportResource struct {
	Domains   []tlsreport.Row `json:"domains"`
	PolicyMin string          `json:"policy_min"`
	Skipped   int             `json:"skipped"`
	CheckedAt time.Time       `json:"checked_at"`
}

// tlsReportTargets lists only the domains of apps the caller can see; no domain comes from the request.
func (rt *Router) tlsReportTargets(r *http.Request) ([]tlsreport.Target, error) {
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	owners, err := rt.domainOwners(r.Context())
	if err != nil {
		return nil, err
	}
	if st := rt.standaloneStore(); st != nil && canSee(standalone.Scope) {
		list, err := st.ListStandaloneDomains(r.Context())
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			key := strings.ToLower(d.Domain)
			owners[key] = append(owners[key], standalone.Scope)
		}
	}
	targets := []tlsreport.Target{}
	for domain, apps := range owners {
		if strings.Contains(domain, "*") {
			continue
		}
		if i := slices.IndexFunc(apps, canSee); i >= 0 {
			targets = append(targets, tlsreport.Target{Domain: domain, App: apps[i]})
		}
	}
	slices.SortFunc(targets, func(a, b tlsreport.Target) int { return strings.Compare(a.Domain, b.Domain) })
	return targets, nil
}

// handleDomainTLSReport handles GET /api/v1/domains/tls-report, probing through the pinned public-address dialer.
func (rt *Router) handleDomainTLSReport(w http.ResponseWriter, r *http.Request) {
	targets, err := rt.tlsReportTargets(r)
	if err != nil {
		rt.internalError(w, "api: domain tls report: targets", err)
		return
	}
	out := domainTLSReportResource{PolicyMin: "1.2", CheckedAt: time.Now().UTC()}
	if rt.runtimeSettings != nil {
		out.PolicyMin = rt.runtimeSettings.String(r.Context(), runtimesettings.KeyIngressTLSMinVersion)
	}
	if len(targets) > tlsReportMaxDomains {
		out.Skipped = len(targets) - tlsReportMaxDomains
		targets = targets[:tlsReportMaxDomains]
	}
	ctx, cancel := context.WithTimeout(r.Context(), tlsReportTimeout)
	defer cancel()
	prober := cutoververify.NetProber{Timeout: envDuration(envDomainDoctorProbeTimeout, defaultDomainDoctorProbe)}
	probe := func(ctx context.Context, domain string) cutoververify.TLSVersionReport {
		lctx, lcancel := context.WithTimeout(ctx, domainCheckLookupTimeout)
		defer lcancel()
		addrs, err := rt.lookupHost(lctx, domain)
		if err != nil || len(addrs) == 0 {
			return cutoververify.TLSVersionReport{}
		}
		return prober.TLSVersions(ctx, domain, addrs)
	}
	ttl := envDuration(envTLSReportCacheTTL, defaultTLSReportCacheTTL)
	cached := func(ctx context.Context, domain string) cutoververify.TLSVersionReport {
		return rt.traffic.tlsReports.get(ctx, domain, ttl, probe)
	}
	out.Domains = tlsreport.Run(ctx, targets, cached, out.PolicyMin, tlsReportWorkers, out.CheckedAt)
	writeJSON(w, http.StatusOK, out)
}
