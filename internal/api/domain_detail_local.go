package api

import (
	"context"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	domainRecordSourceResolver  = "resolver"
	domainRecordSourceLevelrail = "levelrail"
)

// domainDetailRows is the live row cap of the detail activity list, held to the global list ceiling.
func (rt *Router) domainDetailRows(ctx context.Context) int {
	// ref: d8dbd62e19d8
	n := rt.settingInt(ctx, runtimesettings.KeyDomainsDetailActivityRows, defaultDomainDetailActivityRows)
	return rt.listMaxLimit(ctx, max(n, 1))
}

// domainLocalDNS lists what Levelrail knows without a provider: the answers of the cached health probe and the records it manages itself.
func (rt *Router) domainLocalDNS(ctx context.Context, host string, app *store.ServiceDomain) map[string]any {
	recs := []domainDetailRecord{}
	if e, ok := domainHealthCache.get(host); ok {
		for _, a := range e.addrs {
			typ := "AAAA"
			if ip := net.ParseIP(a); ip != nil && ip.To4() != nil {
				typ = "A"
			}
			recs = append(recs, domainDetailRecord{ID: "resolver:" + typ + ":" + a, Type: typ, Name: host, Content: a, Source: domainRecordSourceResolver})
		}
	}
	ms := rt.managedDNS()
	if ms == nil || app == nil {
		return map[string]any{"records": recs}
	}
	names := []string{host}
	if d := strings.ToLower(app.Domain); d != host {
		names = append(names, d)
	}
	for _, n := range names {
		rows, err := ms.ListManagedDNSRecords(ctx, n)
		if err != nil {
			continue
		}
		for _, m := range rows {
			recs = append(recs, domainDetailRecord{ID: "levelrail:" + m.RecordType + ":" + m.Name, Type: m.RecordType, Name: m.Name, Content: m.Value, Source: domainRecordSourceLevelrail, ManagedBy: m.AppName})
		}
	}
	return map[string]any{"records": recs}
}

// domainWithAppActivity merges attach, certificate and deploy rows of the attached app into cur, newest first and capped.
func (rt *Router) domainWithAppActivity(ctx context.Context, host string, app *store.ServiceDomain, cur any) []cloudflareActivityItem {
	rows := rt.domainDetailRows(ctx)
	items, _ := cur.([]cloudflareActivityItem)
	seen := map[string]bool{}
	for _, it := range items {
		seen[it.ID] = true
	}
	for _, it := range rt.domainAppActivityItems(ctx, host, app, rows) {
		if !seen[it.ID] {
			seen[it.ID] = true
			items = append(items, it)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].At > items[j].At })
	if len(items) > rows {
		items = items[:rows]
	}
	if items == nil {
		items = []cloudflareActivityItem{}
	}
	return items
}

func (rt *Router) domainAppActivityItems(ctx context.Context, host string, app *store.ServiceDomain, rows int) []cloudflareActivityItem {
	var out []cloudflareActivityItem
	names := []string{host}
	if d := strings.ToLower(app.Domain); d != host {
		names = append(names, d)
	}
	var patterns []string
	for _, n := range names {
		if p, err := auditResourcePatterns("domain:" + n); err == nil {
			patterns = append(patterns, p...)
		}
	}
	if rt.auditLog != nil && len(patterns) > 0 {
		entries, err := rt.auditLog.ListAuditEntries(ctx, rows, nil, store.AuditEntryFilter{PathLike: patterns})
		if err == nil {
			for _, e := range entries {
				ev := activityFromAudit(e, host)
				res := "ok"
				if ev.Failed {
					res = "failed"
				}
				out = append(out, cloudflareActivityItem{
					ID: e.ID, At: ev.At.UTC().Format(time.RFC3339), Area: ev.Kind, Action: ev.Action, By: ev.Actor.Name,
					Target: host, Result: res, Summary: ev.Title, Source: domainRecordSourceLevelrail, when: ev.At,
				})
			}
		}
	}
	for _, a := range rt.domainDeployAttempts(ctx, app.ServiceName, rows) {
		it := attemptTimelineItem(a, false)
		res := "ok"
		if it.Status == timelineFailed {
			res = "failed"
		}
		out = append(out, cloudflareActivityItem{
			ID: it.ID, At: it.At.Format(time.RFC3339), Area: activityKindDeploy, Action: it.Kind, By: it.Actor,
			Target: app.ServiceName, Result: res, Summary: it.Title, Source: domainRecordSourceLevelrail, when: it.At,
		})
	}
	return out
}

func (rt *Router) domainDeployAttempts(ctx context.Context, app string, rows int) []store.DeployAttempt {
	if p, ok := rt.deployAttempts.(deployAttemptPager); ok {
		list, err := p.ListDeployAttemptsPage(ctx, app, nil, rows)
		if err != nil {
			return nil
		}
		return list
	}
	list, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return nil
	}
	if len(list) > rows {
		list = list[:rows]
	}
	return list
}
