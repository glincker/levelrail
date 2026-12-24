package ingress

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/certfallback"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/mailrecords"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tailnet"
)

type reachStore interface {
	ListDomainReach(ctx context.Context) ([]store.DomainReach, error)
	SaveDetectedReach(ctx context.Context, domain, mode, reason string) error
}

// WithAutoDNS01 lets detection pick DNS-01: behindNAT is false when unknown, and zone
// says whether the named DNS provider manages a host's zone. Both cache across passes.
func WithAutoDNS01(behindNAT func(context.Context) bool, zone func(ctx context.Context, provider, host string) domainreach.Zone) Option {
	return func(c *Controller) { c.behindNAT, c.dnsZone = behindNAT, zone }
}

// autoDNS01 gathers the facts for picking DNS-01 during one pass.
type autoDNS01 struct {
	c        *Controller
	provider string
	// pick names the provider for one host when several are connected; nil means provider.
	pick     func(host string) ingress.DNS01Provider
	suffixes []string
	// own are the hosts, possibly wildcards, that operator certificates cover.
	own []string
	nat *bool
}

// newAutoDNS01 is nil when DNS-01 cannot or need not be picked per host.
func (c *Controller) newAutoDNS01(ctx context.Context, s store.IngressSettings, p ingress.DNS01Provider, own []string) *autoDNS01 {
	name := dns01ProviderName(p)
	if name == "" || c.behindNAT == nil || c.dnsZone == nil || c.dns01AllHostsOn(ctx) || !s.EffectiveACMEEnabled() {
		return nil
	}
	return &autoDNS01{c: c, provider: name, suffixes: c.internalSuffixesNow(ctx), own: own}
}

func dns01ProviderName(p ingress.DNS01Provider) string {
	switch v := p.(type) {
	case ingress.CloudflareDNSProvider:
		return v.Name
	case ingress.Route53DNSProvider:
		return v.Name
	case ingress.GoogleCloudDNSProvider:
		return v.Name
	case ingress.TokenDNSProvider:
		return v.Name
	}
	return ""
}

// ownCertHosts lists the names operator certificates cover, uploaded per host or in the library.
func ownCertHosts(overrides []ingress.TLSCertificateOverride, library []ingress.LibraryCert) []string {
	var out []string
	for _, o := range overrides {
		out = append(out, o.Host)
	}
	for _, l := range library {
		out = append(out, l.SANs...)
	}
	return out
}

// caCouldNotConnect matches the CA's wording when ports 80 and 443 do not answer.
func caCouldNotConnect(msg string) bool {
	return strings.Contains(msg, "Timeout during connect") || strings.Contains(msg, "Connection refused")
}

// dns01OrderFailed reports a failure newer than the detection. A connect error or a canceled
// order belongs to the HTTP-01 attempt that DNS-01 replaced.
func dns01OrderFailed(f ingress.ACMEFailure, detectedAt time.Time) bool {
	// Detection times are stored in whole seconds.
	return f.At.Truncate(time.Second).After(detectedAt) && !caCouldNotConnect(f.Error) &&
		!strings.Contains(f.Error, context.Canceled.Error())
}

// fill sets the DNS-01 facts; the zone is only asked about when there is a reason to.
func (a *autoDNS01) fill(ctx context.Context, host string, detectedAt time.Time, f *domainreach.Facts) {
	if a == nil || f.PublicCert || f.ConnectorRouted || f.TailnetAddress || ingress.IsWildcardDomain(host) ||
		!ingress.ACMEIssuable(host, a.suffixes...) || domainreach.Covers(a.own, host) {
		return
	}
	fail, failed := ingress.DefaultACMEFailures().Get(host)
	switch f.Previous {
	case domainreach.DNS01:
		// With the zone elsewhere the host already used HTTP-01, so DNS-01 did not fail.
		f.DNS01Failed = failed && dns01OrderFailed(fail, detectedAt) && a.zone(ctx, host) != domainreach.ZoneNotManaged
		return
	case "", domainreach.Undetermined, domainreach.Direct:
	default:
		return
	}
	if f.PreviousReason == domainreach.ReasonDNS01Failed {
		return
	}
	f.PortsUnreachable = failed && caCouldNotConnect(fail.Error)
	if !f.PortsUnreachable {
		if a.nat == nil {
			nat := a.c.behindNAT(ctx)
			a.nat = &nat
		}
		f.BehindNAT = *a.nat
	}
	if f.BehindNAT || f.PortsUnreachable {
		f.ZoneManaged = a.zone(ctx, host) == domainreach.ZoneManaged
	}
}

func (a *autoDNS01) zone(ctx context.Context, host string) domainreach.Zone {
	name := a.provider
	if a.pick != nil {
		name = dns01ProviderName(a.pick(host))
	}
	return a.c.dnsZone(ctx, name, host)
}

const (
	defaultDelegationTTL    = 10 * time.Minute
	defaultDelegationRetry  = time.Minute
	defaultDelegationBudget = 2 * time.Second
)

// DelegationLimits bound the name server lookups that choose between DNS providers; zero means default.
type DelegationLimits struct {
	TTL, Retry, Budget time.Duration
}

// WithDelegationLimits is read on use, so a saved setting applies without a restart.
func WithDelegationLimits(fn func(context.Context) DelegationLimits) Option {
	return func(c *Controller) { c.delegationLimits = fn }
}

func (c *Controller) delegationLimitsNow(ctx context.Context) DelegationLimits {
	var l DelegationLimits
	if c.delegationLimits != nil {
		l = c.delegationLimits(ctx)
	}
	l.TTL = cmp.Or(l.TTL, defaultDelegationTTL)
	l.Retry = cmp.Or(l.Retry, defaultDelegationRetry)
	l.Budget = cmp.Or(l.Budget, defaultDelegationBudget)
	return l
}

// delegation is the provider public DNS names for a host, "" when it is none we know.
type delegation struct {
	provider string
	failed   bool
	at       time.Time
}

// delegations outlives the controller, which is rebuilt every pass.
var delegations sync.Map

// lookupNameServers is swapped in tests.
var lookupNameServers = func(ctx context.Context, host string) ([]string, error) {
	return dnszones.NetAuthorityResolver{}.LookupNS(ctx, host)
}

// delegatedProvider asks public DNS who serves host's zone. A failed lookup keeps the last
// answer, so an outage never moves a host to another provider.
func delegatedProvider(ctx context.Context, host string, lim DelegationLimits) string {
	v, _ := delegations.Load(host)
	last, seen := v.(delegation)
	wait := lim.TTL
	if last.failed {
		wait = lim.Retry
	}
	if ctx.Err() != nil || (seen && time.Since(last.at) < wait) {
		return last.provider
	}
	ns, err := lookupNameServers(ctx, host)
	next := delegation{provider: last.provider, failed: err != nil || len(ns) == 0, at: time.Now()}
	if !next.failed {
		next.provider = mailrecords.ClassifyNameservers(ns)
		if next.provider == mailrecords.HostGoogleCloud {
			next.provider = dnszones.ProviderGoogleCloud
		}
	}
	delegations.Store(host, next)
	return next.provider
}

// dnsProviderPicker returns the default provider and, when several are connected, a func
// that names the one holding a host's zone. Answers are kept for the pass.
func (c *Controller) dnsProviderPicker(ctx context.Context, list []ingress.DNS01Provider) (ingress.DNS01Provider, func(host string) ingress.DNS01Provider) {
	if len(list) == 0 {
		return nil, nil
	}
	if len(list) == 1 || c.dnsZone == nil {
		return list[0], nil
	}
	picked := map[string]ingress.DNS01Provider{}
	var deadline time.Time
	var lim DelegationLimits
	delegated := func(host string) string {
		if deadline.IsZero() {
			lim = c.delegationLimitsNow(ctx)
			deadline = time.Now().Add(lim.Budget)
		}
		lctx, cancel := context.WithDeadline(ctx, deadline)
		defer cancel()
		return delegatedProvider(lctx, host, lim)
	}
	return list[0], func(host string) ingress.DNS01Provider {
		key := strings.TrimPrefix(strings.ToLower(host), "*.")
		p, ok := picked[key]
		if !ok {
			p = c.pickDNSProvider(ctx, list, key, delegated)
			picked[key] = p
		}
		return p
	}
}

// pickDNSProvider chooses the provider that manages host's zone. Public DNS decides when
// that is not clear, and without an answer the first provider keeps the host.
func (c *Controller) pickDNSProvider(ctx context.Context, list []ingress.DNS01Provider, host string, delegated func(string) string) ingress.DNS01Provider {
	first := c.dnsZone(ctx, dns01ProviderName(list[0]), host)
	var managed ingress.DNS01Provider
	candidates := list[:1:1]
	for _, p := range list[1:] {
		switch c.dnsZone(ctx, dns01ProviderName(p), host) {
		case domainreach.ZoneManaged:
			if managed == nil {
				managed = p
			}
			candidates = append(candidates, p)
		case domainreach.ZoneUnknown:
			// A failed lookup is no reason to move a host the first provider serves.
			if first != domainreach.ZoneManaged {
				candidates = append(candidates, p)
			}
		}
	}
	if len(candidates) == 1 {
		return list[0]
	}
	name := delegated(host)
	if i := slices.IndexFunc(candidates, func(p ingress.DNS01Provider) bool { return dns01ProviderName(p) == name }); i >= 0 {
		return candidates[i]
	}
	if managed != nil && (first == domainreach.ZoneNotManaged || first == domainreach.ZoneInactive) {
		return managed
	}
	return list[0]
}

// orderableDNS01 drops detected hosts whose zone the provider in use definitely does not
// manage. A failed lookup keeps the host, and so does an operator's own choice.
func (c *Controller) orderableDNS01(ctx context.Context, hosts []string, auto *autoDNS01) []string {
	st, ok := c.store.(reachStore)
	if auto == nil || !ok || len(hosts) == 0 {
		return hosts
	}
	rows, err := st.ListDomainReach(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: list domain reach", slog.String("error", err.Error()))
		return hosts
	}
	detected := make(map[string]bool, len(rows))
	for _, r := range rows {
		detected[strings.ToLower(r.Domain)] = r.Override == "" && domainreach.Mode(r.Detected) == domainreach.DNS01
	}
	var out []string
	for _, h := range hosts {
		if key := strings.ToLower(h); detected[key] && auto.zone(ctx, key) == domainreach.ZoneNotManaged {
			c.issues.note(h, store.DomainCondDNS01Unavailable, store.DomainConditionDegraded,
				"the DNS provider in use does not manage this domain's zone, so HTTP-01 is used")
			continue
		}
		out = append(out, h)
	}
	return out
}

// applyReach adds tunnel and tailnet hosts to the internal-issuer list, so no public CA
// order is placed for them, and releases hosts overridden to direct or dns01.
func (c *Controller) applyReach(ctx context.Context, claimed map[string]string, internal []string, auto *autoDNS01) []string {
	// ref: 1886c3b57ca7
	st, ok := c.store.(reachStore)
	if !ok {
		return internal
	}
	list, err := st.ListDomainReach(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: list domain reach", slog.String("error", err.Error()))
		return internal
	}
	rows := make(map[string]store.DomainReach, len(list))
	for _, r := range list {
		rows[strings.ToLower(r.Domain)] = r
	}
	var routed []string
	if c.tunnelRoutes != nil {
		routed = c.tunnelRoutes(ctx)
	}
	// Published hosts are our own connector's routes, known before its log shows them.
	routed = append(routed, internal...)
	tailnetHosts := c.tailnetHosts(ctx, claimed, rows)
	public, known := c.publicCertHosts(ctx, auto != nil || len(routed) > 0 || len(tailnetHosts) > 0)

	for host := range claimed {
		key := strings.ToLower(host)
		row := rows[key]
		previous := domainreach.Mode(row.Detected)
		facts := domainreach.Facts{
			Previous: previous, PreviousReason: row.Reason, ConnectorRouted: domainreach.Covers(routed, key),
			// Unknown certificate state counts as present, so nothing valid is replaced.
			PublicCert: !known || public[key],
		}
		// A certificate that already works, such as one from DNS-01, stays.
		facts.TailnetAddress = tailnet.IsName(key) || (tailnetHosts[key] && !facts.PublicCert)
		if row.Override == "" {
			auto.fill(ctx, key, row.DetectedAt, &facts)
		}
		detected := domainreach.Detect(facts)
		// Modes that change the certificate path are stored, so the next pass and the API see them.
		stored := domainreach.Private(detected.Mode) || detected.Mode == domainreach.DNS01 ||
			previous == domainreach.Tailnet || previous == domainreach.DNS01
		if stored && previous != detected.Mode {
			if err := st.SaveDetectedReach(ctx, key, string(detected.Mode), detected.Reason); err != nil {
				c.logger.WarnContext(ctx, "ingress: save detected reach", slog.String("domain", key), slog.String("error", err.Error()))
			}
		}
		facts.Override = domainreach.Mode(row.Override)
		effective := domainreach.Detect(facts)
		same := func(h string) bool { return strings.EqualFold(h, host) }
		switch {
		case domainreach.Private(effective.Mode) && !slices.ContainsFunc(internal, same):
			internal = append(internal, host)
		case effective.Source == domainreach.SourceOverride && !domainreach.Private(effective.Mode):
			internal = slices.DeleteFunc(internal, same)
		}
	}
	return c.holdMissingNames(ctx, claimed, internal)
}

// publicCertHosts reports which hosts hold a public certificate; known is false when that cannot be read.
func (c *Controller) publicCertHosts(ctx context.Context, needed bool) (hosts map[string]bool, known bool) {
	st, ok := c.certStore.(certfallback.Store)
	if !needed || !ok {
		return nil, !needed || c.certStore == nil
	}
	hosts, err := certfallback.PublicHosts(ctx, st)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: read stored certificates", slog.String("error", err.Error()))
		return nil, false
	}
	return hosts, true
}
