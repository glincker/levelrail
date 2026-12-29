package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// overviewActivityLimit is the contract size of the activity strip; the fetch is wider so hidden rows do not shrink it.
	overviewActivityLimit = 8
	overviewActivityFetch = overviewActivityLimit * 4
	// overviewDriftFetch matches the drift list page, the most open items one read counts.
	overviewDriftFetch = 500
	// overviewCertCap keeps the expiring list short enough for a dashboard card.
	overviewCertCap = 50

	defaultCertWarnDays = 30

	overviewHealthOK            = "ok"
	overviewHealthDegraded      = "degraded"
	overviewHealthDown          = "down"
	overviewHealthNotConnected  = "not_connected"
	overviewPostureProtected    = "protected"
	overviewPosturePartial      = "partial"
	overviewPostureOpen         = "open"
	overviewPostureUnknown      = "unknown"
	overviewCertKindEdge        = "edge"
	overviewCertKindOrigin      = "origin"
	overviewSourceCloudflareKey = "cloudflare"
)

type overviewToken struct {
	Valid     bool    `json:"valid"`
	ExpiresAt *string `json:"expires_at"`
}

type overviewHealth struct {
	Status     string        `json:"status"`
	Token      overviewToken `json:"token"`
	LastSyncAt *string       `json:"last_sync_at"`
}

type overviewDriftKinds struct {
	DNS    int `json:"dns"`
	Tunnel int `json:"tunnel"`
	Access int `json:"access"`
}

type overviewDriftOut struct {
	Total  int                `json:"total"`
	ByKind overviewDriftKinds `json:"by_kind"`
}

type overviewProtect struct {
	Posture     string `json:"posture"`
	AppsOpen    int    `json:"apps_open"`
	AppsProtect int    `json:"apps_protected"`
}

type overviewCert struct {
	ID        string `json:"id"`
	Hostname  string `json:"hostname"`
	Kind      string `json:"kind"`
	ExpiresAt string `json:"expires_at"`
	zone      string
	at        time.Time
}

type overviewCerts struct {
	Expiring []overviewCert `json:"expiring"`
	WarnDays int            `json:"warn_days"`
}

type overviewActivity struct {
	ID     string `json:"id"`
	At     string `json:"at"`
	By     string `json:"by"`
	Action string `json:"action"`
	Target string `json:"target"`
	Result string `json:"result"`
	zone   string
}

type cloudflareOverview struct {
	Health   overviewHealth     `json:"health"`
	Drift    overviewDriftOut   `json:"drift"`
	Protect  overviewProtect    `json:"protect"`
	Certs    overviewCerts      `json:"certs"`
	Activity []overviewActivity `json:"activity"`
	// SectionErrors names every section that timed out or failed; the section itself is then empty, never null.
	SectionErrors map[string]string `json:"section_errors"`
}

// overviewDriftItem is one open drift row kept with its zone so each caller counts only what they may see.
type overviewDriftItem struct{ kind, zone string }

// overviewData is what one source pass reads; it is cached per caller and still carries the zone ids.
type overviewData struct {
	health   overviewHealth
	drift    []overviewDriftItem
	protect  overviewProtect
	certs    []overviewCert
	warnDays int
	activity []overviewActivity
	errs     map[string]string
	// connected is set by the health section and gates the certificate read.
	connected bool
}

var cloudflareOverviewReads hubReadCache[overviewData]

// overviewCaller holds one caller's standing so each section can be decided without reloading grants.
type overviewCaller struct {
	rt       *Router
	ctx      context.Context
	ptype    string
	pid      string
	root     bool
	token    bool
	abils    []string
	grants   []store.CloudflareGrant
	policies []store.Policy
	now      time.Time
	standing bool
}

func (rt *Router) overviewCallerFor(r *http.Request) (*overviewCaller, error) {
	// ref: 480cd3fe9b9d
	ptype, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return nil, err
	}
	c := &overviewCaller{rt: rt, ctx: r.Context(), ptype: ptype, pid: pid, root: hasAbility(abilities, AbilityRoot),
		token: ptype == store.PrincipalTypeToken, abils: abilities, now: time.Now().UTC()}
	c.standing = c.root
	if c.policies, err = rt.cloudflarePoliciesFor(r.Context(), ptype, pid); err != nil {
		return nil, err
	}
	if !c.root {
		if db, ok := rt.cloudflareGrantStore(); ok {
			if c.grants, err = rt.cloudflareGrantsFor(r.Context(), db, ptype, pid); err != nil {
				return nil, err
			}
			c.standing = c.holdsView() && !c.deniedView(store.CloudflareScope{})
		}
	}
	return c, nil
}

// can applies the same order as the route gate: explicit deny first, then root, then the live grants.
func (c *overviewCaller) can(action string, sc store.CloudflareScope) bool {
	ability := cloudflareActionAbility(action)
	denied := c.deniedAbility(ability, sc)
	if !c.root && !denied && c.token && !hasAbility(c.abils, ability) {
		return false
	}
	return authorizeCloudflare(cloudflareAuthzInput{Action: action, Scope: sc, Now: c.now, Root: c.root, Denied: denied, Grants: c.grants}).Allowed
}

// deniedAbility evaluates the policies loaded once for this request, never the store.
func (c *overviewCaller) deniedAbility(ability string, sc store.CloudflareScope) bool {
	matched, allowed := evaluatePolicies(c.policies, ability, cloudflareIAMResource(sc), cloudflareIAMAncestors(sc)...)
	return matched && !allowed
}

func (c *overviewCaller) deniedView(sc store.CloudflareScope) bool {
	return c.deniedAbility(cloudflareActionAbility(store.CloudflareActionView), sc)
}

// holdsView reports a live grant carrying view on any scope, so area or zone holders still get a page.
func (c *overviewCaller) holdsView() bool {
	return slices.ContainsFunc(c.grants, func(g store.CloudflareGrant) bool {
		return (g.ExpiresAt == nil || c.now.Before(*g.ExpiresAt)) && slices.Contains(g.Actions, store.CloudflareActionView)
	})
}

// viewsAnyEdge is true for account-wide edge view or a view grant on at least one zone.
func (c *overviewCaller) viewsAnyEdge() bool {
	if c.root || c.can(store.CloudflareActionView, store.CloudflareScope{Area: "edge"}) {
		return true
	}
	return slices.ContainsFunc(c.grants, func(g store.CloudflareGrant) bool {
		sc, err := store.ParseCloudflareScope(g.Scope)
		live := g.ExpiresAt == nil || c.now.Before(*g.ExpiresAt)
		return err == nil && live && sc.Zone != "" && (sc.Area == "" || sc.Area == "edge") && slices.Contains(g.Actions, store.CloudflareActionView)
	})
}

// overviewBufferedResponse lets an existing list handler be reused as a source without writing to the client.
type overviewBufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *overviewBufferedResponse) Header() http.Header         { return b.header }
func (b *overviewBufferedResponse) Write(p []byte) (int, error) { return b.body.Write(p) }
func (b *overviewBufferedResponse) WriteHeader(status int)      { b.status = status }

func (rt *Router) handleGetCloudflareOverview(w http.ResponseWriter, r *http.Request) {
	caller, err := rt.overviewCallerFor(r)
	if err != nil {
		rt.internalError(w, "api: cloudflare overview: resolve caller", err)
		return
	}
	if !caller.standing {
		writeCloudflareError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	ctx := r.Context()
	key := cloudflareConsoleBase + "|overview|" + rt.cloudflareAccountID(ctx) + "|" + caller.ptype + "|" + caller.pid
	data, err := cloudflareOverviewReads.load(key, rt.workersReadCacheTTL(ctx), rt.hubReadCacheMax(ctx), func() (overviewData, error) {
		return rt.buildOverview(r.Clone(context.WithoutCancel(ctx)), caller), nil
	})
	if err != nil {
		rt.internalError(w, "api: cloudflare overview", err)
		return
	}
	if len(data.errs) > 0 {
		// A timed out section must not stay for a whole TTL; the read layer keeps it only for the breaker cooldown.
		cloudflareOverviewReads.drop(key)
	}
	writeJSON(w, http.StatusOK, rt.projectOverview(caller, data))
}

func newOverviewData(warnDays int) overviewData {
	return overviewData{
		health:   overviewHealth{Status: overviewHealthOK},
		protect:  overviewProtect{Posture: overviewPostureUnknown},
		warnDays: warnDays,
		drift:    []overviewDriftItem{},
		certs:    []overviewCert{},
		activity: []overviewActivity{},
		errs:     map[string]string{},
	}
}

type overviewRun struct {
	s        overviewData
	degraded bool
	timedOut bool
}

// startOverviewSection runs one source on its own scratch data under the section timeout, so a slow source never blocks or corrupts the others.
func startOverviewSection(r *http.Request, timeout time.Duration, warnDays int, fn func(rq *http.Request, s *overviewData, degraded *bool)) func() overviewRun {
	sctx, cancel := context.WithTimeout(r.Context(), timeout)
	done := make(chan overviewRun, 1)
	go func() {
		defer cancel()
		run := overviewRun{s: newOverviewData(warnDays)}
		fn(r.Clone(sctx), &run.s, &run.degraded)
		// A source that gave up at the deadline is slow, not broken.
		run.timedOut = run.degraded && errors.Is(sctx.Err(), context.DeadlineExceeded)
		done <- run
	}()
	return func() overviewRun {
		select {
		case run := <-done:
			return run
		case <-sctx.Done():
			select {
			case run := <-done:
				return run
			default:
				return overviewRun{timedOut: true}
			}
		}
	}
}

// buildOverview reads every source concurrently; a failing or slow source marks health degraded, leaves its section empty and is named in errs.
func (rt *Router) buildOverview(r *http.Request, caller *overviewCaller) overviewData {
	ctx := r.Context()
	timeout := rt.cloudflareSectionTimeout(ctx)
	warn := min(max(rt.settingInt(ctx, runtimesettings.KeyCloudflareCertWarnDays, defaultCertWarnDays), 1), 365)
	d := newOverviewData(warn)
	degraded := false
	note := func(name string, run overviewRun) bool {
		switch {
		case run.timedOut:
			d.errs[name], degraded = "timeout", true
		case run.degraded:
			d.errs[name], degraded = "unavailable", true
		default:
			return true
		}
		return false
	}
	health := startOverviewSection(r, timeout, warn, func(rq *http.Request, s *overviewData, deg *bool) {
		s.connected = rt.overviewHealth(rq.Context(), &s.health, deg)
	})
	drift := startOverviewSection(r, timeout, warn, func(rq *http.Request, s *overviewData, deg *bool) { rt.overviewDrift(rq.Context(), s, deg) })
	activity := startOverviewSection(r, timeout, warn, func(rq *http.Request, s *overviewData, deg *bool) { rt.overviewActivity(rq.Context(), s, deg) })
	var protect func() overviewRun
	if caller.root {
		protect = startOverviewSection(r, timeout, warn, func(rq *http.Request, s *overviewData, deg *bool) { rt.overviewProtect(rq, s, deg) })
	}
	hr := health()
	note("health", hr)
	connected := hr.s.connected
	d.health.Token = hr.s.health.Token
	var certs func() overviewRun
	if connected && caller.viewsAnyEdge() {
		certs = startOverviewSection(r, timeout, warn, func(rq *http.Request, s *overviewData, deg *bool) { rt.overviewCerts(rq, s, deg) })
	}
	if dr := drift(); note("drift", dr) {
		d.drift, d.health.LastSyncAt = dr.s.drift, dr.s.health.LastSyncAt
	}
	if ar := activity(); note("activity", ar) {
		d.activity = ar.s.activity
	}
	if protect != nil {
		if pr := protect(); note("protect", pr) {
			d.protect = pr.s.protect
		}
	}
	if certs != nil {
		switch cr := certs(); {
		case cr.timedOut:
			// Accounts with many zones outlast the deadline; the read finishes and fills the cache, so health stands.
			d.errs["certs"] = "timeout"
		case note("certs", cr):
			d.certs = cr.s.certs
		}
	}
	switch {
	case hr.timedOut:
		d.health.Status = overviewHealthDegraded
	case !connected:
		d.health.Status = overviewHealthNotConnected
	case !d.health.Token.Valid:
		d.health.Status = overviewHealthDown
	case degraded:
		d.health.Status = overviewHealthDegraded
	}
	return d
}

// overviewHealth fills the token block and reports whether a token is stored.
func (rt *Router) overviewHealth(ctx context.Context, h *overviewHealth, degraded *bool) bool {
	if rt.cloudflareHub == nil {
		return false
	}
	st, err := rt.cloudflareHub.Status(ctx)
	if err != nil {
		if !errors.Is(err, cloudflarehub.ErrNotConnected) {
			*degraded = true
		}
		return false
	}
	if !st.Connected {
		return false
	}
	if st.Check != nil {
		h.Token.Valid = st.Check.Valid
		if st.Check.ExpiresAt != nil {
			e := st.Check.ExpiresAt.UTC().Format(time.RFC3339)
			h.Token.ExpiresAt = &e
		}
	}
	return true
}

func (rt *Router) overviewDrift(ctx context.Context, d *overviewData, degraded *bool) {
	inv := rt.cloudflareInventory
	if inv == nil {
		*degraded = true
		return
	}
	items, _, err := inv.ListHubInventory(ctx, cloudflareScope(), store.HubInventoryFilter{Drift: store.HubDriftOpen, Limit: overviewDriftFetch})
	if err != nil {
		rt.logger.Warn("api: cloudflare overview drift read failed", "error", err.Error())
		*degraded = true
		return
	}
	for _, it := range items {
		d.drift = append(d.drift, overviewDriftItem{kind: it.Kind, zone: it.ZoneID})
	}
	if _, last, err := inv.LatestHubSyncRuns(ctx, cloudflareScope()); err != nil {
		*degraded = true
	} else if !last.IsZero() {
		s := last.UTC().Format(time.RFC3339)
		d.health.LastSyncAt = &s
	}
}

// overviewCertRow and overviewCertZoneRows read only the expiry fields of the list handler's own output,
// so the per-app install references it also carries are never decoded here.
type overviewCertRow struct {
	ID        string   `json:"id"`
	Hosts     []string `json:"hosts"`
	ExpiresAt string   `json:"expires_at"`
}

type overviewCertZoneRows struct {
	ZoneID string            `json:"zone_id"`
	Zone   string            `json:"zone"`
	Edge   []overviewCertRow `json:"edge"`
	Origin []overviewCertRow `json:"origin"`
}

type overviewCertListRows struct {
	Zones   []overviewCertZoneRows `json:"zones"`
	Sources map[string]string      `json:"sources"`
}

// overviewCerts reuses the certificate list handler so source states and zone denies stay in one place.
func (rt *Router) overviewCerts(r *http.Request, d *overviewData, degraded *bool) {
	req := r.Clone(r.Context())
	req.Method = http.MethodGet
	u := *r.URL
	u.Path, u.RawQuery = "/api/v1/cloudflare/certificates", ""
	req.URL = &u
	req.Header.Del("If-None-Match")
	rec := &overviewBufferedResponse{header: http.Header{}, status: http.StatusOK}
	// Through the read layer so a slow certificate list is fetched once and shared with the certificates page.
	rt.hubRead("certs", rt.handleListCloudflareCertificates)(rec, req)
	var list overviewCertListRows
	if rec.status != http.StatusOK || json.Unmarshal(rec.body.Bytes(), &list) != nil {
		*degraded = true
		return
	}
	if s := list.Sources[overviewSourceCloudflareKey]; s != "ok" && s != "not_connected" {
		*degraded = true
	}
	horizon := time.Now().UTC().Add(time.Duration(d.warnDays) * 24 * time.Hour)
	add := func(zone, id, host, kind, exp string) {
		at, err := time.Parse(time.RFC3339, exp)
		if err != nil || at.After(horizon) {
			return
		}
		d.certs = append(d.certs, overviewCert{ID: id, Hostname: host, Kind: kind, ExpiresAt: at.UTC().Format(time.RFC3339), zone: zone, at: at})
	}
	for _, z := range list.Zones {
		for _, e := range z.Edge {
			add(z.ZoneID, e.ID, firstHost(e.Hosts, z.Zone), overviewCertKindEdge, e.ExpiresAt)
		}
		for _, o := range z.Origin {
			add(z.ZoneID, o.ID, firstHost(o.Hosts, z.Zone), overviewCertKindOrigin, o.ExpiresAt)
		}
	}
	sort.SliceStable(d.certs, func(i, j int) bool { return d.certs[i].at.Before(d.certs[j].at) })
}

func firstHost(hosts []string, fallback string) string {
	if len(hosts) > 0 {
		return hosts[0]
	}
	return fallback
}

// overviewActivity takes the newest local rows only: the overview must not wait on Cloudflare's audit log.
func (rt *Router) overviewActivity(ctx context.Context, d *overviewData, degraded *bool) {
	q := cloudflareActivityQuery{areas: map[string]bool{}, limit: overviewActivityFetch, localOnly: true}
	items, _, sources := rt.collectCloudflareActivity(ctx, q, overviewActivityFetch)
	if sources["levelrail"] != "ok" {
		*degraded = true
	}
	for _, it := range items {
		d.activity = append(d.activity, overviewActivity{ID: it.ID, At: it.At, By: it.By, Action: it.Action, Target: it.Target, Result: it.Result, zone: it.ZoneID})
	}
}

// overviewProtect classifies every app that has a hostname or open ports through the same detection the protect status uses.
func (rt *Router) overviewProtect(r *http.Request, d *overviewData, degraded *bool) {
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		*degraded = true
		return
	}
	var open, protected, counted int
	accessChecked := false
	for _, svc := range svcs {
		host, ports, err := rt.protectTarget(r.Context(), cloudflarehub.ProtectTargetApp, svc.Name)
		if err != nil {
			*degraded = true
			continue
		}
		if host == "" && len(ports) == 0 {
			continue
		}
		facts := rt.protectFacts(r, cloudflarehub.ProtectTargetApp, svc.Name, host, ports)
		accessChecked = accessChecked || facts.AccessChecked
		st := cloudflarehub.DetectProtect(facts)
		counted++
		switch {
		case len(ports) > 0 && !st.Exposure.BehindAccess:
			open++
		case len(ports) == 0 && st.Exposure.BehindTunnel && st.Exposure.BehindAccess:
			protected++
		}
	}
	d.protect = overviewProtect{Posture: overviewPosture(counted, open, protected, accessChecked), AppsOpen: open, AppsProtect: protected}
}

func overviewPosture(counted, open, protected int, accessChecked bool) string {
	switch {
	case counted == 0 || !accessChecked:
		return overviewPostureUnknown
	case protected == counted:
		return overviewPostureProtected
	case protected == 0 && open == counted:
		return overviewPostureOpen
	}
	return overviewPosturePartial
}

// projectOverview applies the caller's visibility to the shared pass; hidden sections come back empty, never forbidden.
func (rt *Router) projectOverview(c *overviewCaller, d overviewData) cloudflareOverview {
	out := cloudflareOverview{
		Health:        d.health,
		Protect:       overviewProtect{Posture: overviewPostureUnknown},
		Certs:         overviewCerts{Expiring: []overviewCert{}, WarnDays: d.warnDays},
		Activity:      []overviewActivity{},
		SectionErrors: map[string]string{},
	}
	for name, code := range d.errs {
		if name != "protect" || c.root {
			out.SectionErrors[name] = code
		}
	}
	for _, it := range d.drift {
		var seen bool
		switch it.kind {
		case cloudflarehub.KindDNSRecords:
			seen = c.can(store.CloudflareActionView, store.CloudflareScope{Zone: it.zone, Area: "dns"})
			out.Drift.ByKind.DNS += b2i(seen)
		case cloudflarehub.KindTunnels:
			seen = c.can(store.CloudflareActionView, store.CloudflareScope{Area: "tunnels"})
			out.Drift.ByKind.Tunnel += b2i(seen)
		case cloudflarehub.KindAccessApps:
			seen = c.can(store.CloudflareActionView, store.CloudflareScope{Area: "access"})
			out.Drift.ByKind.Access += b2i(seen)
		}
		out.Drift.Total += b2i(seen)
	}
	if c.root {
		out.Protect = d.protect
	}
	for _, ce := range d.certs {
		if len(out.Certs.Expiring) >= overviewCertCap {
			break
		}
		if c.can(store.CloudflareActionView, store.CloudflareScope{Zone: ce.zone, Area: "edge"}) {
			out.Certs.Expiring = append(out.Certs.Expiring, ce)
		}
	}
	if c.can(store.CloudflareActionView, store.CloudflareScope{}) {
		showBy := c.can(store.CloudflareActionEdgeWrite, store.CloudflareScope{Area: "edge"})
		for _, a := range d.activity {
			if len(out.Activity) >= overviewActivityLimit {
				break
			}
			if a.zone != "" && !c.can(store.CloudflareActionView, store.CloudflareScope{Zone: a.zone}) {
				continue
			}
			if !showBy {
				a.By = ""
			}
			out.Activity = append(out.Activity, a)
		}
	}
	return out
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
