package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	sourceAll        = "all"
	sourceLevelrail  = "levelrail"
	sourceCloudflare = "cloudflare"

	domainKindCloudflare = "cloudflare"
	// domainsMetaHeader carries the Cloudflare cache meta on array bodies that have no envelope.
	domainsMetaHeader = "X-Levelrail-Cloudflare-Meta"
)

// cloudflareReadMeta says how fresh the Cloudflare rows of a unified read are.
type cloudflareReadMeta struct {
	Cached     bool `json:"cached"`
	Stale      bool `json:"stale"`
	AgeSeconds int  `json:"age_seconds"`
	Pending    bool `json:"pending"`
}

type cloudflareListMeta struct {
	Cloudflare cloudflareReadMeta `json:"cloudflare"`
}

// readSource parses ?source and answers 400 invalid_source for anything else.
func readSource(w http.ResponseWriter, r *http.Request) (string, bool) {
	// ref: b177e71d77b2
	switch s := r.URL.Query().Get("source"); s {
	case "", sourceAll:
		return sourceAll, true
	case sourceLevelrail, sourceCloudflare:
		return s, true
	}
	writeCloudflareError(w, http.StatusBadRequest, "invalid_source", "source must be all, levelrail or cloudflare")
	return "", false
}

// hubCached fills out from the hub read layer entry of path and never calls Cloudflare on the
// request path: a miss starts the shared refresh in the background and reports pending.
func (rt *Router) hubCached(r *http.Request, kind, path string, pv map[string]string, h http.HandlerFunc, out any) cloudflareReadMeta {
	var meta cloudflareReadMeta
	if rt.cloudflareHub == nil || !rt.hubLayerActive() {
		return meta
	}
	ctx := r.Context()
	req := r.Clone(ctx)
	u := *r.URL
	u.Path, u.RawQuery = path, ""
	req.URL = &u
	for k, v := range pv {
		req.SetPathValue(k, v)
	}
	key, ok := rt.hubKey(req)
	if !ok {
		return meta
	}
	rt.applyHubGuard(ctx)
	ttl := rt.hubTTL(ctx, kind)
	window := ttl + time.Duration(rt.hubInt(ctx, runtimesettings.KeyCloudflareCacheStaleMaxSecs, defaultStaleMaxSec))*time.Second
	maxEntries := rt.hubReadCacheMax(ctx)
	l := cloudflareHubLayer
	if e := l.get(key); e != nil {
		if age := time.Since(e.fetched); age < window && json.Unmarshal(e.body, out) == nil {
			meta.Cached, meta.AgeSeconds, meta.Stale = true, int(age.Seconds()), age >= ttl
			if meta.Stale {
				l.refresh(req, key, kind, h, maxEntries)
			}
			return meta
		}
	}
	meta.Pending = true
	l.refresh(req, key, kind, h, maxEntries)
	return meta
}

// worseMeta merges two section metas: the least fresh one wins.
func worseMeta(a, b cloudflareReadMeta) cloudflareReadMeta {
	return cloudflareReadMeta{Cached: a.Cached && b.Cached, Stale: a.Stale || b.Stale, AgeSeconds: max(a.AgeSeconds, b.AgeSeconds), Pending: a.Pending || b.Pending}
}

// cloudflareViewFilter answers which zones the caller may see under cloudflare.view, the way
// requireCloudflareAccess decides it.
func (rt *Router) cloudflareViewFilter(r *http.Request, area string) (func(zoneID string) bool, error) {
	pt, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return nil, err
	}
	root := hasAbility(abilities, AbilityRoot)
	var grants []store.CloudflareGrant
	if !root {
		if pt == store.PrincipalTypeToken && !hasAbility(abilities, AbilityRead) {
			return func(string) bool { return false }, nil
		}
		if db, ok := rt.cloudflareGrantStore(); ok {
			if grants, err = rt.cloudflareGrantsFor(r.Context(), db, pt, pid); err != nil {
				return nil, err
			}
		}
	}
	now := time.Now().UTC()
	return func(zone string) bool {
		scope := store.CloudflareScope{Zone: zone, Area: area}
		denied, derr := rt.cloudflareDenied(r.Context(), pt, pid, AbilityRead, scope)
		if derr != nil {
			return false
		}
		return authorizeCloudflare(cloudflareAuthzInput{Action: store.CloudflareActionView, Scope: scope, Now: now, Root: root, Denied: denied, Grants: grants}).Allowed
	}, nil
}

// visibleCloudflareZones are the cached zones the caller may view.
func (rt *Router) visibleCloudflareZones(r *http.Request, area string) ([]cloudflarehub.Zone, cloudflareReadMeta, error) {
	var body cloudflareZonesResponse
	meta := rt.hubCached(r, "zones", hubAPIBase+"/zones", nil, rt.handleListCloudflareZones, &body)
	if len(body.Zones) == 0 {
		return nil, meta, nil
	}
	view, err := rt.cloudflareViewFilter(r, area)
	if err != nil {
		return nil, meta, err
	}
	out := body.Zones[:0:0]
	for _, z := range body.Zones {
		if view(z.ID) {
			out = append(out, z)
		}
	}
	return out, meta, nil
}

// cachedCloudflareRecords are a zone's cached DNS records.
func (rt *Router) cachedCloudflareRecords(r *http.Request, zoneID string) ([]cloudflarehub.DNSRecord, cloudflareReadMeta) {
	var body cloudflareDNSList
	meta := rt.hubCached(r, "dns", hubAPIBase+"/zones/"+zoneID+"/dns", map[string]string{"zone": zoneID}, rt.handleListCloudflareDNS, &body)
	return sortedDNS(body.Items), meta
}

// matchCloudflareZone picks the zone with the longest suffix match for host.
func matchCloudflareZone(host string, zones []cloudflarehub.Zone) (cloudflarehub.Zone, bool) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	var best cloudflarehub.Zone
	found := false
	for _, z := range zones {
		name := strings.ToLower(z.Name)
		if (host == name || strings.HasSuffix(host, "."+name)) && (!found || len(name) > len(best.Name)) {
			best, found = z, true
		}
	}
	return best, found
}

// mergeCloudflareDomains tags the rows of a domains list and adds the zones Cloudflare knows.
func (rt *Router) mergeCloudflareDomains(w http.ResponseWriter, r *http.Request, rows []domainResource, source string) []domainResource {
	zones, meta, err := rt.visibleCloudflareZones(r, "")
	if err != nil {
		rt.internalError(w, "api: list domains: cloudflare visibility", err)
		return rows
	}
	if raw, merr := json.Marshal(cloudflareListMeta{Cloudflare: meta}); merr == nil {
		w.Header().Set(domainsMetaHeader, string(raw))
	}
	cf := sourceCloudflare
	have := map[string]bool{}
	var out []domainResource
	for _, d := range rows {
		d.Source = sourceLevelrail
		if z, ok := matchCloudflareZone(d.Domain, zones); ok {
			d.ManagedBy, d.ZoneID = cf, z.ID
		}
		have[d.Domain] = true
		if source != sourceCloudflare {
			out = append(out, d)
		}
	}
	if source == sourceLevelrail {
		return out
	}
	for _, z := range zones {
		if have[z.Name] && source != sourceCloudflare {
			continue
		}
		out = append(out, domainResource{Domain: z.Name, Kind: domainKindCloudflare, Source: cf, ManagedBy: cf, ZoneID: z.ID})
	}
	return out
}

// cachedCloudflareRecordSets maps a zone's cached records to record sets for the DNS zones view.
func (rt *Router) cachedCloudflareRecordSets(r *http.Request, zoneID string) ([]dnszones.RecordSet, cloudflareReadMeta) {
	recs, meta := rt.cachedCloudflareRecords(r, zoneID)
	sets := make([]dnszones.RecordSet, 0, len(recs))
	for _, rec := range recs {
		sets = append(sets, dnszones.RecordSet{Name: rec.Name, Type: rec.Type, TTL: rec.TTL, Values: []string{rec.Content}, Proxied: rec.Proxied, Comment: rec.Comment})
	}
	return sets, meta
}
