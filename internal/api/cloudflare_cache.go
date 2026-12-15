package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/cdn"
	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/dnsrecords"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudflareCacheBodyLimit = 1 << 20
	// Structural caps: how much of a purge the plan and audit row echo, and how long one value may be.
	cloudflarePurgeSampleMax = 10
	cloudflarePurgeValueMax  = 4096
	cloudflarePurgeAllReason = "clears the whole edge cache of a zone"
	cloudflarePurgeBulkWhy   = "clears a large number of cached objects at once"
	defaultPurgeMaxItems     = 500
	defaultHubReadCacheMax   = 1024
	defaultAnalyticsMaxDays  = 30
	defaultAnalyticsHourDays = 3
	cloudflareStepHour       = "hour"
	cloudflareStepDay        = "day"
)

var cloudflarePurgeHostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

type hubReadEntry[V any] struct {
	v       V
	expires time.Time
}

// hubReadCache reuses a read for the read-cache window and merges identical in-flight reads.
type hubReadCache[V any] struct {
	mu sync.Mutex
	m  map[string]hubReadEntry[V]
	sf singleflight.Group
}

func (c *hubReadCache[V]) get(key string) (V, bool) {
	// ref: a2b5cbd05c03
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || time.Now().After(e.expires) {
		delete(c.m, key)
		var zero V
		return zero, false
	}
	return e.v, true
}

func (c *hubReadCache[V]) put(key string, v V, ttl time.Duration, maxEntries int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]hubReadEntry[V]{}
	}
	now := time.Now()
	for k, e := range c.m {
		if now.After(e.expires) {
			delete(c.m, k)
		}
	}
	for len(c.m) >= maxEntries {
		oldest, first := "", true
		var at time.Time
		for k, e := range c.m {
			if first || e.expires.Before(at) {
				oldest, at, first = k, e.expires, false
			}
		}
		delete(c.m, oldest)
	}
	c.m[key] = hubReadEntry[V]{v: v, expires: now.Add(ttl)}
}

// drop forgets one key, so a pass that carried a failed section is asked again next time.
func (c *hubReadCache[V]) drop(key string) {
	c.mu.Lock()
	delete(c.m, key)
	c.mu.Unlock()
}

// load returns a fresh cached value or runs fn once for every concurrent caller; failures are never cached.
func (c *hubReadCache[V]) load(key string, ttl time.Duration, maxEntries int, fn func() (V, error)) (V, error) {
	if ttl > 0 {
		if v, ok := c.get(key); ok {
			return v, nil
		}
	}
	res, err, _ := c.sf.Do(key, func() (any, error) {
		v, err := fn()
		if err == nil && ttl > 0 {
			c.put(key, v, ttl, maxEntries)
		}
		return v, err
	})
	if err != nil {
		var zero V
		return zero, err
	}
	return res.(V), nil
}

var (
	cloudflareZoneNames      hubReadCache[string]
	cloudflareAnalyticsReads hubReadCache[cloudflareAnalytics]
)

func cloudflareCacheScope(r *http.Request) store.CloudflareScope {
	return store.CloudflareScope{Zone: r.PathValue("zone_id"), Area: "edge"}
}

// cacheZoneID validates the zone path value before it reaches any upstream URL.
func cacheZoneID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("zone_id")
	if !cloudflareZoneIDRE.MatchString(id) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_zone_id", "the zone must be given as its 32 character id")
		return "", false
	}
	return id, true
}

// cacheToken returns the hub token of one feature, or writes the coded answer naming why there is none.
func (rt *Router) cacheToken(w http.ResponseWriter, r *http.Request, feature string) (string, bool) {
	if rt.cloudflareHub == nil {
		writeCloudflareError(w, http.StatusNotImplemented, "not_available", "cloudflare is not configured on this control plane")
		return "", false
	}
	tok, err := rt.cloudflareHub.TokenFor(r.Context(), feature)
	if err != nil {
		rt.internalError(w, "api: cloudflare cache token", err)
		return "", false
	}
	if tok == "" {
		writeCloudflareError(w, http.StatusNotFound, "not_connected", "cloudflare is not connected or the token cannot use "+feature)
		return "", false
	}
	return tok, true
}

// cacheError maps a Cloudflare read or write failure to a coded answer; the token never reaches a message.
func (rt *Router) cacheError(w http.ResponseWriter, msg string, err error) {
	if errors.Is(err, cloudflarehub.ErrNotFound) {
		writeCloudflareError(w, http.StatusNotFound, "zone_not_found", "no such zone")
		return
	}
	rt.workersError(w, msg, err)
}

func (rt *Router) hubReadCacheMax(ctx context.Context) int {
	return rt.settingInt(ctx, runtimesettings.KeyCloudflareHubReadCacheMaxEntries, defaultHubReadCacheMax)
}

// cacheZoneName reads a zone's name, reused for the read-cache window.
func (rt *Router) cacheZoneName(ctx context.Context, c *cloudflarehub.Console, zoneID string) (string, error) {
	return cloudflareZoneNames.load(cloudflareConsoleBase+"|"+zoneID, rt.workersReadCacheTTL(ctx), rt.hubReadCacheMax(ctx), func() (string, error) {
		return c.ZoneName(context.WithoutCancel(ctx), zoneID)
	})
}

type cloudflareDevMode struct {
	On        bool    `json:"on"`
	ExpiresAt *string `json:"expires_at"`
}

type cloudflareCachePurge struct {
	At     string `json:"at"`
	By     string `json:"by"`
	Kind   string `json:"kind"`
	Count  int    `json:"count"`
	Source string `json:"source"`
}

type cloudflareCacheStatus struct {
	ZoneID          string                 `json:"zone_id"`
	CacheLevel      string                 `json:"cache_level"`
	BrowserTTL      int                    `json:"browser_ttl"`
	DevelopmentMode cloudflareDevMode      `json:"development_mode"`
	AlwaysOnline    bool                   `json:"always_online"`
	TieredCache     bool                   `json:"tiered_cache"`
	RecentPurges    []cloudflareCachePurge `json:"recent_purges"`
}

func devModeView(s cloudflarehub.CacheSettings) cloudflareDevMode {
	v := cloudflareDevMode{On: s.DevMode}
	if s.DevMode && !s.DevModeExpires.IsZero() {
		e := s.DevModeExpires.UTC().Format(time.RFC3339)
		v.ExpiresAt = &e
	}
	return v
}

func (rt *Router) recentZonePurges(ctx context.Context, zoneName string, showBy bool) []cloudflareCachePurge {
	out := []cloudflareCachePurge{}
	for _, rec := range rt.cdnPurgeHistory(ctx).List(cdn.ZoneKey(zoneName), 0) {
		src := rec.Source
		if src == "" {
			src = cdn.SourceApp
		}
		by := ""
		if showBy {
			by = rec.By
		}
		out = append(out, cloudflareCachePurge{At: rec.At.UTC().Format(time.RFC3339), By: by, Kind: rec.Kind, Count: rec.Count, Source: src})
	}
	return out
}

func (rt *Router) handleGetCloudflareCache(w http.ResponseWriter, r *http.Request) {
	zoneID, ok := cacheZoneID(w, r)
	if !ok {
		return
	}
	tok, ok := rt.cacheToken(w, r, cloudflarehub.FeatureZones)
	if !ok {
		return
	}
	c := rt.workersConsole(tok)
	ctx := r.Context()
	name, err := rt.cacheZoneName(ctx, c, zoneID)
	if err != nil {
		rt.cacheError(w, "api: cloudflare cache: read zone", err)
		return
	}
	st, err := c.CacheSettings(ctx, zoneID, time.Now())
	if err != nil {
		rt.cacheError(w, "api: cloudflare cache: read settings", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareCacheStatus{ZoneID: zoneID, CacheLevel: st.CacheLevel, BrowserTTL: st.BrowserTTL, DevelopmentMode: devModeView(st),
		AlwaysOnline: st.AlwaysOnline, TieredCache: c.TieredCache(ctx, zoneID), RecentPurges: rt.recentZonePurges(ctx, name, rt.canWriteZoneEdge(r, zoneID))})
}

type cloudflarePurgeRequest struct {
	URLs       []string `json:"urls"`
	Tags       []string `json:"tags"`
	Hosts      []string `json:"hosts"`
	Prefixes   []string `json:"prefixes"`
	Everything bool     `json:"everything"`
	DryRun     bool     `json:"dry_run"`
}

// spec returns the one purge kind the request names, or a reason it does not name exactly one.
func (q cloudflarePurgeRequest) spec() (cdn.Spec, string) {
	var picked []cdn.Spec
	for _, s := range []cdn.Spec{{Kind: cdn.KindURLs, Values: q.URLs}, {Kind: cdn.KindTags, Values: q.Tags}, {Kind: cdn.KindHosts, Values: q.Hosts}, {Kind: cdn.KindPrefixes, Values: q.Prefixes}} {
		if len(s.Values) > 0 {
			picked = append(picked, s)
		}
	}
	if q.Everything {
		picked = append(picked, cdn.Spec{Kind: cdn.KindEverything})
	}
	if len(picked) != 1 {
		return cdn.Spec{}, "name exactly one of urls, tags, hosts, prefixes or everything"
	}
	return picked[0], ""
}

// cleanPurgeValues trims, rejects empty or oversized values and drops repeats.
func cleanPurgeValues(in []string) ([]string, bool) {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || len(v) > cloudflarePurgeValueMax || strings.ContainsAny(v, "\x00\r\n") {
			return nil, false
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out, true
}

// purgeValueHost names the host a purge value points at, or false when the value is malformed for its kind.
func purgeValueHost(kind, v string) (string, bool) {
	switch kind {
	case cdn.KindURLs:
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return "", false
		}
		return strings.ToLower(u.Hostname()), true
	case cdn.KindHosts, cdn.KindPrefixes:
		if strings.Contains(v, "://") {
			return "", false
		}
		host, _, _ := strings.Cut(v, "/")
		host, _, _ = strings.Cut(host, ":")
		host = strings.ToLower(host)
		return host, cloudflarePurgeHostRE.MatchString(host)
	}
	return "", true
}

func hostOnZone(host, zone string) bool {
	return host == zone || strings.HasSuffix(host, "."+zone)
}

type cloudflarePurgePlan struct {
	Kind    string   `json:"kind"`
	Count   int      `json:"count"`
	Sample  []string `json:"sample"`
	Batches int      `json:"batches"`
}

// purgeSampleValue drops credentials, query and fragment from a URL so signed links never reach a plan or audit row.
func purgeSampleValue(kind, v string) string {
	if kind != cdn.KindURLs {
		return v
	}
	u, err := url.Parse(v)
	if err != nil {
		return ""
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}

func purgePlan(s cdn.Spec) cloudflarePurgePlan {
	sample := []string{}
	for i, v := range s.Values {
		if i >= cloudflarePurgeSampleMax {
			break
		}
		sample = append(sample, purgeSampleValue(s.Kind, v))
	}
	return cloudflarePurgePlan{Kind: s.Kind, Count: s.Count(), Sample: sample, Batches: len(s.Batches())}
}

// purgeNeedsStepUp is true for a purge of everything, for a count over the live bulk threshold and
// for a host or prefix that reaches the whole zone.
func (rt *Router) purgeNeedsStepUp(ctx context.Context, s cdn.Spec, zoneName string) (bool, string) {
	if s.Kind == cdn.KindEverything {
		return true, cloudflarePurgeAllReason
	}
	if rt.hubBulkNeedsStepUp(ctx, len(s.Values)) {
		return true, cloudflarePurgeBulkWhy
	}
	if s.Kind == cdn.KindHosts || s.Kind == cdn.KindPrefixes {
		for _, v := range s.Values {
			if purgeReachesZone(s.Kind, v, zoneName) {
				return true, cloudflarePurgeAllReason
			}
		}
	}
	return false, ""
}

// purgeReachesZone is true for the zone apex as a host, or an apex prefix with no path or only "/".
func purgeReachesZone(kind, v, zoneName string) bool {
	host, path, hasPath := strings.Cut(v, "/")
	host, _, _ = strings.Cut(host, ":")
	if !strings.EqualFold(host, zoneName) {
		return false
	}
	return kind == cdn.KindHosts || !hasPath || strings.Trim(path, "/") == ""
}

type cloudflareCachePlanResult struct {
	Plan     any                  `json:"plan"`
	Critical bool                 `json:"critical"`
	StepUp   *cloudflareDNSStepUp `json:"step_up"`
}

// readPurgeSpec validates the body and the zone ownership of its values; false means a response was written.
func (rt *Router) readPurgeSpec(w http.ResponseWriter, r *http.Request, zoneID string) (spec cdn.Spec, dry bool, zoneName string, ok bool) {
	req, ok := decodeJSON[cloudflarePurgeRequest](w, r, cloudflareCacheBodyLimit)
	if !ok {
		return cdn.Spec{}, false, "", false
	}
	spec, why := req.spec()
	if why != "" {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_purge", why)
		return cdn.Spec{}, false, "", false
	}
	if spec.Kind != cdn.KindEverything {
		vals, clean := cleanPurgeValues(spec.Values)
		if !clean {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_purge", "a value is empty, too long or not valid for its kind")
			return cdn.Spec{}, false, "", false
		}
		if limit := rt.settingInt(r.Context(), runtimesettings.KeyCloudflarePurgeMaxItems, defaultPurgeMaxItems); len(vals) > limit {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_purge", "a purge may name at most the configured number of items")
			return cdn.Spec{}, false, "", false
		}
		spec.Values = vals
	}
	name, ok := rt.checkPurgeZone(w, r, zoneID, spec)
	return spec, wantsDryRun(r, req.DryRun), name, ok
}

// checkPurgeZone refuses values whose host is not on the zone; tags and everything carry no host.
func (rt *Router) checkPurgeZone(w http.ResponseWriter, r *http.Request, zoneID string, spec cdn.Spec) (string, bool) {
	if spec.Kind == cdn.KindTags || spec.Kind == cdn.KindEverything {
		return "", true
	}
	tok, ok := rt.cacheToken(w, r, cloudflarehub.FeatureZones)
	if !ok {
		return "", false
	}
	name, err := rt.cacheZoneName(r.Context(), rt.workersConsole(tok), zoneID)
	if err != nil {
		rt.cacheError(w, "api: cloudflare cache: read zone", err)
		return "", false
	}
	for _, v := range spec.Values {
		host, valid := purgeValueHost(spec.Kind, v)
		if !valid {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_purge", "a value is empty, too long or not valid for its kind")
			return "", false
		}
		if !hostOnZone(host, name) {
			writeCloudflareError(w, http.StatusBadRequest, "url_outside_zone", host+" is not on the zone "+name)
			return "", false
		}
	}
	return name, true
}

func (rt *Router) handlePurgeCloudflareCache(w http.ResponseWriter, r *http.Request) {
	zoneID, ok := cacheZoneID(w, r)
	if !ok {
		return
	}
	spec, dry, zoneName, ok := rt.readPurgeSpec(w, r, zoneID)
	if !ok {
		return
	}
	critical, reason := rt.purgeNeedsStepUp(r.Context(), spec, zoneName)
	plan := purgePlan(spec)
	if dry {
		res := cloudflareCachePlanResult{Plan: map[string]any{"purge": plan}, Critical: critical, StepUp: &cloudflareDNSStepUp{Required: critical, Reason: reason}}
		writeJSON(w, http.StatusOK, res)
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, critical, reason) {
		return
	}
	purgeTok, ok := rt.cacheToken(w, r, cloudflarehub.FeatureCachePurge)
	if !ok {
		return
	}
	zoneTok, ok := rt.cacheToken(w, r, cloudflarehub.FeatureZones)
	if !ok {
		return
	}
	name := zoneName
	if name == "" {
		var err error
		if name, err = rt.cacheZoneName(r.Context(), rt.workersConsole(zoneTok), zoneID); err != nil {
			rt.cacheError(w, "api: cloudflare cache: read zone", err)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), cdnPurgeBudget())
	defer cancel()
	done, perr := cdn.RunSpec(ctx, &dnsrecords.CloudflareAPI{Token: purgeTok, BaseURL: cloudflareConsoleBase}, zoneID, spec)
	rt.recordHubPurge(r, name, spec, perr)
	detail := map[string]any{"zone": zoneID, "kind": spec.Kind, "count": plan.Count, "sample": plan.Sample, "batches": plan.Batches, "batches_done": done}
	if perr != nil {
		detail["failed"] = true
		rt.auditCloud(r, "cloudflare.cache.purge", detail)
		rt.purgeError(w, perr, done, plan.Batches)
		return
	}
	rt.auditCloud(r, "cloudflare.cache.purge", detail)
	writeJSON(w, http.StatusOK, map[string]any{"purged": true, "zone_id": zoneID, "kind": spec.Kind, "count": plan.Count, "batches": plan.Batches})
}

// recordHubPurge adds the attempt to the zone's purge history, the same list app and deploy purges write.
func (rt *Router) recordHubPurge(r *http.Request, zoneName string, spec cdn.Spec, err error) {
	_, id, name, _ := rt.currentActor(r)
	by := name
	if by == "" {
		by = id
	}
	rec := cdn.PurgeRecord{At: time.Now().UTC(), Trigger: cdn.TriggerManual, Scope: spec.Kind, Provider: cdn.ProviderCloudflare, Zones: []string{zoneName}, OK: err == nil,
		Kind: spec.Kind, Count: spec.Count(), Source: cdn.SourceHub, By: by}
	if err != nil {
		rec.Error = err.Error()
	}
	rt.cdnPurgeHistory(r.Context()).Add(cdn.ZoneKey(zoneName), rec)
}

// purgeError maps a purge failure; provider messages never carry the token.
func (rt *Router) purgeError(w http.ResponseWriter, err error, done, total int) {
	status, code := http.StatusBadGateway, "cloudflare_error"
	if errors.Is(err, dnsrecords.ErrRateLimited) {
		status, code = http.StatusTooManyRequests, "rate_limited"
	}
	writeJSON(w, status, map[string]any{"error": code, "message": err.Error(), "batches_done": done, "batches": total})
}

type cloudflareDevModeRequest struct {
	On     *bool `json:"on"`
	DryRun bool  `json:"dry_run"`
}

func (rt *Router) handlePutCloudflareDevMode(w http.ResponseWriter, r *http.Request) {
	zoneID, ok := cacheZoneID(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareDevModeRequest](w, r, cloudflareWorkersBodyLimit)
	if !ok {
		return
	}
	if req.On == nil {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "on must be true or false")
		return
	}
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, cloudflareCachePlanResult{Plan: map[string]any{"development_mode": map[string]bool{"on": *req.On}}, StepUp: &cloudflareDNSStepUp{}})
		return
	}
	tok, ok := rt.cacheToken(w, r, cloudflarehub.FeatureZones)
	if !ok {
		return
	}
	c := rt.workersConsole(tok)
	detail := map[string]any{"zone": zoneID, "on": *req.On}
	if err := c.SetDevelopmentMode(r.Context(), zoneID, *req.On); err != nil {
		detail["failed"] = true
		rt.auditCloud(r, "cloudflare.cache.dev_mode.set", detail)
		rt.cacheError(w, "api: cloudflare cache: set development mode", err)
		return
	}
	rt.auditCloud(r, "cloudflare.cache.dev_mode.set", detail)
	view := cloudflareDevMode{On: *req.On}
	if st, err := c.CacheSettings(r.Context(), zoneID, time.Now()); err == nil {
		view = devModeView(st)
	}
	writeJSON(w, http.StatusOK, map[string]any{"zone_id": zoneID, "development_mode": view})
}

type cloudflareAnalyticsTotals struct {
	Requests       int64 `json:"requests"`
	CachedRequests int64 `json:"cached_requests"`
	Bytes          int64 `json:"bytes"`
	CachedBytes    int64 `json:"cached_bytes"`
	Threats        int64 `json:"threats"`
	Status4xx      int64 `json:"status_4xx"`
	Status5xx      int64 `json:"status_5xx"`
}

type cloudflareAnalyticsRange struct {
	Since string `json:"since"`
	Until string `json:"until"`
	Step  string `json:"step"`
}

type cloudflareAnalytics struct {
	Series []cloudflarehub.AnalyticsPoint `json:"series"`
	Totals cloudflareAnalyticsTotals      `json:"totals"`
	Range  cloudflareAnalyticsRange       `json:"range"`
}

func parseAnalyticsTime(s string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), true
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

// analyticsWindow reads and validates the range; an empty until means the end of the current hour and an empty since one day before it.
func (rt *Router) analyticsWindow(ctx context.Context, q url.Values, now time.Time) (since, until time.Time, step, why string) {
	until = now.UTC().Truncate(time.Hour).Add(time.Hour)
	if v := q.Get("until"); v != "" {
		t, ok := parseAnalyticsTime(v)
		if !ok {
			return since, until, "", "until must be an RFC 3339 time or a date"
		}
		until = t
	}
	since = until.Add(-24 * time.Hour)
	if v := q.Get("since"); v != "" {
		t, ok := parseAnalyticsTime(v)
		if !ok {
			return since, until, "", "since must be an RFC 3339 time or a date"
		}
		since = t
	}
	if !since.Before(until) {
		return since, until, "", "since must be before until"
	}
	maxSpan := time.Duration(rt.settingInt(ctx, runtimesettings.KeyCloudflareAnalyticsMaxDays, defaultAnalyticsMaxDays)) * 24 * time.Hour
	hourSpan := time.Duration(rt.settingInt(ctx, runtimesettings.KeyCloudflareAnalyticsHourlyMaxDays, defaultAnalyticsHourDays)) * 24 * time.Hour
	span := until.Sub(since)
	if span > maxSpan {
		return since, until, "", "the range is longer than the configured maximum"
	}
	step = q.Get("step")
	switch step {
	case "":
		step = cloudflareStepDay
		if span <= hourSpan {
			step = cloudflareStepHour
		}
	case cloudflareStepHour:
		if span > hourSpan {
			return since, until, "", "hourly buckets are only available for shorter ranges, use step=day"
		}
	case cloudflareStepDay:
	default:
		return since, until, "", "step must be hour or day"
	}
	// Whole buckets keep the cache key stable and match what Cloudflare groups by.
	unit := time.Hour
	if step == cloudflareStepDay {
		unit = 24 * time.Hour
	}
	since = since.Truncate(unit)
	if cut := until.Truncate(unit); !cut.Equal(until) {
		until = cut.Add(unit)
	}
	if until.Sub(since) > maxSpan {
		return since, until, "", "the range is longer than the configured maximum"
	}
	return since, until, step, ""
}

func sumAnalytics(series []cloudflarehub.AnalyticsPoint) cloudflareAnalyticsTotals {
	var t cloudflareAnalyticsTotals
	for _, p := range series {
		t.Requests += p.Requests
		t.CachedRequests += p.CachedRequests
		t.Bytes += p.Bytes
		t.CachedBytes += p.CachedBytes
		t.Threats += p.Threats
		t.Status4xx += p.Status4xx
		t.Status5xx += p.Status5xx
	}
	return t
}

func (rt *Router) handleGetCloudflareAnalytics(w http.ResponseWriter, r *http.Request) {
	zoneID, ok := cacheZoneID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	since, until, step, why := rt.analyticsWindow(ctx, r.URL.Query(), time.Now())
	if why != "" {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_range", why)
		return
	}
	tok, ok := rt.cacheToken(w, r, cloudflarehub.FeatureZones)
	if !ok {
		return
	}
	c := rt.workersConsole(tok)
	key := strings.Join([]string{cloudflareConsoleBase, zoneID, since.Format(time.RFC3339), until.Format(time.RFC3339), step}, "|")
	res, err := cloudflareAnalyticsReads.load(key, rt.workersReadCacheTTL(ctx), rt.hubReadCacheMax(ctx), func() (cloudflareAnalytics, error) {
		// The shared read outlives the first caller, so it must not die with that request.
		series, err := c.Analytics(context.WithoutCancel(ctx), zoneID, since, until, step == cloudflareStepHour)
		if err != nil {
			return cloudflareAnalytics{}, err
		}
		return cloudflareAnalytics{Series: series, Totals: sumAnalytics(series),
			Range: cloudflareAnalyticsRange{Since: since.Format(time.RFC3339), Until: until.Format(time.RFC3339), Step: step}}, nil
	})
	if err != nil {
		rt.cacheError(w, "api: cloudflare analytics", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// canWriteZoneEdge reports whether the caller holds edge.write on the zone, which decides who sees purge actors.
func (rt *Router) canWriteZoneEdge(r *http.Request, zoneID string) bool {
	ptype, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return false
	}
	res := store.CloudflareScope{Zone: zoneID, Area: "edge"}
	in := cloudflareAuthzInput{Action: store.CloudflareActionEdgeWrite, Scope: res, Now: time.Now().UTC(), Root: hasAbility(abilities, AbilityRoot)}
	denied, err := rt.cloudflareDenied(r.Context(), ptype, pid, cloudflareActionAbility(store.CloudflareActionEdgeWrite), res)
	if err != nil {
		return false
	}
	in.Denied = denied
	if !in.Root && !denied {
		db, ok := rt.cloudflareGrantStore()
		if !ok {
			return false
		}
		if in.Grants, err = rt.cloudflareGrantsFor(r.Context(), db, ptype, pid); err != nil {
			return false
		}
	}
	return authorizeCloudflare(in).Allowed
}
