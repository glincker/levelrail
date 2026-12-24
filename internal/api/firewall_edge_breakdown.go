package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// firewallFilter reads the scope, app and source filters and limits them to the apps the
// caller may read. A host or app the caller cannot see answers like one with no traffic.
func (rt *Router) firewallFilter(w http.ResponseWriter, r *http.Request) (edgefw.Filter, bool) {
	// ref: 3f0db4496193
	q := r.URL.Query()
	f := edgefw.Filter{Host: q.Get("scope"), App: q.Get("app"), Source: edgefw.Source(q.Get("source"))}
	if f.Source == "all" {
		f.Source = edgefw.SourceAll
	}
	if !edgefw.ValidSource(f.Source) {
		writeError(w, http.StatusBadRequest, "source must be apps, platform, other or all")
		return f, false
	}
	canSee, limited, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: firewall view: visibility", err)
		return f, false
	}
	if limited {
		// Memoized: the predicate runs under the stats lock, once per host.
		seen := map[string]bool{}
		for _, row := range rt.edgeFW.engine.Stats.Owners() {
			if row.Kind == edgefw.OwnerApp {
				if _, done := seen[row.Name]; !done {
					seen[row.Name] = canSee(row.Name)
				}
			}
		}
		f.Allow = func(app string) bool { return seen[app] }
	}
	return f, true
}

type firewallTrafficNumbers struct {
	Requests uint64 `json:"requests"`
	Blocked  uint64 `json:"blocked"`
	Bots     uint64 `json:"bots"`
	// Errors are 5xx answers; ClientErrors are 4xx answers the firewall did not cause.
	Errors       uint64            `json:"errors"`
	ClientErrors uint64            `json:"client_errors"`
	Classes      map[string]uint64 `json:"classes"`
	// Cached came from the edge cache; Origin is everything else that was answered.
	Cached uint64 `json:"cached"`
	Origin uint64 `json:"origin"`
	// CacheHitRate is cached over cacheable requests, between 0 and 1.
	CacheHitRate float64 `json:"cache_hit_rate"`
	missed       uint64
}

func (n *firewallTrafficNumbers) add(row edgefw.HostRow) {
	var total uint64
	for _, c := range row.Totals {
		total += c
	}
	blocked := edgefw.Blocked(row.Totals)
	d := row.Detail
	n.Requests += total
	n.Blocked += blocked
	n.Bots += d.Bots()
	n.Errors += d.ServerErrors
	n.ClientErrors += d.ClientErrors
	n.Cached += d.Cached
	n.missed += d.Missed
	if answered := n.Requests - n.Blocked; answered >= n.Cached {
		n.Origin = answered - n.Cached
	}
	if n.Classes == nil {
		n.Classes = map[string]uint64{}
	}
	for k, c := range d.ClassCounts() {
		n.Classes[k] += c
	}
	if asked := n.Cached + n.missed; asked > 0 {
		n.CacheHitRate = float64(n.Cached) / float64(asked)
	}
}

type firewallDomainRow struct {
	Domain string `json:"domain"`
	// Part is dashboard, registry, status_page or models on a platform host.
	Part         string `json:"part,omitempty"`
	CacheEnabled bool   `json:"cache_enabled"`
	firewallTrafficNumbers
}

type firewallGroupRow struct {
	// App is empty for the groups that are not an app.
	App          string              `json:"app,omitempty"`
	CacheEnabled bool                `json:"cache_enabled"`
	Domains      []firewallDomainRow `json:"domains"`
	firewallTrafficNumbers
}

func (g *firewallGroupRow) add(row edgefw.HostRow, cacheOn bool) {
	g.firewallTrafficNumbers.add(row)
	if row.Host == "" {
		return
	}
	d := firewallDomainRow{Domain: row.Host, CacheEnabled: cacheOn}
	if row.Owner.Kind == edgefw.OwnerPlatform {
		d.Part = row.Owner.Name
	}
	d.add(row)
	g.Domains = append(g.Domains, d)
	g.CacheEnabled = g.CacheEnabled || cacheOn
}

type firewallBreakdownResource struct {
	Range string `json:"range"`
	From  string `json:"from"`
	// Totals add up the apps and extra domains, without Levelrail's own traffic.
	Totals firewallTrafficNumbers `json:"totals"`
	Apps   []firewallGroupRow     `json:"apps"`
	// OtherDomains are domains routed to something that is not an app.
	OtherDomains *firewallGroupRow `json:"other_domains,omitempty"`
	// Platform is Levelrail itself. It and the two groups after it are left out for a caller limited to some apps.
	Platform *firewallGroupRow `json:"platform,omitempty"`
	Direct   *firewallGroupRow `json:"direct,omitempty"`
	Unknown  *firewallGroupRow `json:"unknown,omitempty"`
	// Overflow is set when more hosts had traffic than the firewall.stat_hosts setting counts separately.
	Overflow *firewallGroupRow `json:"overflow,omitempty"`
	// DashboardOnEdge is false when no dashboard domain is routed here, so its traffic cannot be counted.
	DashboardOnEdge bool `json:"dashboard_on_edge"`
	// Limited is true when the caller sees only some apps.
	Limited bool `json:"limited"`
}

type domainPolicyLister interface {
	ListDomainTrafficPolicies(ctx context.Context) ([]store.DomainTrafficPolicy, error)
}

func (rt *Router) cachedDomains(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	lister, ok := rt.domainPolicy.store.(domainPolicyLister)
	if !ok {
		return out, nil
	}
	rows, err := lister.ListDomainTrafficPolicies(ctx)
	if err != nil {
		return nil, fmt.Errorf("api: list cache policies: %w", err)
	}
	for _, row := range rows {
		var c trafficpolicy.Cache
		if row.Kind == trafficpolicy.KindCache && json.Unmarshal(row.Spec, &c) == nil && c.Enabled {
			out[strings.ToLower(row.Domain)] = true
		}
	}
	return out, nil
}

// handleFirewallEdgeBreakdown handles GET /api/v1/firewall/edge/breakdown.
func (rt *Router) handleFirewallEdgeBreakdown(w http.ResponseWriter, r *http.Request) {
	from, to, key := firewallWindow(r)
	f, ok := rt.firewallFilter(w, r)
	if !ok {
		return
	}
	cacheOn, err := rt.cachedDomains(r.Context())
	if err != nil {
		rt.internalError(w, "api: firewall breakdown failed", err)
		return
	}
	res := buildFirewallBreakdown(rt.edgeFW.engine.Stats.Breakdown(f, from, to), cacheOn)
	res.Limited = f.Allow != nil
	res.Range, res.From = key, from.UTC().Format(time.RFC3339)
	writeJSON(w, http.StatusOK, res)
}

func buildFirewallBreakdown(rows []edgefw.HostRow, cacheOn map[string]bool) firewallBreakdownResource {
	res := firewallBreakdownResource{Totals: firewallTrafficNumbers{Classes: map[string]uint64{}}, Apps: []firewallGroupRow{}}
	apps := map[string]*firewallGroupRow{}
	group := func(g **firewallGroupRow) *firewallGroupRow {
		if *g == nil {
			*g = &firewallGroupRow{Domains: []firewallDomainRow{}}
		}
		return *g
	}
	for _, row := range rows {
		var g *firewallGroupRow
		switch row.Owner.Kind {
		case edgefw.OwnerApp:
			if g = apps[row.Owner.Name]; g == nil {
				g = &firewallGroupRow{App: row.Owner.Name, Domains: []firewallDomainRow{}}
				apps[row.Owner.Name] = g
			}
		case edgefw.OwnerPlatform:
			g = group(&res.Platform)
			res.DashboardOnEdge = res.DashboardOnEdge || row.Owner.Name == edgefw.PlatformDashboard
		case edgefw.OwnerDomain:
			g = group(&res.OtherDomains)
		case edgefw.OwnerDirect:
			g = group(&res.Direct)
		case edgefw.OwnerOverflow:
			g = group(&res.Overflow)
		default:
			g = group(&res.Unknown)
		}
		g.add(row, cacheOn[row.Host])
		if edgefw.SourceApps.Holds(row.Owner.Kind) {
			res.Totals.add(row)
		}
	}
	for _, g := range apps {
		res.Apps = append(res.Apps, *g)
	}
	sort.Slice(res.Apps, func(i, j int) bool {
		if res.Apps[i].Requests != res.Apps[j].Requests {
			return res.Apps[i].Requests > res.Apps[j].Requests
		}
		return res.Apps[i].App < res.Apps[j].App
	})
	return res
}
