package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/exposure"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// invalidateAll drops the cached posture and the cached exposure audit, so
// the next read re-measures instead of replaying a result from before a fix.
func (c *postureCache) invalidateAll() {
	c.mu.Lock()
	c.at = time.Time{}
	c.exposureAt = time.Time{}
	c.mu.Unlock()
}

type domainPolicyBatchLister interface {
	ListDomainTrafficPoliciesForDomains(ctx context.Context, domains []string) ([]store.DomainTrafficPolicy, error)
}

// trafficPoliciesFor returns every kind for domains, in one read when the store can.
func (rt *Router) trafficPoliciesFor(ctx context.Context, domains []string) ([]store.DomainTrafficPolicy, error) {
	if b, ok := rt.domainPolicy.store.(domainPolicyBatchLister); ok {
		return b.ListDomainTrafficPoliciesForDomains(ctx, domains)
	}
	var out []store.DomainTrafficPolicy
	for _, d := range domains {
		rows, err := rt.domainPolicy.store.ListDomainTrafficPoliciesFor(ctx, d)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// shieldPoliciesFor is the shield row of each of domains that has one.
func (rt *Router) shieldPoliciesFor(ctx context.Context, domains []string) (map[string]store.DomainTrafficPolicy, error) {
	rows, err := rt.trafficPoliciesFor(ctx, domains)
	if err != nil {
		return nil, err
	}
	out := map[string]store.DomainTrafficPolicy{}
	for _, row := range rows {
		if row.Kind == trafficpolicy.KindShield {
			out[row.Domain] = row
		}
	}
	return out, nil
}

func unshieldedDomains(domains []string, shields map[string]store.DomainTrafficPolicy) []string {
	var out []string
	for _, d := range domains {
		row, found := shields[d]
		var sh trafficpolicy.Shield
		if found && json.Unmarshal(row.Spec, &sh) == nil && sh.Enabled {
			continue
		}
		out = append(out, d)
	}
	return out
}

func (rt *Router) reachabilityReport(ctx context.Context) (exposure.ReachReport, error) {
	rep, err := rt.exposureReport(ctx, "", false)
	if err != nil {
		return exposure.ReachReport{}, err
	}
	in := exposure.ReachInput{Now: rep.GeneratedAt}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return exposure.ReachReport{}, err
	}
	var shields map[string]store.DomainTrafficPolicy
	shieldsKnown := false
	if rt.domainPolicy.store != nil {
		var domains []string
		for _, svc := range services {
			domains = append(domains, svc.Domains...)
		}
		if shields, err = rt.shieldPoliciesFor(ctx, domains); err != nil {
			rt.logger.Warn("api: reachability: read shields failed", slog.String("error", err.Error()))
		} else {
			shieldsKnown = true
		}
	}
	for _, svc := range services {
		app := exposure.ReachApp{Name: svc.Name, Domains: svc.Domains}
		if shieldsKnown {
			app.Unshielded = unshieldedDomains(svc.Domains, shields)
		}
		in.Apps = append(in.Apps, app)
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return exposure.ReachReport{}, err
	}
	for _, d := range dbs {
		if d.PubliclyAccessible {
			in.Databases = append(in.Databases, exposure.ReachDB{Name: d.Name, PublicPort: d.PublicPort})
		}
	}
	for _, n := range rep.Nodes {
		rn := exposure.ReachNode{Name: n.NodeName, Local: n.Local, RulesReadable: n.RulesReadable}
		for _, f := range n.Findings {
			rn.Findings = append(rn.Findings, f.Finding)
		}
		in.Nodes = append(in.Nodes, rn)
	}
	return exposure.BuildReach(in), nil
}

// handleSecurityReachability answers "what can the internet reach" for every
// app and database. refresh=true is the Re-check button: it drops the cached
// audit so the security score is measured again too.
func (rt *Router) handleSecurityReachability(w http.ResponseWriter, r *http.Request) {
	if rt.exposure == nil || rt.apps == nil || rt.databases == nil {
		writeError(w, http.StatusNotImplemented, "exposure audit is not configured on this control plane")
		return
	}
	if r.URL.Query().Get("refresh") == "true" {
		rt.sec.posture.invalidateAll()
	}
	rep, err := rt.reachabilityReport(r.Context())
	if err != nil {
		rt.internalError(w, "api: reachability report failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}
