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
	writeJSON(w, http.StatusOK, rt.projectOverview(caller, data))
}

// buildOverview reads every source once; a failing source marks health degraded and leaves its section empty.
func (rt *Router) buildOverview(r *http.Request, caller *overviewCaller) overviewData {
	ctx := r.Context()
	d := overviewData{
		health:   overviewHealth{Status: overviewHealthOK},
		protect:  overviewProtect{Posture: overviewPostureUnknown},
		warnDays: min(max(rt.settingInt(ctx, runtimesettings.KeyCloudflareCertWarnDays, defaultCertWarnDays), 1), 365),
		drift:    []overviewDriftItem{},
		certs:    []overviewCert{},
		activity: []overviewActivity{},
	}
	degraded := false
	connected := rt.overviewHealth(ctx, &d.health, &degraded)
	rt.overviewDrift(ctx, &d, &degraded)
	if connected && caller.viewsAnyEdge() {
		rt.overviewCerts(r, &d, &degraded)
	}
	rt.overviewActivity(ctx, &d, &degraded)
	if caller.root {
		rt.overviewProtect(r, &d, &degraded)
	}
	switch {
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

// overviewCerts reuses the certificate list handler so source states and zone denies stay in one place.
func (rt *Router) overviewCerts(r *http.Request, d *overviewData, degraded *bool) {
	req := r.Clone(r.Context())
	req.Method = http.MethodGet
	u := *r.URL
	u.Path, u.RawQuery = "/api/v1/cloudflare/certificates", ""
	req.URL = &u
	rec := &overviewBufferedResponse{header: http.Header{}, status: http.StatusOK}
	rt.handleListCloudflareCertificates(rec, req)
	var list cloudflareCertList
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
	items, sources := rt.collectCloudflareActivity(ctx, q, overviewActivityFetch)
	if sources["levelrail"] != "ok" {
		*degraded = true
	}
	for _, it := range items {
		d.activity = append(d.activity, overviewActivity{ID: it.ID, At: it.At, By: it.Actor.Name, Action: it.Action, Target: it.Target, Result: it.Status, zone: it.zone})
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
		Health:   d.health,
		Protect:  overviewProtect{Posture: overviewPostureUnknown},
		Certs:    overviewCerts{Expiring: []overviewCert{}, WarnDays: d.warnDays},
		Activity: []overviewActivity{},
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
