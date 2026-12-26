package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/agentaddr"
	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/dnsleftover"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	leftoverReasonUsed = dnsleftover.ReasonUsed
	leftoverScanBudget = 2 * time.Minute
)

// leftoverStore is the part of the store no Router field exposes.
type leftoverStore interface {
	allEnvironmentDomainStore
	ServedHosts(ctx context.Context) ([]string, bool, error)
	GetDNSProviderDefault(ctx context.Context) (store.DNSProviderChoice, error)
	ListAppDNSProviders(ctx context.Context) (map[string]store.DNSProviderChoice, error)
	GetFixitSetting(ctx context.Context, key string) (string, bool, error)
}

// leftoverError keeps the message a caller may see apart from the cause, which
// can name zones the caller cannot see.
type leftoverError struct {
	public string
	err    error
}

func (e *leftoverError) Error() string { return e.public + ": " + e.err.Error() }
func (e *leftoverError) Unwrap() error { return e.err }

func (rt *Router) writeLeftoverError(w http.ResponseWriter, err error) {
	// ref: 103300ca116f
	rt.logger.Warn("api: dns leftovers check failed", slog.String("error", err.Error()))
	msg := "the check failed, so nothing is reported as a leftover"
	var le *leftoverError
	if errors.As(err, &le) {
		msg = le.public + ", so nothing is reported as a leftover"
	}
	writeError(w, http.StatusBadGateway, msg)
}

// leftoverHosts is every host this instance answers for.
type leftoverHosts struct {
	served []dnsleftover.Use
	bases  []string
}

func (h *leftoverHosts) add(kind, app string, hosts ...string) {
	for _, host := range hosts {
		if host = dnsleftover.Canonical(host); host != "" {
			h.served = append(h.served, dnsleftover.Use{Kind: kind, Host: host, App: app})
		}
	}
}

// addValues takes the host out of URLs, host:port pairs and mail addresses.
func (h *leftoverHosts) addValues(kind string, values ...string) {
	for _, v := range values {
		v = strings.TrimSpace(v)
		if u, err := url.Parse(v); err == nil && strings.Contains(v, "://") {
			v = u.Hostname()
		}
		v, _, _ = strings.Cut(v, "/")
		if _, after, ok := strings.Cut(v, "@"); ok {
			v = after
		}
		if host, _, err := net.SplitHostPort(v); err == nil {
			v = host
		}
		if strings.Contains(v, ".") && !strings.ContainsAny(v, " \t\n:") {
			h.add(kind, "", v)
		}
	}
}

func ignoreNoRows(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

// leftoverEnvHosts are environment values that name a host of this platform.
var leftoverEnvHosts = []string{"APP_DASHBOARD_URL", "APP_OIDC_ISSUER_URL", "APP_SMTP_HOST", "APP_ACME_DIRECTORY_URL"}

type leftoverSource struct {
	name string
	read func(rt *Router, ctx context.Context, db leftoverStore, h *leftoverHosts) error
}

// leftoverSources is the one list of places a served host can come from. A new
// kind of domain belongs here. Any error stops the whole answer.
var leftoverSources = []leftoverSource{
	{"app domains", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		rows, err := rt.domains.ListServiceDomains(ctx)
		for _, d := range rows {
			h.add("app", d.ServiceName, d.Domain)
		}
		return err
	}},
	{"environment domains", func(_ *Router, ctx context.Context, db leftoverStore, h *leftoverHosts) error {
		sets, err := db.ListAllServiceEnvironmentDomains(ctx)
		for app, byEnv := range sets {
			for _, hosts := range byEnv {
				h.add("app", app, hosts...)
			}
		}
		return err
	}},
	{"static sites", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		sites, err := rt.staticSites.ListStaticSites(ctx)
		for _, s := range sites {
			h.add("site", "", s.Domains...)
		}
		return err
	}},
	{"redirects", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		rows, err := rt.domainRedirect.ListDomainRedirects(ctx)
		for _, d := range rows {
			h.add("redirect", "", d.Domain)
		}
		return err
	}},
	{"parked domains", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		st := rt.parkedStore()
		if st == nil {
			return errors.New("not readable")
		}
		rows, err := st.ListParkedDomains(ctx)
		for _, d := range rows {
			h.add("parked", "", d.Domain)
		}
		return err
	}},
	{"standalone domains", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		st := rt.standaloneStore()
		if st == nil {
			return errors.New("not readable")
		}
		rows, err := st.ListStandaloneDomains(ctx)
		for _, d := range rows {
			h.add("standalone", "", d.Domain)
		}
		return err
	}},
	{"domains held by an app import", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		if rt.appImports == nil {
			return errors.New("not readable")
		}
		sessions, err := rt.appImports.ListAppImportSessions(ctx)
		if err != nil {
			return err
		}
		for _, sess := range sessions {
			items, err := rt.appImports.ListAppImportItems(ctx, sess.ID)
			if err != nil {
				return err
			}
			for _, it := range items {
				if it.State != store.AppImportRouted {
					h.add("import", "", it.Domains...)
				}
			}
		}
		return nil
	}},
	{"previews", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		previews, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
		if err != nil {
			return err
		}
		for _, p := range previews {
			h.add("preview", p.AppName, p.Domain)
		}
		settings, err := rt.previewEnvironments.ListPreviewAppSettings(ctx)
		for _, s := range settings {
			h.bases = append(h.bases, s.WildcardDomain)
		}
		return err
	}},
	{"platform hosts", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		hosts, err := rt.platformHostSet(ctx)
		for host := range hosts {
			h.add("platform", "", host)
		}
		return err
	}},
	{"dashboard and base domains", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		s, err := rt.ingressSettings.GetIngressSettings(ctx)
		if err != nil {
			return err
		}
		dash, err := rt.ingressSettings.GetDashboardURL(ctx)
		if err != nil {
			return err
		}
		h.addValues("dashboard", s.PrimaryDomain, s.DNSCNAMETarget, rt.publicHost, dash, rt.oidcIssuerURL)
		h.bases = append(h.bases, s.AppsBaseDomain, rt.previewDomainRaw(ctx))
		if rt.runtimeSettings != nil {
			h.bases = append(h.bases, rt.runtimeSettings.String(ctx, runtimesettings.KeyIngressLANDomain))
		}
		return nil
	}},
	{"agent addresses", func(rt *Router, ctx context.Context, db leftoverStore, h *leftoverHosts) error {
		// Servers may still dial a replaced address, so every remembered one is in use.
		known, err := agentaddr.Known(ctx, db, rt.doctorAgentAdvertiseHost)
		h.addValues("agents", append(known, rt.doctorAgentAdvertiseHost)...)
		return err
	}},
	{"email providers", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		providers, err := rt.emailProviders.ListEmailProviders(ctx)
		for _, p := range providers {
			h.addValues("settings", p.SMTPHost)
		}
		return err
	}},
	{"environment", func(_ *Router, _ context.Context, _ leftoverStore, h *leftoverHosts) error {
		for _, name := range leftoverEnvHosts {
			h.addValues("environment", os.Getenv(name))
		}
		return nil
	}},
	{"mail, registry, sign-in, vault and dashboard link settings", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		mail, err := rt.emailSettings.GetEmailSettings(ctx)
		if err = ignoreNoRows(err); err != nil {
			return err
		}
		obs, err := rt.observability.GetObservabilitySettings(ctx)
		if err = ignoreNoRows(err); err != nil {
			return err
		}
		vault, err := rt.vault.GetVaultSettings(ctx)
		if err = ignoreNoRows(err); err != nil {
			return err
		}
		h.addValues("settings", mail.SMTPHost, obs.ExternalDashboardURL, vault.Address)
		if rt.registry != nil {
			reg, err := rt.registry.GetRegistrySettings(ctx)
			if err = ignoreNoRows(err); err != nil {
				return err
			}
			h.addValues("settings", reg.Host, reg.ProxyRemoteURL)
		}
		providers, err := rt.oauthSettings.ListOAuthProviderSettings(ctx)
		for _, p := range providers {
			h.addValues("settings", p.IssuerURL)
		}
		return err
	}},
	{"backup storage endpoints", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		targets, err := rt.backupTargets.ListBackupTargets(ctx)
		for _, t := range targets {
			h.addValues("storage", t.Endpoint)
		}
		return err
	}},
	// Every text setting is read, so a new host name setting is covered on arrival.
	{"runtime settings", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		if rt.runtimeSettings == nil {
			return nil
		}
		for _, d := range runtimesettings.Definitions() {
			var values []string
			var err error
			switch d.Kind {
			case runtimesettings.KindString:
				var v string
				v, err = rt.runtimeSettings.StringChecked(ctx, d.Key)
				values = []string{v}
			case runtimesettings.KindStringList:
				values, err = rt.runtimeSettings.ListChecked(ctx, d.Key)
			default:
				continue
			}
			if err != nil {
				return err
			}
			h.addValues("settings", values...)
		}
		return nil
	}},
	{"DNS base domains", func(_ *Router, ctx context.Context, db leftoverStore, h *leftoverHosts) error {
		def, err := db.GetDNSProviderDefault(ctx)
		if err != nil {
			return err
		}
		h.bases = append(h.bases, def.CustomBaseDomain)
		apps, err := db.ListAppDNSProviders(ctx)
		for _, c := range apps {
			h.bases = append(h.bases, c.CustomBaseDomain)
		}
		return err
	}},
	{"ingress hosts", func(_ *Router, ctx context.Context, db leftoverStore, h *leftoverHosts) error {
		hosts, _, err := db.ServedHosts(ctx)
		h.add("ingress", "", hosts...)
		return err
	}},
	{"mail domains", func(rt *Router, ctx context.Context, _ leftoverStore, h *leftoverHosts) error {
		if rt.mail.boxes == nil {
			return nil
		}
		rows, err := rt.mail.boxes.ListMailDomains(ctx)
		for _, d := range rows {
			for _, p := range []string{"", "mail.", "autoconfig.", "autodiscover.", "mta-sts."} {
				h.add("mail", "", p+d.Domain)
			}
		}
		return err
	}},
}

// leftoverReleasedIPs are the addresses of servers destroyed here, minus any a
// live server, provision or this instance holds.
func (rt *Router) leftoverReleasedIPs(ctx context.Context, own []netip.Addr) ([]netip.Addr, error) {
	if rt.nodeProvisions == nil || rt.nodes == nil {
		return nil, errors.New("not readable")
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return nil, err
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	var gone, held []string
	for _, p := range rows {
		if p.Status == store.NodeProvisionStatusDestroyed {
			gone = append(gone, p.IPAddress)
		} else {
			held = append(held, p.IPAddress)
		}
	}
	for _, n := range nodes {
		host := n.Address
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		held = append(held, host)
	}
	live := append(dnsleftover.PublicAddresses(held), own...)
	return slices.DeleteFunc(dnsleftover.PublicAddresses(gone), func(a netip.Addr) bool { return slices.Contains(live, a) }), nil
}

// leftoverMailNames adds the names mail DNS setup wrote. Unlike mailLedgerKeys it fails on a read error.
func (rt *Router) leftoverMailNames(ctx context.Context, z dnszones.Zone, h *leftoverHosts) error {
	if rt.auditLog == nil {
		return nil
	}
	rows, err := rt.auditLog.ListAuditEntries(ctx, 1000, nil, store.AuditEntryFilter{Action: auditMailDNSApply, Search: z.ID + "#mail_dns "})
	if err != nil {
		return err
	}
	for _, row := range rows {
		_, subject, _ := strings.Cut(row.Path, "#")
		f := strings.Fields(subject)
		if row.StatusCode != http.StatusOK || !strings.HasPrefix(row.Path, dnsZoneAuditPrefix+z.ID+"#") || len(f) < 2 {
			continue
		}
		e, ok := parseMailLedger(row.Path, strings.TrimPrefix(f[1], "domain="))
		if !ok {
			continue
		}
		for _, a := range e.Records {
			if a.Action != "delete" {
				h.add("mail", "", dnszones.FQDN(dnszones.RelativeName(a.Name, z.Name), z.Name))
			}
		}
	}
	return nil
}

// leftoverRefs maps a zone key to the names its records point to.
type leftoverRefs map[string]map[string]bool

func leftoverZoneKey(provider, id string) string { return provider + "/" + id }

// union merges every zone's references except skip, plus the records given.
func (refs leftoverRefs) union(skip string, zone string, sets []dnszones.RecordSet) map[string]bool {
	out := leftoverTargets(sets, zone)
	for key, names := range refs {
		if key != skip {
			maps.Copy(out, names)
		}
	}
	return out
}

func leftoverTargets(sets []dnszones.RecordSet, zone string) map[string]bool {
	out := map[string]bool{}
	for _, s := range sets {
		for _, t := range dnsleftover.Targets(s, zone) {
			out[t] = true
		}
	}
	return out
}

// leftoverAccounts returns the Cloudflare accounts to read besides the zone
// providers. known is false when not all of them can be read for this caller.
func (rt *Router) leftoverAccounts(ctx context.Context) (accounts []cloudflarehub.ZoneAccount, known bool, err error) {
	if rt.cloudflareHub == nil {
		return nil, true, nil
	}
	if hub, ok := rt.cloudflareHub.(cloudflareAccountHub); ok {
		all, err := hub.AccountsWith(ctx, cloudflarehub.FeatureDNS)
		if err != nil {
			return nil, false, err
		}
		stored, err := hub.Accounts(ctx)
		if err != nil {
			return nil, false, err
		}
		// Expired, invalid and DNS-less accounts are left out without an error.
		if len(all) < len(stored) {
			return nil, false, nil
		}
		if !mayUseAddedAccounts(ctx) && slices.ContainsFunc(all, func(a cloudflarehub.ZoneAccount) bool { return !a.Primary }) {
			return nil, false, nil
		}
	}
	accounts, err = rt.usableDNSAccounts(ctx)
	return accounts, err == nil, err
}

// leftoverScan reads the references of every zone except skip.
func (rt *Router) leftoverScan(ctx context.Context, accounts []cloudflarehub.ZoneAccount, skip string) (leftoverRefs, error) {
	all, err := rt.zoneProviders(ctx)
	if err != nil {
		return nil, &leftoverError{"the DNS providers could not be read", err}
	}
	limit := 100
	if rt.runtimeSettings != nil {
		limit = rt.runtimeSettings.Int(ctx, runtimesettings.KeyDNSLeftoversMaxZones)
	}
	refs := leftoverRefs{}
	seen := map[string]bool{skip: true}
	read := func(name string, p dnszones.Provider) error {
		zones, err := p.ListZones(ctx)
		if err != nil {
			return &leftoverError{"the zone list of a DNS account could not be read", err}
		}
		for _, z := range zones {
			key := leftoverZoneKey(name, z.ID)
			if seen[key] {
				continue
			}
			if seen[key] = true; len(seen)-1 > limit {
				return &leftoverError{"there are more zones than the setting " + runtimesettings.KeyDNSLeftoversMaxZones + " allows", errors.New("zone limit")}
			}
			sets, err := p.ListRecordSets(ctx, z)
			if err != nil {
				return &leftoverError{"one of your DNS zones could not be read", fmt.Errorf("zone %s: %w", z.Name, err)}
			}
			refs[key] = leftoverTargets(sets, z.Name)
		}
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		if err := read(name, all[name]); err != nil {
			return nil, err
		}
	}
	for _, a := range accounts {
		if err := read(dnszones.ProviderCloudflare, newZoneClient(a.Token)); err != nil {
			return nil, err
		}
	}
	return refs, nil
}

// leftoverCache shares one scan between concurrent and repeated GETs.
type leftoverCache struct {
	group singleflight.Group
	mu    sync.Mutex
	at    time.Time
	refs  leftoverRefs
}

var leftoverCaches sync.Map // *Router to *leftoverCache

// cachedLeftoverScan is for reading only. A delete always scans again.
func (rt *Router) cachedLeftoverScan(ctx context.Context, accounts []cloudflarehub.ZoneAccount) (leftoverRefs, error) {
	v, _ := leftoverCaches.LoadOrStore(rt, &leftoverCache{})
	c, ok := v.(*leftoverCache)
	if !ok {
		return rt.leftoverScan(ctx, accounts, "")
	}
	ttl := time.Minute
	if rt.runtimeSettings != nil {
		ttl = time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDNSLeftoversCacheSecs)) * time.Second
	}
	res, err, _ := c.group.Do("scan", func() (any, error) {
		c.mu.Lock()
		refs, at := c.refs, c.at
		c.mu.Unlock()
		if refs != nil && time.Since(at) < ttl {
			return refs, nil
		}
		// Detached: a shared scan must not end with its first caller.
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), leftoverScanBudget)
		defer cancel()
		refs, err := rt.leftoverScan(sctx, accounts, "")
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.refs, c.at = refs, time.Now()
		c.mu.Unlock()
		return refs, nil
	})
	if err != nil {
		return nil, err
	}
	refs, ok := res.(leftoverRefs)
	if !ok {
		return nil, errors.New("api: dns leftovers: unexpected scan result")
	}
	return refs, nil
}

type leftoverResult struct {
	items []dnsleftover.Item
	addrs []string
	// releasedUnknown means deleted servers were unreadable, so none of their records are offered.
	releasedUnknown bool
	// zoneIsBase means automatic names cover the whole zone, so nothing can be offered.
	zoneIsBase bool
}

func zoneUnderBase(zone string, bases []string) bool {
	zone = dnsleftover.Canonical(zone)
	return slices.ContainsFunc(bases, func(b string) bool {
		b = strings.TrimPrefix(dnsleftover.Canonical(b), "*.")
		return b != "" && (zone == b || strings.HasSuffix(zone, "."+b))
	})
}

// leftoverCheck reads the zone and then every local source, in that order, so a
// domain added while the providers answered is still seen.
func (rt *Router) leftoverCheck(ctx context.Context, p dnszones.Provider, z dnszones.Zone, others leftoverRefs) (leftoverResult, error) {
	db, ok := rt.apps.(leftoverStore)
	if !ok || rt.domains == nil || rt.staticSites == nil || rt.domainRedirect == nil || rt.previewEnvironments == nil || rt.ingressSettings == nil {
		return leftoverResult{}, &leftoverError{"this server cannot list every kind of domain", errors.New("store missing")}
	}
	records, err := p.ListRecordSets(ctx, z)
	if err != nil {
		return leftoverResult{}, &leftoverError{"this zone could not be read", err}
	}
	// Only detected or saved addresses: what a host name resolves to may be a proxy shared with others.
	ips := dnsleftover.PublicAddresses(rt.detectedPublicIPs(ctx))
	var h leftoverHosts
	for _, src := range leftoverSources {
		if err := src.read(rt, ctx, db, &h); err != nil {
			return leftoverResult{}, &leftoverError{"could not read " + src.name, err}
		}
	}
	if err := rt.leftoverMailNames(ctx, z, &h); err != nil {
		return leftoverResult{}, &leftoverError{"could not read the mail DNS history", err}
	}
	released, err := rt.leftoverReleasedIPs(ctx, ips)
	releasedUnknown := err != nil
	if releasedUnknown {
		// Released addresses only add offers, so without them the rest of the check stands.
		rt.logger.Warn("api: dns leftovers: deleted servers not read", slog.String("error", err.Error()))
		released = nil
	}
	addrs := make([]string, 0, len(ips))
	for _, ip := range ips {
		addrs = append(addrs, ip.String())
	}
	refs := others.union(leftoverZoneKey(p.Name(), z.ID), z.Name, records)
	items := dnsleftover.Classify(dnsleftover.Input{
		Zone: z.Name, Records: records, Served: h.served, Bases: h.bases, Referenced: refs, PublicIPs: ips, ReleasedIPs: released,
	})
	return leftoverResult{items: items, addrs: addrs, releasedUnknown: releasedUnknown, zoneIsBase: zoneUnderBase(z.Name, h.bases)}, nil
}

type dnsLeftoverView struct {
	Name      string   `json:"name"`
	FQDN      string   `json:"fqdn"`
	Type      string   `json:"type"`
	Values    []string `json:"values"`
	Group     string   `json:"group"`
	Reason    string   `json:"reason"`
	UsedBy    string   `json:"used_by,omitempty"`
	App       string   `json:"app,omitempty"`
	Deletable bool     `json:"deletable"`
}

type dnsLeftoversResponse struct {
	Zone            string   `json:"zone"`
	Provider        string   `json:"provider"`
	AddressKnown    bool     `json:"address_known"`
	PublicAddresses []string `json:"public_addresses"`
	Restricted      bool     `json:"restricted"`
	// ReferencesChecked false means some zones are closed to this caller and nothing is offered.
	ReferencesChecked bool              `json:"references_checked"`
	ZoneIsBase        bool              `json:"zone_is_base"`
	ReleasedChecked   bool              `json:"released_checked"`
	Records           []dnsLeftoverView `json:"records"`
}

// handleDNSLeftovers lists DNS records of a zone that no app or service uses any more. A caller
// who does not see every app gets no owner for a name, except apps they can read.
func (rt *Router) handleDNSLeftovers(w http.ResponseWriter, r *http.Request) {
	p, z, ok := rt.requireZone(w, r)
	if !ok {
		return
	}
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: dns leftovers: resolve caller visibility", err)
		return
	}
	accounts, checked, err := rt.leftoverAccounts(r.Context())
	if err != nil {
		rt.writeLeftoverError(w, &leftoverError{"a Cloudflare account could not be read", err})
		return
	}
	others := leftoverRefs{}
	if checked {
		if others, err = rt.cachedLeftoverScan(r.Context(), accounts); err != nil {
			rt.writeLeftoverError(w, err)
			return
		}
	}
	found, err := rt.leftoverCheck(r.Context(), p, z, others)
	if err != nil {
		rt.writeLeftoverError(w, err)
		return
	}
	resp := dnsLeftoversResponse{
		Zone: z.Name, Provider: p.Name(), AddressKnown: len(found.addrs) > 0, PublicAddresses: found.addrs, ZoneIsBase: found.zoneIsBase,
		Restricted: filtered, ReferencesChecked: checked, ReleasedChecked: !found.releasedUnknown, Records: make([]dnsLeftoverView, 0, len(found.items)),
	}
	for _, it := range found.items {
		v := dnsLeftoverView{Name: it.Name, FQDN: it.FQDN, Type: it.Type, Values: it.Values, Group: it.Group, Reason: it.Reason, UsedBy: it.Kind, App: it.App, Deletable: checked && it.Deletable()}
		if filtered && (v.App == "" || !canRead(v.App)) {
			v.App, v.UsedBy = "", ""
		}
		// "Referenced" would say that a zone the caller may not see points here.
		if filtered && v.Reason == dnsleftover.ReasonReferenced {
			v.Reason = leftoverReasonUsed
		}
		resp.Records = append(resp.Records, v)
	}
	writeJSON(w, http.StatusOK, resp)
}
