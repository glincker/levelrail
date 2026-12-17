package api

import (
	"bytes"
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	demoCacheHeader      = "X-Demo-Cache"
	demoCacheDefaultTTL  = 30 * time.Second
	demoCacheDefaultMax  = 512
	demoCacheDefaultBody = 1 << 20
	demoCacheDefaultSize = 16 << 20
)

// demoCacheSkip are per-session or already cheap prefixes that always reach the handler.
var demoCacheSkip = []string{"/api/v1/auth", "/api/v1/demo", "/api/v1/me", "/api/v1/security"}

// demoCache is the micro cache for the shared read-only visitor. It exists only
// inside demoState, so a normal install can never serve from it.
type demoCache struct {
	ttl                         time.Duration
	maxEntries, maxBody, maxAll int
	now                         func() time.Time

	mu       sync.Mutex
	entries  map[string]demoCacheEntry
	size     int
	inflight map[string]chan struct{}
}

type demoCacheEntry struct {
	header  http.Header
	body    []byte
	expires time.Time
}

// demoCacheFromEnv reads the bounds; APP_DEMO_CACHE_TTL=0 switches caching off.
func demoCacheFromEnv(getenv func(string) string) *demoCache {
	// ref: 0f77bd2369e6
	positive := func(key string, def int) int {
		if n, err := strconv.Atoi(strings.TrimSpace(getenv(key))); err == nil && n > 0 {
			return n
		}
		return def
	}
	return &demoCache{
		ttl:        demoDuration(getenv, "APP_DEMO_CACHE_TTL", demoCacheDefaultTTL),
		maxEntries: positive("APP_DEMO_CACHE_MAX_ENTRIES", demoCacheDefaultMax),
		maxBody:    positive("APP_DEMO_CACHE_MAX_BODY_BYTES", demoCacheDefaultBody),
		maxAll:     positive("APP_DEMO_CACHE_MAX_BYTES", demoCacheDefaultSize),
		now:        time.Now,
		entries:    map[string]demoCacheEntry{},
		inflight:   map[string]chan struct{}{},
	}
}

func demoDuration(getenv func(string) string, key string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(strings.TrimSpace(getenv(key))); err == nil && d >= 0 {
		return d
	}
	return def
}

// DemoActive reports whether the demo visitor made a request within window.
func (rt *Router) DemoActive(window time.Duration) bool {
	if rt.demo == nil {
		return false
	}
	last := rt.demo.lastVisit.Load()
	return last != 0 && time.Since(time.Unix(0, last)) <= window
}

// RunDemoStatusSampler samples once, then on the configured interval. Webhook
// delivery is not started: the demo denies every write that could queue one.
func (rt *Router) RunDemoStatusSampler(ctx context.Context) error {
	if rt.statusSampler == nil {
		return nil
	}
	if err := rt.statusSampler.Sample(ctx); err != nil {
		rt.logger.Warn("demo: first status sample failed: " + err.Error())
	}
	return rt.statusSampler.Run(ctx)
}

// demoServeCached answers visitor reads from the cache. The session is checked
// before every lookup, and only the visitor account is ever stored or served.
func (rt *Router) demoServeCached(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if rt.demo == nil || r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, "/api/v1/") {
		next.ServeHTTP(w, r)
		return
	}
	userID, ok := rt.currentSessionUserID(r)
	if _, pinned, _ := rt.pinnedSessionFor(r); !ok || pinned || userID != rt.demo.cfg.VisitorUserID {
		next.ServeHTTP(w, r)
		return
	}
	rt.demo.lastVisit.Store(time.Now().UnixNano())
	c := rt.demo.cache
	if c.ttl <= 0 || !demoCacheable(r) {
		next.ServeHTTP(w, r)
		return
	}
	key := strings.Join([]string{userID, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Accept-Encoding")}, "\x00")
	entry, hit, wait, release := c.claim(key)
	if wait != nil {
		select {
		case <-wait:
		case <-r.Context().Done():
			return
		}
		entry, hit = c.lookup(key)
	}
	if hit {
		entry.serve(w, r)
		return
	}
	if release == nil {
		next.ServeHTTP(w, r)
		return
	}
	defer release()
	rec := &demoCapture{ResponseWriter: w, limit: c.maxBody, release: release}
	inner := r.Clone(r.Context())
	// A full 200 is needed to fill the cache; hits answer revalidation themselves.
	inner.Header.Del("If-None-Match")
	next.ServeHTTP(rec, inner)
	if rec.keep && r.Context().Err() == nil {
		c.store(key, demoCacheEntry{header: rec.header, body: rec.body.Bytes(), expires: c.now().Add(c.ttl)})
	}
}

func demoCacheable(r *http.Request) bool {
	if r.Header.Get("Range") != "" || strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		return false
	}
	for _, p := range demoCacheSkip {
		if r.URL.Path == p || strings.HasPrefix(r.URL.Path, p+"/") {
			return false
		}
	}
	return true
}

func (c *demoCache) lookup(key string) (demoCacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	return e, ok && c.now().Before(e.expires)
}

// claim returns a fresh entry, or a channel to wait on while another request
// loads the key, or the release func that makes the caller the loader.
func (c *demoCache) claim(key string) (demoCacheEntry, bool, <-chan struct{}, func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok && c.now().Before(e.expires) {
		return e, true, nil, nil
	}
	if ch, ok := c.inflight[key]; ok {
		return demoCacheEntry{}, false, ch, nil
	}
	ch := make(chan struct{})
	c.inflight[key] = ch
	var once sync.Once
	return demoCacheEntry{}, false, nil, func() {
		once.Do(func() {
			c.mu.Lock()
			delete(c.inflight, key)
			c.mu.Unlock()
			close(ch)
		})
	}
}

func (c *demoCache) store(key string, e demoCacheEntry) {
	if len(e.body) > c.maxAll {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropLocked(key)
	now := c.now()
	for k, old := range c.entries {
		if !now.Before(old.expires) {
			c.dropLocked(k)
		}
	}
	for k := range c.entries {
		if len(c.entries) < c.maxEntries && c.size+len(e.body) <= c.maxAll {
			break
		}
		c.dropLocked(k)
	}
	c.entries[key] = e
	c.size += len(e.body)
}

func (c *demoCache) dropLocked(key string) {
	if e, ok := c.entries[key]; ok {
		c.size -= len(e.body)
		delete(c.entries, key)
	}
}

func (e demoCacheEntry) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	for k, v := range e.header {
		h[k] = append([]string(nil), v...)
	}
	h.Set(demoCacheHeader, "hit")
	if etag := e.header.Get("ETag"); etag != "" && r.Header.Get("If-None-Match") == etag {
		h.Del("Content-Length")
		h.Del("Content-Encoding")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(e.body)
}

// demoCapture writes through to the client and keeps a bounded copy. Anything
// not cacheable releases waiting requests at once, so a stream never holds them.
type demoCapture struct {
	http.ResponseWriter
	limit   int
	release func()
	wrote   bool
	keep    bool
	header  http.Header
	body    bytes.Buffer
}

func (c *demoCapture) WriteHeader(status int) {
	if !c.wrote && status >= http.StatusOK {
		c.wrote = true
		h := c.Header()
		c.keep = status == http.StatusOK && h.Get("Set-Cookie") == "" &&
			strings.HasPrefix(h.Get("Content-Type"), "application/json") &&
			!strings.Contains(h.Get("Cache-Control"), "no-store")
		if c.keep {
			c.header = h.Clone()
			// Per-request values must not be replayed to other requests.
			c.header.Del("X-Request-Id")
			c.header.Del("Server-Timing")
			c.header.Del("Date")
		} else {
			c.release()
		}
	}
	c.ResponseWriter.WriteHeader(status)
}

func (c *demoCapture) Write(p []byte) (int, error) {
	if !c.wrote {
		c.WriteHeader(http.StatusOK)
	}
	if c.keep {
		if c.body.Len()+len(p) > c.limit {
			c.discard()
		} else {
			c.body.Write(p)
		}
	}
	n, err := c.ResponseWriter.Write(p)
	if err != nil {
		c.discard()
	}
	return n, err
}

func (c *demoCapture) discard() {
	c.keep = false
	c.body.Reset()
	c.release()
}

// Flush marks the response as a stream, which is never stored.
func (c *demoCapture) Flush() {
	if !c.wrote {
		c.WriteHeader(http.StatusOK)
	}
	c.discard()
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the connection deadlines.
func (c *demoCapture) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// RestoreDemoTLSServed loads the stored served certificate check for a seeded demo, without dialing any host.
func (rt *Router) RestoreDemoTLSServed(ctx context.Context) { rt.loadTLSServedResult(ctx) }
