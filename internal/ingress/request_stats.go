package ingress

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"

	"github.com/glincker/levelrail/internal/abuse"
	"github.com/glincker/levelrail/internal/accesslog"
	"github.com/glincker/levelrail/internal/probemark"
	"github.com/glincker/levelrail/internal/reqinspect"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func init() {
	caddy.RegisterModule(requestStatsModule{})
	caddy.RegisterModule(reachedAppModule{})
}

var errReplayMisdirected = errors.New("replayed request reached another app's route")

// RequestStatsHandler is the wire shape of the request_stats handler
// (http.handlers.request_stats): it times the rest of the route and records
// status class, latency bucket and byte counts under Key, the route's first
// configured host. Query strings are never read. The client address is read only to hash it into an
// anonymous visitor count and to fill the in-memory access ring; it is never stored.
type RequestStatsHandler struct {
	Handler string `json:"handler"`
	Key     string `json:"key"`
	// App owns this route in the config that serves it; empty for platform routes.
	App   string `json:"app,omitempty"`
	Gated bool   `json:"gated,omitempty"`
	// Wake marks a wake chain: a platform probe passes untouched so the probe handler behind still answers it.
	Wake bool `json:"wake,omitempty"`
}

// NewRequestStatsHandler builds the handler recording under key.
func NewRequestStatsHandler(key string) RequestStatsHandler {
	return RequestStatsHandler{Handler: "request_stats", Key: key}
}

type requestStatsModule struct {
	Key string `json:"key,omitempty"`
	App string `json:"app,omitempty"`
	// Gated means the route marks requests that got past its ingress checks.
	Gated bool `json:"gated,omitempty"`
	Wake  bool `json:"wake,omitempty"`
}

func (requestStatsModule) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.request_stats",
		New: func() caddy.Module { return new(requestStatsModule) },
	}
}

func (m requestStatsModule) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	// The platform's own probes are not traffic: no counters, no access record.
	if m.Wake && probemark.Peek(r) {
		return next.ServeHTTP(w, r)
	}
	if !m.Wake && probemark.Consume(r) {
		return next.ServeHTTP(w, r)
	}
	start := time.Now()
	inspect := reqinspect.Default()
	if !inspect.ReplayAllowed(r, m.App) {
		return caddyhttp.Error(http.StatusMisdirectedRequest, errReplayMisdirected)
	}
	// Snapshot before correlation ids are added, so the record is what the client sent.
	var capture *reqinspect.Capture
	if inspect.Armed(start) {
		capture = inspect.Begin(m.App, m.Key, r, start)
		defer capture.Release()
	}
	if id, ok := defaultWakePairs.take(r, start); ok {
		r.Header.Set(headerRequestID, id)
	}
	requestID, traceID := ensureCorrelationHeaders(r)
	w.Header().Set(headerRequestID, requestID)
	rec := &statusRecorder{ResponseWriterWrapper: &caddyhttp.ResponseWriterWrapper{ResponseWriter: w}}
	finishCapture := func(status int, d time.Duration) {
		if m.Gated && caddyhttp.GetVar(r.Context(), reachedAppVar) == nil {
			capture.MarkRejected()
		}
		capture.Finish(status, d)
	}
	if capture != nil {
		// A websocket can stay open for hours, so its memory is given back at the switch.
		connect := r.Method == http.MethodConnect
		rec.onUpgrade = func(code int) {
			if code == http.StatusSwitchingProtocols || (connect && code == http.StatusOK) {
				finishCapture(code, time.Since(start))
			}
		}
	}
	// Handlers behind rewrite r in place (the wake chain points it at the hook), so keep the client's own line.
	method, target := r.Method, *r.URL
	err := next.ServeHTTP(rec, r)
	sent := r.WithContext(r.Context())
	sent.Method, sent.URL = method, &target

	status := rec.status
	upstreamErr := false
	if err != nil {
		var herr caddyhttp.HandlerError
		code := http.StatusInternalServerError
		if errors.As(err, &herr) && herr.StatusCode > 0 {
			code = herr.StatusCode
		}
		if status == 0 {
			status = code
		}
		upstreamErr = code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
	}
	if status == 0 {
		status = http.StatusOK
	}
	if rec.cold && status == http.StatusTemporaryRedirect {
		defaultWakePairs.put(sent, requestID, start)
	}
	in := r.ContentLength
	if in < 0 {
		in = 0
	}
	elapsed := time.Since(start)
	path := accesslog.RedactSecretPath(target.Path)
	finishCapture(status, elapsed)
	if rec.cold {
		// A held or waking answer is not the app's error or latency: SLOs and deploy watches must not see it.
		DefaultRequestStats().ObserveWaking(m.Key)
	} else {
		DefaultRequestStats().ObserveRequest(m.Key, RequestObservation{
			Method: method, Path: path, Status: status, Duration: elapsed, BytesIn: in, BytesOut: rec.bytes,
			UpstreamErr: upstreamErr, Upstream: upstreamHostport(r), RequestID: requestID, At: start,
			Referrer: requestReferrerHost(r), Country: requestCountry(r),
		})
	}
	ar := AccessRecord{
		Time: start, Host: r.Host, Method: method, Path: path, Status: status,
		Millis: float64(elapsed) / float64(time.Millisecond), BytesIn: in, BytesOut: rec.bytes,
		RequestID: requestID, TraceID: traceID, Upstream: upstreamErr, Cold: rec.cold,
		Client: requestClientAddr(r), UserAgent: truncate(r.UserAgent(), maxRecordedAgent),
		Referrer: requestReferrerHost(r), Class: requestClass(m.Key, sent, rec.contentType, status),
	}
	if DefaultAccessLog().IdentityWanted() {
		ip := ""
		if a := requestClientAddr(r); a.IsValid() {
			ip = a.String()
		}
		ar.Identity = &RequestIdentity{ClientIP: ip, UserAgent: r.UserAgent(), ReferrerHost: requestReferrerHost(r)}
	}
	DefaultAccessLog().Record(m.Key, ar)
	return err
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

type statusRecorder struct {
	*caddyhttp.ResponseWriterWrapper
	status int
	bytes  int64
	cold   bool
	// contentType is the response Content-Type at the final header write, for the classifier.
	contentType string
	// onUpgrade, when set, runs as the response status goes out or the connection is taken over.
	onUpgrade func(code int)
}

func (s *statusRecorder) WriteHeader(code int) {
	if h := s.Header(); h.Get(WakeHeldHeader) != "" {
		s.cold = true
		h.Del(WakeHeldHeader)
	}
	if s.status == 0 && (code >= 200 || code == http.StatusSwitchingProtocols) {
		s.status = code
		s.contentType = s.Header().Get("Content-Type")
	}
	s.ResponseWriterWrapper.WriteHeader(code)
	if s.onUpgrade != nil {
		s.onUpgrade(code)
	}
}

// Hijack catches proxies that take the connection without writing a 101 through the writer.
func (s *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, brw, err := http.NewResponseController(s.ResponseWriterWrapper.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // callers match http.ErrNotSupported
	}
	if s.status == 0 {
		s.status = http.StatusSwitchingProtocols
	}
	if s.onUpgrade != nil {
		s.onUpgrade(s.status)
	}
	return conn, brw, nil
}

func (s *statusRecorder) Write(p []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
		s.contentType = s.Header().Get("Content-Type")
	}
	n, err := s.ResponseWriterWrapper.Write(p)
	s.bytes += int64(n)
	return n, err
}

func (s *statusRecorder) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{s}, r)
}

var (
	_ caddyhttp.MiddlewareHandler = requestStatsModule{}
	_ caddy.Module                = requestStatsModule{}
)

type hostCounters struct {
	mu sync.Mutex
	w  telemetry.RequestWindow
}

// RequestStats aggregates request activity per route key in process memory.
// Memory is bounded by the number of configured hosts: one fixed-size
// counter set per key, never per path or client.
type RequestStats struct {
	mu     sync.RWMutex
	hosts  map[string]*hostCounters
	owners atomic.Pointer[map[string]string]
	// ownerSince is copy-on-write like owners: when each key last changed owner.
	ownerSince atomic.Pointer[map[string]time.Time]

	totalsMu sync.Mutex
	totals   telemetry.RequestWindow

	// abuse, when set, is drained into each app's window alongside the hosts.
	abuse *abuse.Registry
}

var defaultRequestStats = &RequestStats{hosts: make(map[string]*hostCounters), abuse: abuse.DefaultRegistry()}

// DefaultRequestStats is the process-wide aggregator the request_stats
// handler feeds; Caddy modules are constructed from JSON and cannot receive
// a live value any other way.
func DefaultRequestStats() *RequestStats { return defaultRequestStats }

// NewRequestStats returns an empty aggregator.
func NewRequestStats() *RequestStats {
	return &RequestStats{hosts: make(map[string]*hostCounters)}
}

func latencyBucket(d time.Duration) int {
	ms := float64(d) / float64(time.Millisecond)
	i := sort.SearchFloat64s(telemetry.LatencyBucketsMS, ms)
	return i
}

// Observe records one finished request.
func (s *RequestStats) Observe(key string, status int, d time.Duration, bytesIn, bytesOut int64, upstreamErr bool) {
	s.ObservePath(key, "", status, d, bytesIn, bytesOut, upstreamErr)
}

var (
	routesEnabled = telemetry.RoutesEnabled()
	routeMax      = telemetry.RouteMaxFromEnv()
	routeDepth    = telemetry.RouteDepthFromEnv()
	upstreamMax   = telemetry.UpstreamMaxFromEnv()
	audienceMax   = telemetry.AudienceMaxFromEnv()
	sampleCfg     = telemetry.SampleConfigFromEnv()
)

// ObservePath records one finished request and, when route counting is on and
// path is non-empty, its normalized route template. Only the path is read,
// never the query string, and ids are collapsed before anything is stored.
func (s *RequestStats) ObservePath(key, path string, status int, d time.Duration, bytesIn, bytesOut int64, upstreamErr bool) {
	s.ObserveRequest(key, RequestObservation{Path: path, Status: status, Duration: d, BytesIn: bytesIn, BytesOut: bytesOut, UpstreamErr: upstreamErr})
}

// RequestObservation is one finished request as the stats see it. Upstream is
// the replica host:port; no query string or client address is ever included.
type RequestObservation struct {
	Method      string
	Path        string
	Status      int
	Duration    time.Duration
	BytesIn     int64
	BytesOut    int64
	UpstreamErr bool
	Upstream    string
	RequestID   string
	At          time.Time
	// Referrer is the Referer header's host only; Country an ISO code.
	Referrer string
	Country  string
}

// ObserveRequest records o under key: counters, route, replica histogram and,
// for slow or failed requests, a bounded sample.
func (s *RequestStats) ObserveRequest(key string, o RequestObservation) {
	if o.At.IsZero() {
		o.At = time.Now()
	}
	status, d, path := o.Status, o.Duration, o.Path
	bytesIn, bytesOut, upstreamErr := o.BytesIn, o.BytesOut, o.UpstreamErr
	s.mu.RLock()
	h := s.hosts[key]
	s.mu.RUnlock()
	if h == nil {
		s.mu.Lock()
		if h = s.hosts[key]; h == nil {
			h = &hostCounters{}
			s.hosts[key] = h
		}
		s.mu.Unlock()
	}
	if o.Upstream != "" {
		s.totalsMu.Lock()
		s.totals.ObserveUpstream(o.Upstream, status, upstreamErr, float64(d)/float64(time.Millisecond), upstreamMax)
		s.totalsMu.Unlock()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.w.Requests++
	switch {
	case status >= 500:
		h.w.Status5xx++
	case status >= 400:
		h.w.Status4xx++
	case status >= 300:
		h.w.Status3xx++
	default:
		h.w.Status2xx++
	}
	if upstreamErr {
		h.w.UpstreamErrors++
	}
	if bytesIn > 0 {
		h.w.BytesIn += uint64(bytesIn)
	}
	if bytesOut > 0 {
		h.w.BytesOut += uint64(bytesOut)
	}
	h.w.Latency[latencyBucket(d)]++
	route := ""
	if routesEnabled && path != "" {
		route = telemetry.NormalizeRoute(path, routeDepth)
	}
	ms := float64(d) / float64(time.Millisecond)
	h.w.ObserveRoute(route, status, ms, routeMax)
	h.w.ObserveUpstream(o.Upstream, status, upstreamErr, ms, upstreamMax)
	h.w.ObserveAudience(o.Referrer, o.Country, audienceMax)
	if path != "" && sampleCfg.ShouldSample(status, ms, upstreamErr, o.RequestID) {
		h.w.AddSample(telemetry.RequestSample{
			Time: o.At, Route: telemetry.NormalizeRoute(path, routeDepth), Method: o.Method, Status: status,
			DurationMS: ms, Upstream: o.Upstream, RequestID: o.RequestID,
		}, sampleCfg.TickMax)
	}
}

// ObserveWaking counts a request answered while its app was waking, outside the status and latency counters.
func (s *RequestStats) ObserveWaking(key string) {
	s.mu.RLock()
	h := s.hosts[key]
	s.mu.RUnlock()
	if h == nil {
		s.mu.Lock()
		if h = s.hosts[key]; h == nil {
			h = &hostCounters{}
			s.hosts[key] = h
		}
		s.mu.Unlock()
	}
	h.mu.Lock()
	h.w.Waking++
	h.mu.Unlock()
}

// OwnerOf returns the app that owns route key, or "" when none does.
func (s *RequestStats) OwnerOf(key string) string {
	if p := s.owners.Load(); p != nil {
		return (*p)[key]
	}
	return ""
}

// UpstreamTotals returns a copy of the cumulative per-replica counters since
// process start. Unlike DrainByApp it never resets, so a caller can diff two
// snapshots to judge one time window (the canary reconciler does).
func (s *RequestStats) UpstreamTotals() map[string]telemetry.UpstreamStat {
	s.totalsMu.Lock()
	defer s.totalsMu.Unlock()
	out := make(map[string]telemetry.UpstreamStat, len(s.totals.Upstreams))
	for k, v := range s.totals.Upstreams {
		out[k] = v
	}
	return out
}

// ObserveShield counts one request the abuse shield turned away under key.
func (s *RequestStats) ObserveShield(key string, reason trafficpolicy.ShieldReason) {
	if reason < 0 || reason >= trafficpolicy.ShieldReasonCount {
		return
	}
	s.mu.RLock()
	h := s.hosts[key]
	s.mu.RUnlock()
	if h == nil {
		s.mu.Lock()
		if h = s.hosts[key]; h == nil {
			h = &hostCounters{}
			s.hosts[key] = h
		}
		s.mu.Unlock()
	}
	h.mu.Lock()
	h.w.Shield[reason]++
	h.mu.Unlock()
}

// upstreamHostport is the replica Caddy's reverse proxy picked for r, empty
// when the request never reached an upstream.
func upstreamHostport(r *http.Request) string {
	repl, ok := r.Context().Value(caddy.ReplacerCtxKey).(*caddy.Replacer)
	if !ok || repl == nil {
		return ""
	}
	v, _ := repl.Get("http.reverse_proxy.upstream.hostport")
	s, _ := v.(string)
	return s
}

// SetHostOwners replaces the host-to-app map used to attribute traffic. Keys
// are configured route hosts, values are app names.
func (s *RequestStats) SetHostOwners(owners map[string]string) {
	s.ReplaceHostOwners(owners)
}

// ReplaceHostOwners is SetHostOwners that also returns the keys that were
// removed or changed owner, so their recorded rows can be purged. Those keys
// get a fresh owner start time; the first publication changes nothing.
func (s *RequestStats) ReplaceHostOwners(owners map[string]string) (changed []string) {
	cp := make(map[string]string, len(owners))
	for k, v := range owners {
		cp[k] = v
	}
	old := s.owners.Swap(&cp)
	if old == nil {
		return nil
	}
	since := map[string]time.Time{}
	if p := s.ownerSince.Load(); p != nil {
		for k, t := range *p {
			if _, ok := cp[k]; ok {
				since[k] = t
			}
		}
	}
	now := time.Now()
	for k, prev := range *old {
		if cur, ok := cp[k]; !ok || cur != prev {
			changed = append(changed, k)
			if ok {
				since[k] = now
			}
		}
	}
	for k := range cp {
		if _, ok := (*old)[k]; !ok {
			since[k] = now
		}
	}
	s.ownerSince.Store(&since)
	return changed
}

// DrainByApp returns and resets activity since the last call, merged per
// app. Keys with no owner are dropped.
func (s *RequestStats) DrainByApp() map[string]telemetry.RequestWindow {
	s.mu.Lock()
	drained := make(map[string]telemetry.RequestWindow, len(s.hosts))
	for key, h := range s.hosts {
		h.mu.Lock()
		w := h.w
		h.w = telemetry.RequestWindow{}
		h.mu.Unlock()
		if w.Requests > 0 || w.Waking > 0 {
			drained[key] = w
		}
	}
	s.mu.Unlock()

	out := make(map[string]telemetry.RequestWindow)
	if s.abuse != nil {
		for app, snap := range s.abuse.DrainAll() {
			w := out[app]
			w.Abuse = abuseWindow(snap)
			out[app] = w
		}
	}
	ownersPtr := s.owners.Load()
	if ownersPtr == nil {
		return out
	}
	for key, w := range drained {
		app, ok := (*ownersPtr)[key]
		if !ok {
			continue
		}
		merged := out[app]
		merged.Add(w)
		out[app] = merged
	}
	return out
}

const reachedAppVar = "levelrail_reached_app"

// ReachedAppHandler sits behind a route's ingress checks, just ahead of the app.
type ReachedAppHandler struct {
	Handler string `json:"handler"`
}

type reachedAppModule struct{}

func (reachedAppModule) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "http.handlers.levelrail_reached_app", New: func() caddy.Module { return new(reachedAppModule) }}
}

func (reachedAppModule) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	caddyhttp.SetVar(r.Context(), reachedAppVar, true)
	return next.ServeHTTP(w, r)
}
