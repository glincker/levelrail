package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	hubCacheHeader     = "X-Levelrail-Cache"
	hubAgeHeader       = "X-Levelrail-Age"
	hubNoStoreHeader   = "X-Levelrail-No-Store"
	hubCacheHit        = "hit"
	hubCacheMiss       = "miss"
	hubCacheStale      = "stale"
	hubAPIBase         = "/api/v1/cloudflare"
	defaultSectionSec  = 8
	defaultStaleMaxSec = 3600
	// defaultBreakerCooldownSec mirrors the registry default for cloudflare.breaker_cooldown_secs.
	defaultBreakerCooldownSec = 30
	defaultSyncGapSec         = 30
	hubKeySep                 = "\x00"
)

// hubLayerWithoutSettings lets unit tests exercise the layer on a router that has no runtime settings.
var hubLayerWithoutSettings bool

type hubLayerEntry struct {
	status  int
	ctype   string
	body    []byte
	etag    string
	fetched time.Time
	kind    string
	metaOK  bool
	// degraded entries carry an unavailable source; they stay fresh only for the breaker cooldown.
	degraded bool
}

// hubLayer is the shared read layer in front of every Cloudflare GET: per-key entries, singleflight refreshes and write invalidation.
type hubLayer struct {
	mu  sync.Mutex
	m   map[string]*hubLayerEntry
	gen uint64
	sf  singleflight.Group
}

var cloudflareHubLayer = &hubLayer{m: map[string]*hubLayerEntry{}}

type hubMeta struct {
	Cached     bool   `json:"cached"`
	Stale      bool   `json:"stale"`
	AgeSeconds int    `json:"age_seconds"`
	CheckedAt  string `json:"checked_at"`
}

func (l *hubLayer) get(key string) *hubLayerEntry {
	// ref: 10aa15af8154
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.m[key]
}

func (l *hubLayer) generation() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.gen
}

// put stores an entry unless a write invalidated the layer since the read began.
func (l *hubLayer) put(key string, e *hubLayerEntry, gen uint64, maxEntries int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if gen != l.gen {
		return
	}
	for len(l.m) >= maxEntries {
		oldest, first := "", true
		var at time.Time
		for k, v := range l.m {
			if first || v.fetched.Before(at) {
				oldest, at, first = k, v.fetched, false
			}
		}
		delete(l.m, oldest)
	}
	l.m[key] = e
}

func (l *hubLayer) reset() { l.invalidate(func(string, *hubLayerEntry) bool { return true }) }

func (l *hubLayer) invalidate(match func(path string, e *hubLayerEntry) bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gen++
	for k, e := range l.m {
		path, _, _ := strings.Cut(k, hubKeySep)
		if match(path, e) {
			delete(l.m, k)
		}
	}
}

// invalidateTree drops a path and everything below it; the overview is always dropped as it summarizes them.
func (l *hubLayer) invalidateTree(paths ...string) {
	l.invalidate(func(p string, e *hubLayerEntry) bool {
		if e.kind == "overview" {
			return true
		}
		for _, t := range paths {
			if p == t || strings.HasPrefix(p, t+"/") {
				return true
			}
		}
		return false
	})
}

func (l *hubLayer) invalidateKinds(kinds ...string) {
	l.invalidate(func(_ string, e *hubLayerEntry) bool {
		for _, k := range kinds {
			if e.kind == k || e.kind == "overview" {
				return true
			}
		}
		return false
	})
}

func (rt *Router) hubLayerActive() bool { return rt.runtimeSettings != nil || hubLayerWithoutSettings }

func (rt *Router) hubInt(ctx context.Context, key string, def int) int {
	if rt.runtimeSettings == nil {
		return def
	}
	return rt.runtimeSettings.Int(ctx, key)
}

func (rt *Router) cloudflareSectionTimeout(ctx context.Context) time.Duration {
	n := rt.hubInt(ctx, runtimesettings.KeyCloudflareOverviewSectionTimeout, defaultSectionSec)
	return time.Duration(max(n, 1)) * time.Second
}

// applyHubGuard pushes the live settings into the shared request guard before a request spends budget.
func (rt *Router) applyHubGuard(ctx context.Context) {
	if rt.runtimeSettings == nil {
		return
	}
	rs := rt.runtimeSettings
	cloudflarehub.SetGuardConfig(cloudflarehub.GuardConfig{
		BudgetPer5m:     rs.Int(ctx, runtimesettings.KeyCloudflareRateBudgetPer5m),
		Fanout:          rs.Int(ctx, runtimesettings.KeyCloudflareFanoutConcurrency),
		BreakerFailures: rs.Int(ctx, runtimesettings.KeyCloudflareBreakerFailures),
		BreakerCooldown: time.Duration(rs.Int(ctx, runtimesettings.KeyCloudflareBreakerCooldownSecs)) * time.Second,
	})
}

// hubTTL is the per-kind TTL; a kind set to 0 falls back to the older hub read cache setting.
func (rt *Router) hubTTL(ctx context.Context, kind string) time.Duration {
	secs := rt.hubInt(ctx, runtimesettings.CloudflareCacheTTLKey(kind), 0)
	if secs <= 0 {
		return rt.workersReadCacheTTL(ctx)
	}
	return time.Duration(secs) * time.Second
}

func (rt *Router) hubKey(r *http.Request) (string, bool) {
	pt, pid, _, err := rt.callerPrincipal(r)
	if err != nil {
		return "", false
	}
	rt.hubScopeOnce.Do(func() { rt.hubScope = strconv.FormatUint(hubScopeSeq.Add(1), 10) })
	return r.URL.Path + hubKeySep + r.URL.Query().Encode() + hubKeySep + pt + "|" + pid + hubKeySep + rt.hubScope, true
}

var hubScopeSeq atomic.Uint64

// hubRead puts one Cloudflare GET handler behind the read layer; it must sit inside the authorization gate.
func (rt *Router) hubRead(kind string, h http.HandlerFunc) http.HandlerFunc {
	return rt.hubReadTTL(kind, rt.hubTTL, h)
}

// hubReadTTL is hubRead with the freshness window of the kind supplied by the provider hub that owns it.
func (rt *Router) hubReadTTL(kind string, ttlOf func(context.Context, string) time.Duration, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if !rt.hubLayerActive() {
			h(w, r)
			return
		}
		rt.applyHubGuard(ctx)
		ttl := ttlOf(ctx, kind)
		key, ok := rt.hubKey(r)
		if ttl <= 0 || !ok {
			w.Header().Set(hubCacheHeader, hubCacheMiss)
			h(w, r)
			return
		}
		window := ttl + time.Duration(rt.hubInt(ctx, runtimesettings.KeyCloudflareCacheStaleMaxSecs, defaultStaleMaxSec))*time.Second
		maxEntries := rt.hubReadCacheMax(ctx)
		l := cloudflareHubLayer
		e := l.get(key)
		now := time.Now()
		fresh := ttl
		if e != nil && e.degraded {
			fresh = min(ttl, time.Duration(rt.hubInt(ctx, runtimesettings.KeyCloudflareBreakerCooldownSecs, defaultBreakerCooldownSec))*time.Second)
		}
		switch {
		case e != nil && now.Sub(e.fetched) < fresh:
			hubServe(w, r, e, hubCacheHit, false)
			return
		case e != nil && now.Sub(e.fetched) < window:
			l.refresh(r, key, kind, h, maxEntries)
			hubServe(w, r, e, hubCacheStale, true)
			return
		}
		select {
		case res := <-l.refresh(r, key, kind, h, maxEntries):
			rec := res.Val.(*overviewBufferedResponse)
			if e != nil && now.Sub(e.fetched) < window && (hubFailed(rec) || hubDegraded(rec)) {
				hubServe(w, r, e, hubCacheStale, true)
				return
			}
			if fresh := l.get(key); fresh != nil && fresh != e && !hubFailed(rec) {
				hubServe(w, r, fresh, hubCacheMiss, false)
				return
			}
			hubReplay(w, rec)
		case <-ctx.Done():
		}
	}
}

// refresh runs the handler once for every concurrent caller and keeps its answer when it is good.
func (l *hubLayer) refresh(r *http.Request, key, kind string, h http.HandlerFunc, maxEntries int) <-chan singleflight.Result {
	return l.sf.DoChan(key, func() (any, error) {
		gen := l.generation()
		rec := &overviewBufferedResponse{header: http.Header{}, status: http.StatusOK}
		h(rec, r.Clone(context.WithoutCancel(r.Context())))
		// A partly failed answer replaces a good copy never, but is kept when nothing else is cached so the page does not refetch at once.
		if !hubFailed(rec) && rec.status == http.StatusOK && rec.header.Get(hubNoStoreHeader) == "" && (!hubDegraded(rec) || l.get(key) == nil) {
			ne := newHubEntry(rec, kind)
			ne.degraded = hubDegraded(rec)
			l.put(key, ne, gen, maxEntries)
		}
		return rec, nil
	})
}

// hubFailed is true for an upstream failure status.
func hubFailed(rec *overviewBufferedResponse) bool {
	return rec.status >= http.StatusInternalServerError || rec.status == http.StatusTooManyRequests
}

// hubDegraded is true for a 200 whose body reports an unavailable source or a failed section.
func hubDegraded(rec *overviewBufferedResponse) bool {
	if rec.status != http.StatusOK {
		return false
	}
	var probe struct {
		Sources       map[string]string `json:"sources"`
		SectionErrors map[string]string `json:"section_errors"`
	}
	if json.Unmarshal(rec.body.Bytes(), &probe) != nil {
		return false
	}
	if len(probe.SectionErrors) > 0 {
		return true
	}
	for _, s := range probe.Sources {
		if s == "unavailable" {
			return true
		}
	}
	return false
}

func newHubEntry(rec *overviewBufferedResponse, kind string) *hubLayerEntry {
	body := append([]byte(nil), rec.body.Bytes()...)
	sum := sha256.Sum256(body)
	e := &hubLayerEntry{status: rec.status, ctype: rec.header.Get("Content-Type"), body: body, kind: kind, fetched: time.Now(),
		etag: `"` + hex.EncodeToString(sum[:12]) + `"`}
	if strings.Contains(e.ctype, "json") {
		t := strings.TrimSpace(string(body))
		var top map[string]json.RawMessage
		if strings.HasPrefix(t, "{") && json.Unmarshal(body, &top) == nil {
			_, has := top["meta"]
			e.metaOK = !has
		}
	}
	return e
}

func hubReplay(w http.ResponseWriter, rec *overviewBufferedResponse) {
	for k, v := range rec.header {
		if k != hubNoStoreHeader {
			w.Header()[k] = v
		}
	}
	w.Header().Set(hubCacheHeader, hubCacheMiss)
	w.WriteHeader(rec.status)
	_, _ = w.Write(rec.body.Bytes())
}

// hubServe answers from an entry with the cache headers, a 304 on a matching ETag, and meta added to object bodies.
func hubServe(w http.ResponseWriter, r *http.Request, e *hubLayerEntry, state string, stale bool) {
	age := int(time.Since(e.fetched).Seconds())
	h := w.Header()
	h.Set(hubCacheHeader, state)
	h.Set(hubAgeHeader, strconv.Itoa(age))
	h.Set("ETag", e.etag)
	if hubETagMatch(r.Header.Get("If-None-Match"), e.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if e.ctype != "" {
		h.Set("Content-Type", e.ctype)
	}
	body := e.body
	if e.metaOK {
		m, _ := json.Marshal(hubMeta{Cached: state != hubCacheMiss, Stale: stale, AgeSeconds: age, CheckedAt: e.fetched.UTC().Format(time.RFC3339)})
		t := strings.TrimRight(string(body), " \t\r\n")
		inner := strings.TrimSpace(t[1 : len(t)-1])
		sep := ","
		if inner == "" {
			sep = ""
		}
		body = []byte(t[:len(t)-1] + sep + `"meta":` + string(m) + "}")
	}
	w.WriteHeader(e.status)
	_, _ = w.Write(body)
}

func hubETagMatch(header, etag string) bool {
	for _, p := range strings.Split(header, ",") {
		p = strings.TrimPrefix(strings.TrimSpace(p), "W/")
		if p == etag || p == "*" {
			return true
		}
	}
	return false
}

type hubStatusWriter struct {
	http.ResponseWriter
	status int
}

func (s *hubStatusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *hubStatusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// hubWrite runs a write handler and then drops exactly the cached reads it can have changed.
func (rt *Router) hubWrite(inv func(r *http.Request, l *hubLayer), h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sw := &hubStatusWriter{ResponseWriter: w}
		h(sw, r)
		if sw.status < http.StatusBadRequest || sw.status >= http.StatusInternalServerError {
			inv(r, cloudflareHubLayer)
		}
	}
}

func hubZone(r *http.Request) string {
	if z := r.PathValue("zone_id"); z != "" {
		return z
	}
	return r.PathValue("zone")
}

func hubInvDNS(r *http.Request, l *hubLayer) {
	l.invalidateTree(hubAPIBase + "/zones/" + hubZone(r) + "/dns")
}

func hubInvZone(r *http.Request, l *hubLayer) {
	z := hubAPIBase + "/zones/" + hubZone(r)
	l.invalidate(func(p string, e *hubLayerEntry) bool {
		return e.kind == "overview" || p == hubAPIBase+"/zones" || p == z || p == hubAPIBase+"/certificates" ||
			p == z+"/security" || strings.HasPrefix(p, z+"/security/")
	})
}

func hubInvSecurity(r *http.Request, l *hubLayer) {
	l.invalidateTree(hubAPIBase + "/zones/" + hubZone(r) + "/security")
}

func hubInvEdgeCache(r *http.Request, l *hubLayer) {
	z := hubAPIBase + "/zones/" + hubZone(r)
	l.invalidateTree(z+"/cache", z+"/analytics")
}

func hubInvCerts(_ *http.Request, l *hubLayer) { l.invalidateTree(hubAPIBase + "/certificates") }
func hubInvR2(_ *http.Request, l *hubLayer)    { l.invalidateTree(hubAPIBase + "/r2") }
func hubInvAccess(_ *http.Request, l *hubLayer) {
	l.invalidateTree(hubAPIBase + "/access")
}
func hubInvTokens(_ *http.Request, l *hubLayer)    { l.invalidateTree(hubAPIBase + "/tokens") }
func hubInvRegistrar(_ *http.Request, l *hubLayer) { l.invalidateTree(hubAPIBase + "/registrar") }
func hubInvWorkers(_ *http.Request, l *hubLayer) {
	l.invalidateTree(hubAPIBase+"/workers", hubAPIBase+"/pages")
}

// hubInvTunnels also drops DNS lists because a hostname change writes CNAMEs.
func hubInvTunnels(_ *http.Request, l *hubLayer) {
	l.invalidateKinds("tunnels", "dns")
}

func hubInvAll(_ *http.Request, l *hubLayer) { l.reset() }

// hubSyncGate spaces manual syncs; it answers 429 with Retry-After when the last one was too recent.
var hubSyncGate struct {
	mu   sync.Mutex
	last time.Time
}

func (rt *Router) syncTooSoon(w http.ResponseWriter, r *http.Request) bool {
	if !rt.hubLayerActive() {
		return false
	}
	gap := time.Duration(rt.hubInt(r.Context(), runtimesettings.KeyCloudflareSyncMinIntervalSecs, defaultSyncGapSec)) * time.Second
	hubSyncGate.mu.Lock()
	defer hubSyncGate.mu.Unlock()
	if left := gap - time.Since(hubSyncGate.last); left > 0 {
		secs := int((left + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeCloudflareError(w, http.StatusTooManyRequests, "sync_too_soon", "a sync ran moments ago, try again in "+strconv.Itoa(secs)+" seconds")
		return true
	}
	hubSyncGate.last = time.Now()
	return false
}

// paths lists the cached request paths without the caller part, so tests can assert what an invalidation kept.
func (l *hubLayer) paths() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, 0, len(l.m))
	for k := range l.m {
		p, _, _ := strings.Cut(k, hubKeySep)
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
