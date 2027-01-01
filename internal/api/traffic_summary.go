package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/dnszones"
)

// Env knobs for the traffic summary.
const (
	envTrafficCertExpiryDays   = "APP_TRAFFIC_CERT_EXPIRY_DAYS"
	envTrafficSummaryCacheTTL  = "APP_TRAFFIC_SUMMARY_CACHE_TTL"
	defaultTrafficCertDays     = 30
	defaultTrafficSummaryCache = 5 * time.Second
)

// Domain classes counted by the summary, matching the dashboard taxonomy.
const (
	trafficClassLive           = "live"
	trafficClassWaiting        = "waiting"
	trafficClassPropagating    = "propagating"
	trafficClassNeedsAttention = "needs_attention"
	trafficClassNotSetUp       = "not_set_up"
	trafficClassPaused         = "paused"
	trafficClassUnknown        = "unknown"
)

// Signals listed as unavailable when the summary cannot work them out.
const (
	trafficSignalZones  = "zones_not_delegated"
	trafficSignalRoutes = "routes_with_errors"
)

// certSignal is a stored certificate's state for one hostname.
type certSignal struct {
	Issuer   string
	NotAfter time.Time
	Status   string
	Renewal  string
	Source   string
}

// domainSignals is the stored state classifyDomain decides from.
type domainSignals struct {
	CheckStatus string
	Maintenance bool
	Cert        *certSignal
	ACMEAction  string
	Upstream    bool
}

// classifyDomain follows the dashboard's status table, top to bottom.
func classifyDomain(s domainSignals) string {
	acmeFailing := s.ACMEAction != "" && s.ACMEAction != acmeActionWaitRetry
	switch {
	case s.Maintenance:
		return trafficClassPaused
	case s.Cert != nil && (s.Cert.Status == certStatusExpired || s.Cert.Renewal == alerting.CertRenewalStalled),
		acmeFailing,
		s.CheckStatus == domainCheckStatusResolvesElsewhere && !s.Upstream:
		return trafficClassNeedsAttention
	case s.CheckStatus == domainCheckStatusUnconfigured:
		return trafficClassNotSetUp
	case s.CheckStatus == domainCheckStatusNotResolving:
		return trafficClassWaiting
	case s.CheckStatus == domainCheckStatusPropagating:
		return trafficClassPropagating
	case s.CheckStatus == domainCheckStatusConnected, s.CheckStatus == domainCheckStatusResolvesElsewhere:
		return trafficClassLive
	}
	return trafficClassUnknown
}

const (
	certStatusExpired      = "expired"
	certStatusExpiringSoon = "expiring_soon"
)

type trafficDomainCounts struct {
	Total          int `json:"total"`
	Live           int `json:"live"`
	Waiting        int `json:"waiting"`
	Propagating    int `json:"propagating"`
	NeedsAttention int `json:"needs_attention"`
	NotSetUp       int `json:"not_set_up"`
	Paused         int `json:"paused"`
	Unknown        int `json:"unknown"`
}

type trafficCertCounts struct {
	WindowDays     int `json:"window_days"`
	Expiring       int `json:"expiring"`
	Expired        int `json:"expired"`
	RenewalFailing int `json:"renewal_failing"`
}

// trafficSummaryResource is GET /api/v1/traffic/summary's body.
type trafficSummaryResource struct {
	GeneratedAt         time.Time           `json:"generated_at"`
	Domains             trafficDomainCounts `json:"domains"`
	Certificates        trafficCertCounts   `json:"certificates"`
	DomainsNotResolving int                 `json:"domains_not_resolving"`
	ZonesNotDelegated   *int                `json:"zones_not_delegated,omitempty"`
	RoutesWithErrors    *int                `json:"routes_with_errors,omitempty"`
	Attention           int                 `json:"attention"`
	Unavailable         []string            `json:"unavailable,omitempty"`
}

// trafficDomainState is one classified domain inside a cached snapshot.
type trafficDomainState struct {
	Domain       string
	App          string
	Class        string
	CertExpiring bool
	CertExpired  bool
	CertFailing  bool
	RouteError   bool
}

type trafficSnapshot struct {
	at          time.Time
	windowDays  int
	domains     []trafficDomainState
	routesKnown bool
}

type zoneObservationKey struct{ provider, name string }

type zoneObservation struct {
	delegated string
	at        time.Time
}

// trafficSummaryCache keeps the last snapshot and the delegation answers the
// zone routes already looked up; visibility filtering runs per request.
type trafficSummaryCache struct {
	snap  *trafficSnapshot
	zones map[zoneObservationKey]zoneObservation
}

// recordDelegation remembers a zone's answer; a failed lookup keeps the last one.
func (t *trafficState) recordDelegation(provider, zone, delegated string) {
	if t == nil || delegated == dnszones.DelegatedUnknown {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.summary.zones == nil {
		t.summary.zones = map[zoneObservationKey]zoneObservation{}
	}
	t.summary.zones[zoneObservationKey{provider, strings.ToLower(zone)}] = zoneObservation{delegated: delegated, at: time.Now()}
}

// undelegatedZones lists zones no provider answers for; known is false when
// no zone has been checked recently.
func (t *trafficState) undelegatedZones(ttl time.Duration) (names []string, known bool) {
	if t == nil {
		return nil, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	undelegated := map[string]bool{}
	for k, o := range t.summary.zones {
		if time.Since(o.at) > ttl {
			delete(t.summary.zones, k)
			continue
		}
		prev, seen := undelegated[k.name]
		undelegated[k.name] = o.delegated == dnszones.DelegatedNo && (!seen || prev)
	}
	for name, bad := range undelegated {
		if bad {
			names = append(names, name)
		}
	}
	return names, len(undelegated) > 0
}

// routeErrorApps lists apps this server's ingress cannot reach, the same
// verdict GET /api/v1/network/proxy shows.
func (rt *Router) routeErrorApps(ctx context.Context) (map[string]bool, error) {
	services, err := rt.routeHeads(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	ctx = withMeshPathMemo(ctx)
	out := map[string]bool{}
	for _, svc := range services {
		if len(svc.Domains) == 0 {
			continue
		}
		if _, _, blocked := rt.remoteIngressBlock(ctx, svc); blocked {
			out[svc.Name] = true
		}
	}
	return out, nil
}

// certSignals maps every hostname a stored certificate covers to its state.
func (rt *Router) certSignals(ctx context.Context, window time.Duration, now time.Time) (map[string]certSignal, error) {
	infos, err := alerting.ListCertificates(ctx, rt.certs, window, now, rt.logger)
	if err != nil {
		return nil, fmt.Errorf("list certificates: %w", err)
	}
	var obs []alerting.CertExpiryObservation
	if rt.certObservations != nil {
		// Without observations a stalled renewal would read as healthy.
		if obs, err = rt.certObservations.ListAllCertExpiryObservations(ctx); err != nil {
			return nil, fmt.Errorf("list certificate observations: %w", err)
		}
	}
	renewal := alerting.CertRenewalStates(infos, obs, rt.certRenewalStalledThreshold, now)
	custom, err := rt.customTLSCertDomains(ctx)
	if err != nil {
		custom = map[string]bool{}
	}
	snap := rt.tlsSnapshot(ctx)
	out := map[string]certSignal{}
	for _, info := range infos {
		if snap.Suppressed(info.Domain) {
			continue
		}
		sig := certSignal{Issuer: info.Issuer, NotAfter: info.NotAfter, Status: info.Status, Renewal: renewal[info.Domain], Source: "acme"}
		if custom[strings.ToLower(info.Domain)] {
			sig.Source = "custom"
		}
		for _, name := range append([]string{info.Domain}, info.SANs...) {
			key := strings.ToLower(name)
			if prev, ok := out[key]; !ok || sig.NotAfter.After(prev.NotAfter) {
				out[key] = sig
			}
		}
	}
	for _, host := range snap.ProxyHosts() {
		if pc, ok := snap.ProxyCert(host); ok {
			out[host] = certSignal{
				Issuer: pc.Issuer, NotAfter: pc.NotAfter, Source: certSourceProxy,
				Status:  alerting.CertExpiryStatus(pc.NotAfter, now, window),
				Renewal: alerting.CertRenewalOK,
			}
		}
	}
	return out, nil
}

func (rt *Router) buildTrafficSnapshot(ctx context.Context, now time.Time) (*trafficSnapshot, error) {
	days := envInt(envTrafficCertExpiryDays, defaultTrafficCertDays)
	window := time.Duration(days) * 24 * time.Hour
	domains, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return nil, fmt.Errorf("list domains: %w", err)
	}
	certs, err := rt.certSignals(ctx, window, now)
	if err != nil {
		return nil, err
	}
	maintenance := map[string]bool{}
	if list, err := rt.domainMaintenance.ListDomainMaintenance(ctx); err == nil {
		for _, d := range list {
			maintenance[strings.ToLower(d)] = true
		}
	}
	tls := rt.tlsSnapshot(ctx)
	ec := enforcementContext{snap: tls}
	snap := &trafficSnapshot{at: now, windowDays: days}
	blocked, err := rt.routeErrorApps(ctx)
	if err != nil {
		rt.logger.Warn("api: traffic summary: routes unavailable", slog.String("error", err.Error()))
	}
	snap.routesKnown = err == nil
	for _, d := range domains {
		key := strings.ToLower(d.Domain)
		// A saved but unenforced maintenance flag must not count as maintenance.
		inMaintenance := maintenance[key] && ec.forDomain(key, true).Maintenance
		sig := domainSignals{Maintenance: inMaintenance, Upstream: tls.ProxyManaged(key)}
		if o, ok := rt.traffic.lastCheck(key); ok {
			sig.CheckStatus = o.Status
		}
		if c, ok := certs[key]; ok {
			sig.Cert = &c
		}
		if f := acmeFailureIn(tls, key); f != nil {
			sig.ACMEAction = f.Action
		}
		st := trafficDomainState{Domain: key, App: d.ServiceName, Class: classifyDomain(sig), RouteError: blocked[d.ServiceName]}
		if sig.Cert != nil {
			st.CertExpired = sig.Cert.Status == certStatusExpired
			st.CertExpiring = !st.CertExpired && sig.Cert.NotAfter.Before(now.Add(window))
			st.CertFailing = sig.Cert.Renewal == alerting.CertRenewalStalled
		}
		if sig.ACMEAction != "" && sig.ACMEAction != acmeActionWaitRetry {
			st.CertFailing = true
		}
		snap.domains = append(snap.domains, st)
	}
	return snap, nil
}

// trafficSnapshotCached rebuilds at most once per cache TTL.
func (rt *Router) trafficSnapshotCached(ctx context.Context) (*trafficSnapshot, error) {
	now := time.Now().UTC()
	ttl := envDuration(envTrafficSummaryCacheTTL, defaultTrafficSummaryCache)
	t := rt.traffic
	t.mu.Lock()
	snap := t.summary.snap
	t.mu.Unlock()
	if snap != nil && now.Sub(snap.at) < ttl {
		return snap, nil
	}
	snap, err := rt.buildTrafficSnapshot(ctx, now)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	t.summary.snap = snap
	t.mu.Unlock()
	return snap, nil
}

// summarize counts the snapshot's domains the caller may see.
func summarize(snap *trafficSnapshot, canSee func(string) bool) trafficSummaryResource {
	out := trafficSummaryResource{GeneratedAt: snap.at, Certificates: trafficCertCounts{WindowDays: snap.windowDays},
		Unavailable: []string{trafficSignalZones, trafficSignalRoutes}}
	routeErrors := 0
	if snap.routesKnown {
		out.RoutesWithErrors = &routeErrors
		out.Unavailable = []string{trafficSignalZones}
	}
	for _, d := range snap.domains {
		if !canSee(d.App) {
			continue
		}
		if d.RouteError {
			routeErrors++
		}
		out.Domains.Total++
		switch d.Class {
		case trafficClassLive:
			out.Domains.Live++
		case trafficClassWaiting:
			out.Domains.Waiting++
			out.DomainsNotResolving++
		case trafficClassPropagating:
			out.Domains.Propagating++
		case trafficClassNeedsAttention:
			out.Domains.NeedsAttention++
		case trafficClassNotSetUp:
			out.Domains.NotSetUp++
		case trafficClassPaused:
			out.Domains.Paused++
		default:
			out.Domains.Unknown++
		}
		if d.CertExpiring {
			out.Certificates.Expiring++
		}
		if d.CertExpired {
			out.Certificates.Expired++
		}
		if d.CertFailing {
			out.Certificates.RenewalFailing++
		}
	}
	out.Attention = out.Domains.NeedsAttention
	return out
}

// handleTrafficSummary handles GET /api/v1/traffic/summary: counts from
// stored state and the last known DNS checks, never network I/O.
func (rt *Router) handleTrafficSummary(w http.ResponseWriter, r *http.Request) {
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: traffic summary: visibility", err)
		return
	}
	snap, err := rt.trafficSnapshotCached(r.Context())
	if err != nil {
		rt.internalError(w, "api: traffic summary failed", err)
		return
	}
	out := summarize(snap, canSee)
	names, known := rt.traffic.undelegatedZones(rt.trafficZoneStateTTL(r.Context()))
	if known {
		count := 0
		for _, name := range names {
			ok, err := rt.callerSeesZone(r, name)
			if err != nil {
				rt.internalError(w, "api: traffic summary: zone visibility", err)
				return
			}
			if ok {
				count++
			}
		}
		out.ZonesNotDelegated = &count
		out.Unavailable = slices.DeleteFunc(out.Unavailable, func(s string) bool { return s == trafficSignalZones })
	}
	writeJSON(w, http.StatusOK, out)
}
