package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// dnsQueriesDefaultLimit is the page size when the caller sends no limit.
const dnsQueriesDefaultLimit = 100

// dnsQueriesResponse is the body of GET /api/v1/dns/queries (beta).
type dnsQueriesResponse struct {
	Enabled bool                  `json:"enabled"`
	Privacy string                `json:"privacy"`
	Queries []network.QueryRecord `json:"queries"`
}

// dnsStatsResponse is the body of GET /api/v1/dns/stats (beta).
type dnsStatsResponse struct {
	Enabled bool                     `json:"enabled"`
	Privacy string                   `json:"privacy"`
	Apps    []network.AppDNSCounters `json:"apps"`
	Total   network.AppDNSCounters   `json:"total"`
}

// SetDNSQueryLog wires the mesh resolver's query log; nil leaves both routes reporting disabled.
func (rt *Router) SetDNSQueryLog(l *network.QueryLog) { rt.dnsQueryLog = l }

func (rt *Router) handleListDNSQueries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := queryInt(q.Get("limit"), dnsQueriesDefaultLimit)
	if err != nil || limit < 1 {
		writeError(w, http.StatusBadRequest, "limit must be a positive integer")
		return
	}
	limit = min(limit, runtimesettings.DNSQueryLogSizeMax)
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "app not found"), appRef(q.Get("app"))) {
		return
	}
	f := network.QueryFilter{
		App: q.Get("app"), Prefix: strings.TrimSpace(q.Get("qname")), RCode: q.Get("rcode"), Limit: limit,
	}
	if raw := q.Get("since"); raw != "" {
		since, ok := parseDNSSince(raw, time.Now())
		if !ok {
			writeError(w, http.StatusBadRequest, "since must be an RFC 3339 time or a duration such as 15m")
			return
		}
		f.Since = since
	}
	canSee, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: dns queries visibility", err)
		return
	}
	var queries []network.QueryRecord
	if filtered && f.App == "" {
		// Filter before the limit so a restricted caller still gets a full page of its own rows.
		f.Limit = 0
		queries = visibleDNSQueries(rt.dnsQueryLog.Query(f), canSee, limit)
	} else {
		queries = rt.dnsQueryLog.Query(f)
	}
	writeJSON(w, http.StatusOK, dnsQueriesResponse{
		Enabled: rt.dnsQueryLog.Enabled(), Privacy: rt.dnsQueryLog.Privacy(), Queries: queries,
	})
}

// visibleDNSQueries keeps rows of apps the caller can read; unattributed rows stay hidden.
func visibleDNSQueries(all []network.QueryRecord, canSee func(string) bool, limit int) []network.QueryRecord {
	out := []network.QueryRecord{}
	for _, q := range all {
		if q.App == "" || !canSee(q.App) {
			continue
		}
		out = append(out, q)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (rt *Router) handleDNSStats(w http.ResponseWriter, r *http.Request) {
	apps, total := rt.dnsQueryLog.Stats()
	canSee, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: dns stats visibility", err)
		return
	}
	if filtered {
		apps, total = visibleDNSCounters(apps, canSee)
	}
	writeJSON(w, http.StatusOK, dnsStatsResponse{
		Enabled: rt.dnsQueryLog.Enabled(), Privacy: rt.dnsQueryLog.Privacy(), Apps: apps, Total: total,
	})
}

// visibleDNSCounters keeps readable apps' counters and sums the total from them only.
func visibleDNSCounters(apps []network.AppDNSCounters, canSee func(string) bool) ([]network.AppDNSCounters, network.AppDNSCounters) {
	out := []network.AppDNSCounters{}
	total := network.AppDNSCounters{App: "total"}
	for _, c := range apps {
		// The unattributed bucket is keyed "unknown" and is never shown to a restricted caller.
		if c.App == "unknown" || !canSee(c.App) {
			continue
		}
		out = append(out, c)
		total.Queries += c.Queries
		total.NXDomain += c.NXDomain
		total.Refused += c.Refused
	}
	return out, total
}

// parseDNSSince accepts an RFC 3339 time or a lookback duration.
func parseDNSSince(raw string, now time.Time) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return now.Add(-d), true
	}
	return time.Time{}, false
}
