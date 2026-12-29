package api

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultDomainDetailActivityRows = 10
	defaultCertWindowDays           = 30
	domainHostMaxLen                = 253
)

var domainDetailHostRE = lazyre.New(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// domainDetailHandlers replaces the hub fill handler of a kind; only tests set it.
var domainDetailHandlers map[string]http.HandlerFunc

func domainHandler(kind string, def http.HandlerFunc) http.HandlerFunc {
	// ref: d260a3996dd4
	if h, ok := domainDetailHandlers[kind]; ok {
		return h
	}
	return def
}

// domainViewer is what the caller may see: apps by name, Cloudflare by area and zone.
type domainViewer struct {
	canApp func(app string) bool
	cf     func(area string) (func(zone string) bool, error)
}

type domainDetailRecord struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Name      string `json:"name"`
	Content   string `json:"content"`
	Source    string `json:"source"`
	ManagedBy string `json:"managed_by"`
	Proxied   bool   `json:"proxied"`
	TTL       int    `json:"ttl"`
	Drift     bool   `json:"drift"`
}

type domainDetailCert struct {
	Issuer    string `json:"issuer"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	NotAfter  string `json:"not_after"`
	DaysLeft  int    `json:"days_left"`
	AutoRenew bool   `json:"auto_renew"`
}

type domainDetailCheckFix struct {
	Action string `json:"action"`
	Href   string `json:"href"`
}

type domainDetailCheck struct {
	ID      string                `json:"id"`
	Status  string                `json:"status"`
	Message string                `json:"message"`
	Fix     *domainDetailCheckFix `json:"fix,omitempty"`
}

type domainOK struct {
	OK bool `json:"ok"`
}

type domainReachable struct {
	OK        bool   `json:"ok"`
	CheckedAt string `json:"checked_at"`
	LatencyMS int64  `json:"latency_ms"`
}

func (rt *Router) handleGetDomainDetail(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(strings.TrimSuffix(r.PathValue("hostname"), "."))
	if len(host) > domainHostMaxLen || !domainDetailHostRE.MatchString(host) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "domain_not_found", "pending": false})
		return
	}
	canApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: domain detail: visibility", err)
		return
	}
	v := domainViewer{canApp: canApp, cf: func(area string) (func(string) bool, error) { return rt.cloudflareViewFilter(r, area) }}
	body, pending, ok, err := rt.assembleDomainDetail(r, host, v)
	if err != nil {
		rt.internalError(w, "api: domain detail", err)
		return
	}
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "domain_not_found", "pending": pending})
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// assembleDomainDetail reads only caches and stored rows; ok is false when the caller can see nothing of host.
func (rt *Router) assembleDomainDetail(r *http.Request, host string, v domainViewer) (map[string]any, bool, bool, error) {
	ctx := r.Context()
	var appRow *store.ServiceDomain
	rows, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return nil, false, false, err
	}
	for i := range rows {
		d := strings.ToLower(rows[i].Domain)
		if (host == d || strings.HasSuffix(host, "."+d)) && v.canApp(rows[i].ServiceName) && (appRow == nil || len(d) > len(appRow.Domain)) {
			appRow = &rows[i]
		}
	}
	zoneView, err := v.cf("")
	if err != nil {
		return nil, false, false, err
	}
	var zb cloudflareZonesResponse
	meta := rt.hubCached(r, "zones", hubAPIBase+"/zones", nil, domainHandler("zones", rt.handleListCloudflareZones), &zb)
	var visible []cloudflarehub.Zone
	for _, z := range zb.Zones {
		if zoneView(z.ID) {
			visible = append(visible, z)
		}
	}
	zone, hasZone := matchCloudflareZone(host, visible)
	if appRow == nil && !hasZone {
		return nil, meta.Pending, false, nil
	}
	cfCan := zoneView("") || len(visible) > 0
	out := map[string]any{"hostname": host, "apex": domainApex(host, zone, hasZone)}
	switch {
	case appRow != nil && hasZone:
		out["source"] = "both"
	case hasZone:
		out["source"] = sourceCloudflare
	default:
		out["source"] = sourceLevelrail
	}
	if appRow != nil {
		out["app"] = map[string]string{"id": appRow.ServiceName, "name": appRow.ServiceName, "url": "https://" + host, "target": appRow.ServiceName}
	} else {
		out["app"] = nil
	}
	var checks []domainDetailCheck
	var cert *domainDetailCert
	var days *int
	if appRow != nil {
		row := []domainResource{{Domain: appRow.Domain, ServiceName: appRow.ServiceName, Kind: domainKindApp}}
		rt.annotateDomainEnvAndExpiry(ctx, row)
		days = row[0].TLSDaysLeft
	}
	if cfCan {
		meta = rt.domainCloudflareSections(r, v, host, zone, hasZone, appRow != nil, meta, out, &cert, &checks)
	}
	if cert == nil && days != nil {
		cert = &domainDetailCert{Issuer: "acme", Kind: "origin", Status: "active", NotAfter: time.Now().UTC().AddDate(0, 0, *days).Format(time.RFC3339), DaysLeft: *days, AutoRenew: true}
	}
	if cert != nil {
		out["certificate"] = cert
		checks = append(checks, rt.certChecks(ctx, cert)...)
	} else {
		out["certificate"] = nil
	}
	hp := rt.domainHealthSection(ctx, host, out)
	checks = append(checks, hp...)
	if !hasZone {
		out["dns"] = rt.domainLocalDNS(ctx, host, appRow)
	}
	if appRow != nil {
		out["activity"] = rt.domainWithAppActivity(ctx, host, appRow, out["activity"])
	}
	if _, ok := out["activity"]; !ok {
		out["activity"] = []any{}
	}
	if checks == nil {
		checks = []domainDetailCheck{}
	}
	out["checks"] = checks
	pending := meta.Pending
	out["meta"] = cloudflareReadMeta{Cached: meta.Cached, Stale: meta.Stale, AgeSeconds: meta.AgeSeconds, Pending: pending}
	return out, pending, true, nil
}

func domainApex(host string, zone cloudflarehub.Zone, hasZone bool) string {
	if hasZone {
		return zone.Name
	}
	parts := strings.Split(host, ".")
	if len(parts) <= 2 {
		return host
	}
	return strings.Join(parts[len(parts)-2:], ".")
}

// domainCloudflareSections fills the sections that come from the hub cache; each is gated by its own area.
func (rt *Router) domainCloudflareSections(r *http.Request, v domainViewer, host string, zone cloudflarehub.Zone, hasZone, hasApp bool, meta cloudflareReadMeta, out map[string]any, cert **domainDetailCert, checks *[]domainDetailCheck) cloudflareReadMeta {
	for _, k := range []string{"cloudflare", "dns", "security", "analytics", "tunnel"} {
		out[k] = nil
	}
	if !hasZone {
		return meta
	}
	allow := func(area string) bool {
		f, err := v.cf(area)
		return err == nil && f(zone.ID)
	}
	zid := zone.ID
	var recs []domainDetailRecord
	proxied, hostRecID, hostRecSeen := false, "", false
	if allow("dns") {
		var db cloudflareDNSList
		m := rt.hubCached(r, "dns", hubAPIBase+"/zones/"+zid+"/dns", map[string]string{"zone": zid}, domainHandler("dns", rt.handleListCloudflareDNS), &db)
		meta = worseMeta(meta, m)
		recs = []domainDetailRecord{}
		for _, rec := range sortedDNS(db.Items) {
			name := strings.ToLower(rec.Name)
			if name != host && !strings.HasSuffix(name, "."+host) {
				continue
			}
			by := ""
			if rec.ManagedBy != nil {
				by = *rec.ManagedBy
			}
			recs = append(recs, domainDetailRecord{ID: rec.ID, Type: rec.Type, Name: rec.Name, Content: rec.Content, Source: sourceCloudflare, ManagedBy: by, Proxied: rec.Proxied, TTL: rec.TTL, Drift: by != "" && !hasApp})
			if name == host && !hostRecSeen && (rec.Type == "A" || rec.Type == "AAAA" || rec.Type == "CNAME") {
				proxied, hostRecID, hostRecSeen = rec.Proxied, rec.ID, true
			}
		}
		out["dns"] = map[string]any{"records": recs}
		for _, rc := range recs {
			if rc.Drift {
				*checks = append(*checks, domainDetailCheck{ID: "dns_drift", Status: "warn", Message: rc.Name + " is managed by Levelrail but no app uses this domain", Fix: &domainDetailCheckFix{Action: "review_dns", Href: "/api/v1/cloudflare/zones/" + zid + "/dns"}})
				break
			}
		}
		if hasApp && hostRecSeen && !proxied {
			*checks = append(*checks, domainDetailCheck{ID: "dns_not_proxied", Status: "warn", Message: "the DNS record is not proxied", Fix: &domainDetailCheckFix{Action: "edit_dns", Href: "/api/v1/cloudflare/zones/" + zid + "/dns/" + hostRecID}})
		}
	}
	if allow("") {
		out["cloudflare"] = map[string]any{"zone_id": zid, "zone": zone.Name, "status": zone.Status, "plan": zone.Plan, "nameservers": zone.NameServers, "proxied": proxied, "managed_by": sourceCloudflare, "favicon": faviconCached(zone.Name)}
	}
	if allow("edge") {
		meta = rt.domainEdgeSections(r, host, zid, meta, out, cert, checks)
	}
	if allow("tunnels") {
		var tb cloudflareTunnelList
		m := rt.hubCached(r, "tunnels", hubAPIBase+"/tunnels", nil, domainHandler("tunnels", rt.handleListCloudflareTunnels), &tb)
		meta = worseMeta(meta, m)
		for _, t := range tb.Tunnels {
			for _, h := range t.Hostnames {
				if strings.EqualFold(h.Hostname, host) {
					healthy := t.Status == "healthy"
					out["tunnel"] = map[string]any{"id": t.ID, "name": t.Name, "healthy": healthy, "route": h.Service}
					if !healthy {
						*checks = append(*checks, domainDetailCheck{ID: "tunnel_unhealthy", Status: "fail", Message: "tunnel " + t.Name + " is " + t.Status, Fix: &domainDetailCheckFix{Action: "open_tunnel", Href: "/api/v1/cloudflare/tunnels/" + url.PathEscape(t.ID) + "/status"}})
					}
				}
			}
		}
	}
	if allow("dns") || allow("edge") {
		out["activity"] = rt.domainActivity(r, zid, rt.domainDetailRows(r.Context()))
	}
	return meta
}

func (rt *Router) domainEdgeSections(r *http.Request, host, zid string, meta cloudflareReadMeta, out map[string]any, cert **domainDetailCert, checks *[]domainDetailCheck) cloudflareReadMeta {
	var sb struct {
		cloudflarehub.ZoneSecurity
	}
	m := rt.hubCached(r, "security", hubAPIBase+"/zones/"+zid+"/security", map[string]string{"zone_id": zid}, domainHandler("security", rt.handleGetCloudflareSecurity), &sb)
	meta = worseMeta(meta, m)
	if m.Cached {
		out["security"] = map[string]any{"ssl": sb.SSL, "always_https": sb.AlwaysHTTPS, "min_tls": sb.MinTLS, "hsts": sb.HSTS}
		if !sb.AlwaysHTTPS {
			*checks = append(*checks, domainDetailCheck{ID: "no_always_https", Status: "warn", Message: "plain http is not redirected to https", Fix: &domainDetailCheckFix{Action: "enable_always_https", Href: "/api/v1/cloudflare/zones/" + zid + "/security"}})
		}
	}
	var ab cloudflareAnalytics
	m = rt.hubCached(r, "analytics", hubAPIBase+"/zones/"+zid+"/analytics", map[string]string{"zone_id": zid}, domainHandler("analytics", rt.handleGetCloudflareAnalytics), &ab)
	meta = worseMeta(meta, m)
	if m.Cached {
		spark := make([]int64, 0, len(ab.Series))
		for _, p := range ab.Series {
			spark = append(spark, p.Requests)
		}
		pct := 0.0
		if ab.Totals.Requests > 0 {
			pct = float64(ab.Totals.CachedRequests) * 100 / float64(ab.Totals.Requests)
		}
		out["analytics"] = map[string]any{"requests_24h": ab.Totals.Requests, "cached_pct": pct, "errors_5xx_24h": ab.Totals.Status5xx, "sparkline": spark}
	}
	var cb cloudflareCertList
	m = rt.hubCached(r, "certs", hubAPIBase+"/certificates", nil, domainHandler("certs", rt.handleListCloudflareCertificates), &cb)
	meta = worseMeta(meta, m)
	for _, g := range cb.Zones {
		if g.ZoneID != zid {
			continue
		}
		var best *domainDetailCert
		for _, e := range g.Edge {
			if domainCertCovers(e.Hosts, host) {
				best = pickLaterCert(best, &domainDetailCert{Issuer: e.Authority, Kind: "edge", Status: e.Status, NotAfter: e.ExpiresAt, DaysLeft: certDaysLeft(e.ExpiresAt), AutoRenew: true})
			}
		}
		for _, o := range g.Origin {
			if domainCertCovers(o.Hosts, host) {
				best = pickLaterCert(best, &domainDetailCert{Issuer: "Cloudflare Origin CA", Kind: "origin", Status: "active", NotAfter: o.ExpiresAt, DaysLeft: certDaysLeft(o.ExpiresAt)})
			}
		}
		if best != nil {
			*cert = best
		}
	}
	return meta
}

func domainCertCovers(hosts []string, host string) bool {
	for _, h := range hosts {
		h = strings.ToLower(h)
		if h == host || (strings.HasPrefix(h, "*.") && strings.HasSuffix(host, h[1:]) && !strings.Contains(strings.TrimSuffix(host, h[1:]), ".")) {
			return true
		}
	}
	return false
}

func pickLaterCert(cur, c *domainDetailCert) *domainDetailCert {
	if cur == nil || c.DaysLeft > cur.DaysLeft {
		return c
	}
	return cur
}

func certDaysLeft(notAfter string) int {
	t, err := time.Parse(time.RFC3339, notAfter)
	if err != nil {
		return 0
	}
	return int(time.Until(t).Hours() / 24)
}

func (rt *Router) certChecks(ctx context.Context, c *domainDetailCert) []domainDetailCheck {
	window := rt.settingInt(ctx, runtimesettings.KeyDashboardCertWindowDays, defaultCertWindowDays)
	fix := &domainDetailCheckFix{Action: "open_certificates", Href: "/api/v1/cloudflare/certificates"}
	switch {
	case c.DaysLeft < 0:
		return []domainDetailCheck{{ID: "cert_expired", Status: "fail", Message: "the certificate has expired", Fix: fix}}
	case c.DaysLeft <= window:
		return []domainDetailCheck{{ID: "cert_expiring", Status: "warn", Message: "the certificate expires soon", Fix: fix}}
	}
	return nil
}

// domainHealthSection adds the stored probe result; a missing one stays null while the refresh runs.
func (rt *Router) domainHealthSection(ctx context.Context, host string, out map[string]any) []domainDetailCheck {
	e, found := rt.domainHealthFor(ctx, host)
	if !found {
		out["health"] = nil
		return nil
	}
	out["health"] = map[string]any{
		"reachable":    domainReachable{OK: e.reachable, CheckedAt: e.checkedAt.Format(time.RFC3339), LatencyMS: e.latencyMS},
		"https":        domainOK{OK: e.https},
		"dns_resolves": domainOK{OK: e.dns},
	}
	var cs []domainDetailCheck
	if !e.dns {
		cs = append(cs, domainDetailCheck{ID: "dns_not_resolving", Status: "fail", Message: "the hostname does not resolve", Fix: &domainDetailCheckFix{Action: "open_dns", Href: "/api/v1/dns/zones"}})
	} else if !e.reachable {
		cs = append(cs, domainDetailCheck{ID: "unreachable", Status: "fail", Message: "the site did not answer over https", Fix: &domainDetailCheckFix{Action: "open_domain", Href: "/api/v1/domains"}})
	}
	return cs
}

type domainDiscardWriter struct{ h http.Header }

func (d domainDiscardWriter) Header() http.Header       { return d.h }
func (domainDiscardWriter) Write(b []byte) (int, error) { return len(b), nil }
func (domainDiscardWriter) WriteHeader(int)             {}

// domainActivity returns the newest local activity rows of the zone; remote logs are never read here.
func (rt *Router) domainActivity(r *http.Request, zoneID string, rows int) []cloudflareActivityItem {
	req := r.Clone(r.Context())
	u := *r.URL
	u.RawQuery = url.Values{"zone": {zoneID}}.Encode()
	req.URL = &u
	q, bad := parseCloudflareActivityQuery(req, rows)
	if bad != "" {
		return []cloudflareActivityItem{}
	}
	q.localOnly, q.zone, q.limit = true, zoneID, rows
	vw, ok := rt.cloudflareActivityViewer(domainDiscardWriter{h: http.Header{}}, req)
	if !ok {
		return []cloudflareActivityItem{}
	}
	items, _, _, _ := rt.activityRows(r.Context(), q, vw, q.limit, cloudflareActivityListChunk)
	sort.SliceStable(items, func(i, j int) bool { return items[i].At > items[j].At })
	if len(items) > rows {
		items = items[:rows]
	}
	if items == nil {
		items = []cloudflareActivityItem{}
	}
	return items
}
